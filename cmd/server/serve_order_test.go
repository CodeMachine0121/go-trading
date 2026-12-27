package main

import (
	"bytes"
	"context"
	"log"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/job"
	"github.com/CodeMachine0121/go-trading/internal/replica"
)

// A live follow holds its request open until the follows are ended, so this order is what lets a shutdown finish.
func TestServeStartsAndStopsEverythingInOrder(t *testing.T) {
	testCases := []struct {
		name             string
		addressTaken     bool
		expectedEvents   []string
		expectedError    string
		expectedLogLines []string
	}{
		{
			name: "shut down while a live follow holds a request open",
			expectedEvents: []string{"duty taken", "jobs started", "request accepted", "jobs stopped", "follows ended",
				"request answered", "rounds cut off", "duty given back"},
			expectedLogLines: []string{"job leadership given back: the next replica can take it at once"},
		},
		{
			name:         "the address is taken",
			addressTaken: true,
			expectedEvents: []string{"duty taken", "jobs started", "jobs stopped", "follows ended", "rounds cut off",
				"duty given back"},
			expectedError:    "listen on ",
			expectedLogLines: []string{"job leadership given back: the next replica can take it at once"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			logged := bytes.Buffer{}
			previousOutput, previousFlags := log.Writer(), log.Flags()
			log.SetOutput(&logged)
			log.SetFlags(0)
			t.Cleanup(func() { log.SetOutput(previousOutput); log.SetFlags(previousFlags) })

			mockController := gomock.NewController(t)
			events := make(chan string, 16)
			leases := replica.NewMockJobLeadershipLeaseRepository(t)
			leases.EXPECT().Acquire(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				RunAndReturn(func(context.Context, string, string, time.Time, time.Time) (bool, error) {
					events <- "duty taken"
					return true, nil
				}).Once()
			leases.EXPECT().Release(mock.Anything, mock.Anything, mock.Anything).
				RunAndReturn(func(context.Context, string, string) error { events <- "duty given back"; return nil }).Once()
			roundEnded := make(chan struct{})
			backgroundJob := job.NewMockBackgroundJob(mockController)
			backgroundJob.EXPECT().Start(gomock.Any()).Do(func(executionContext context.Context) {
				events <- "jobs started"
				go func() {
					<-executionContext.Done()
					events <- "rounds cut off"
					close(roundEnded)
				}()
			})
			backgroundJob.EXPECT().Stop().Do(func() { events <- "jobs stopped" })
			backgroundJob.EXPECT().Finished().Return(roundEnded)

			listener, listenError := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, listenError)
			if !testCase.addressTaken {
				require.NoError(t, listener.Close())
			}
			t.Cleanup(func() { _ = listener.Close() })
			followsEnded := make(chan struct{})
			server := &http.Server{Addr: listener.Addr().String(), ReadHeaderTimeout: readHeaderTimeout,
				Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
					events <- "request accepted"
					<-followsEnded
					events <- "request answered"
				})}

			shutdownSignalled, signalShutdown := context.WithCancel(t.Context())
			defer signalShutdown()
			serveFinished := make(chan error, 1)
			go func() {
				serveFinished <- servedProgram{
					server: server,
					background: backgroundWork{
						jobScheduler: job.NewJobScheduler([]job.IBackgroundJob{backgroundJob}),
						jobLeadership: replica.NewJobLeadershipUseCase(leases, time.Now,
							replica.NewJobLeadershipTermDomain(30*time.Second, 5*time.Second), "replica-a"),
					},
					stopLiveFollows: func() { events <- "follows ended"; close(followsEnded) },
				}.serveUntil(shutdownSignalled)
			}()

			seen := make([]string, 0, len(testCase.expectedEvents))
			for range testCase.expectedEvents {
				event := nextEvent(t, events)
				seen = append(seen, event)
				if event == "jobs started" && !testCase.addressTaken {
					go func() {
						for range 200 {
							if response, getError := http.Get("http://" + server.Addr); getError == nil {
								_ = response.Body.Close()
								return
							}
							time.Sleep(10 * time.Millisecond)
						}
					}()
				}
				if event == "request accepted" {
					signalShutdown()
				}
			}

			serveError := <-serveFinished
			assert.Equal(t, testCase.expectedEvents, seen)
			assert.Equal(t, testCase.expectedLogLines, strings.Split(strings.TrimSpace(logged.String()), "\n"))
			if testCase.expectedError == "" {
				require.NoError(t, serveError)
				return
			}
			assert.ErrorContains(t, serveError, testCase.expectedError+server.Addr)
		})
	}
}
