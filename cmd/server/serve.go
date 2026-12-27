package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/job"
	"github.com/CodeMachine0121/go-trading/internal/replica"
)

// readHeaderTimeout stops idle connections that never send headers from holding a slot forever.
const readHeaderTimeout = 10 * time.Second

// newServer sets no WriteTimeout: it is a deadline on the whole response, which would cut off live streams
// and long backtests, and slow readers are absorbed by the reverse proxy in front.
func newServer(applicationConfig config.ApplicationConfig, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              ":" + applicationConfig.ServerPort,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       applicationConfig.RequestLimit.ReadTimeout,
		IdleTimeout:       applicationConfig.RequestLimit.IdleTimeout,
	}
}

// backgroundRoundEndGrace bounds how long shutdown waits for cut-off rounds to notice; every call they make takes the cancelled context, so it is short.
const backgroundRoundEndGrace = 10 * time.Second

// leadershipCallTimeout bounds the duty calls made outside any job, so a stalled database cannot hold up start or exit.
const leadershipCallTimeout = 5 * time.Second

// shutdownGrace bounds request draining only; background rounds are cut off when it ends, which is
// safe because the next startup backfill closes any candle gap.
const shutdownGrace = 15 * time.Second

// backgroundWork is the jobs of this replica and its duty, from before their first round until the last one has ended.
type backgroundWork struct {
	jobScheduler *job.JobScheduler
	// jobLeadership is nil on a replica without background jobs, which must not hold the duty while doing nothing.
	jobLeadership *replica.JobLeadershipUseCase
}

// start renews the duty once before the jobs start, so their first round already knows whether this replica is on it.
// The function it returns cuts off the rounds.
func (background backgroundWork) start() context.CancelFunc {
	if background.jobLeadership != nil {
		renewal, endRenewal := context.WithTimeout(context.Background(), leadershipCallTimeout)
		defer endRenewal()
		if _, renewError := background.jobLeadership.RenewLeadership(renewal); renewError != nil {
			log.Printf("job leadership could not be taken at startup: %v", renewError)
		}
	}

	rounds, cutOffRounds := context.WithCancel(context.Background())
	background.jobScheduler.StartAll(rounds)

	return cutOffRounds
}

// end cuts off the job rounds, waits until they have actually ended, and only then gives the duty back, so the next
// replica on duty never overlaps this one.
func (background backgroundWork) end(cutOffRounds context.CancelFunc) {
	cutOffRounds()
	if background.jobLeadership == nil {
		return
	}

	waiting, endWaiting := context.WithTimeout(context.Background(), backgroundRoundEndGrace)
	defer endWaiting()

	// A round that will not end in time keeps the duty: the lease then runs out on its own, which is the safe way round.
	if !background.jobScheduler.WaitAll(waiting) {
		log.Printf("job leadership kept: a background round did not end within %s, so the lease is left to run out",
			backgroundRoundEndGrace)

		return
	}

	release, endRelease := context.WithTimeout(context.Background(), leadershipCallTimeout)
	defer endRelease()

	released, releaseError := background.jobLeadership.ReleaseLeadership(release)
	if releaseError != nil {
		log.Printf("job leadership could not be given back; the next replica waits out the lease: %v",
			releaseError)

		return
	}

	if released {
		log.Printf("job leadership given back: the next replica can take it at once")
	}
}

// servedProgram is everything that runs from the start of the program to its shutdown.
type servedProgram struct {
	server     *http.Server
	background backgroundWork
	// stopLiveFollows must run before draining, since each follow holds a request open and would
	// otherwise make every shutdown wait out the full grace period.
	stopLiveFollows func()
}

// serveUntil runs the HTTP server and background jobs until shutdown is signalled: jobs stop taking rounds,
// live follows end, requests drain, and only then are the rounds still running cut off.
func (program servedProgram) serveUntil(shutdownSignalled context.Context) error {
	cutOffRounds := program.background.start()
	defer program.background.end(cutOffRounds)

	// Buffered so the goroutine can exit even if shutdown won the race and nobody reads it.
	listenFailures := make(chan error, 1)
	go func() { listenFailures <- program.server.ListenAndServe() }()

	select {
	case listenError := <-listenFailures:
		// The server stopping on its own is a failure, but jobs are still stopped before returning.
		program.background.jobScheduler.StopAll()
		program.stopLiveFollows()

		return fmt.Errorf("listen on %s: %w", program.server.Addr, listenError)
	case <-shutdownSignalled.Done():
	}

	program.background.jobScheduler.StopAll()
	program.stopLiveFollows()

	drainRequests, stopDraining := context.WithTimeout(context.Background(), shutdownGrace)
	defer stopDraining()

	if shutdownError := program.server.Shutdown(drainRequests); shutdownError != nil {
		return fmt.Errorf("shut down cleanly within %s: %w", shutdownGrace, shutdownError)
	}

	return nil
}
