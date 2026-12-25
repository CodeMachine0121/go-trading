//go:build acceptance

package acceptance

import (
	"bytes"
	"context"
	"crypto/rand"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const (
	serviceStartLimit = time.Minute
	serviceStopLimit  = 40 * time.Second
	firstServicePort  = 20000
	// firstPortOfTheSystem is where Linux begins to pick ports by itself; macOS begins higher.
	firstPortOfTheSystem = 32768
)

// servicePortsGiven counts the ports services were given.
var servicePortsGiven atomic.Int32

// service is cmd/server running as a program of its own, with a database and an outside world of its own.
type service struct {
	URL      string
	World    *outsideWorld
	database *pgx.Conn
	running  *exec.Cmd
	output   bytes.Buffer
	ended    chan struct{}
	endError error
}

// startService returns a service that answers. Extra settings, NAME=value, win over the usual ones.
func startService(t *testing.T, settings ...string) *service {
	t.Helper()
	if prepared.template == "" {
		t.Skip("TEST_POSTGRES_DSN is not set")
	}
	started := &service{World: newOutsideWorld(t), ended: make(chan struct{})}

	database := "acceptance_" + strings.ToLower(rand.Text()) + "_test"
	require.NoError(t, administer(t.Context(), "CREATE DATABASE "+database+" TEMPLATE "+prepared.template))
	// The context of a test is over by the time it cleans up.
	t.Cleanup(func() {
		require.NoError(t, administer(context.Background(), "DROP DATABASE "+database+" WITH (FORCE)"))
	})
	address := prepared.address.Copy()
	address.Database = database
	connection, err := pgx.ConnectConfig(t.Context(), address)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close(context.Background()) })
	started.database = connection

	port := unusedPort(t)
	started.URL = "http://127.0.0.1:" + port

	folder := t.TempDir()
	started.running = exec.Command(filepath.Join(prepared.folder, "server"))
	started.running.Dir = folder
	started.running.Env = append(append(append([]string{
		"SERVER_PORT=" + port, "HOME=" + folder, "TMPDIR=" + folder, "GIN_MODE=release", "REPLICA_NAME=acceptance",
		"BACKGROUND_JOBS_ENABLED=false", "PUBLIC_BASE_URL=http://service.test", "FRONTEND_BASE_URL=http://frontend.test",
		"AUTH_ACCESS_TOKEN_SIGNING_KEY=" + strings.Repeat("made-up-signing-key.", 3),
		"SECRET_SEAL_KEY=MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
		"ANTHROPIC_API_KEY=made-up", "TAIWAN_STOCK_API_KEY=made-up",
		"ACCOUNT_ACTIVATION_REQUEST_MAILBOX=operator@example.com",
		"RATE_LIMIT_REQUESTS_PER_MINUTE=100000", "RATE_LIMIT_BURST=100000",
		"RATE_LIMIT_CREDENTIAL_REQUESTS_PER_MINUTE=1000", "RATE_LIMIT_CREDENTIAL_BURST=1000",
	}, databaseEnvironment(database)...), started.World.Environment()...), settings...)
	started.running.Stdout, started.running.Stderr = &started.output, &started.output
	require.NoError(t, started.running.Start())
	go func() {
		started.endError = started.running.Wait()
		close(started.ended)
	}()
	t.Cleanup(func() {
		// Deferred, because Stop ends this function when the service does not end well.
		defer func() {
			if t.Failed() {
				t.Logf("the service said:\n%s", started.output.String())
			}
		}()
		started.Stop(t)
	})

	deadline := time.Now().Add(serviceStartLimit)
	for {
		if response, err := http.Get(started.URL + "/health"); err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return started
			}
		}
		select {
		case <-started.ended:
			require.FailNow(t, "the service ended while starting", "%v", started.endError)
		case <-time.After(50 * time.Millisecond):
			require.True(t, time.Now().Before(deadline), "the service was not healthy within %s", serviceStartLimit)
		}
	}
}

// unusedPort returns a port nobody listens on, and never the same one twice. Asking the system for one instead would let
// a parallel test be given the same port before the service listens on it.
func unusedPort(t *testing.T) string {
	t.Helper()
	for {
		number := firstServicePort + servicePortsGiven.Add(1)
		require.Less(t, number, int32(firstPortOfTheSystem), "no port is left for a service")
		port := strconv.Itoa(int(number))
		if listener, err := net.Listen("tcp", ":"+port); err == nil {
			require.NoError(t, listener.Close())
			return port
		}
	}
}

// Stop asks the service to end, as a deployment does, and fails the test when it does not end well.
func (s *service) Stop(t *testing.T) {
	t.Helper()
	select {
	case <-s.ended:
		return
	default:
	}
	require.NoError(t, s.running.Process.Signal(syscall.SIGTERM))
	select {
	case <-s.ended:
		require.NoError(t, s.endError)
	case <-time.After(serviceStopLimit):
		_ = s.running.Process.Kill()
		<-s.ended
		require.Fail(t, "the service did not stop within "+serviceStopLimit.String())
	}
}

// Store runs statements for what only an operator or time itself can bring about.
func (s *service) Store(t *testing.T, statements string) {
	t.Helper()
	_, err := s.database.Exec(t.Context(), statements)
	require.NoError(t, err)
}
