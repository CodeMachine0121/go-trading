package binance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// venueCall is one call to the venue, its outcome told as text.
type venueCall struct {
	name string
	ask  func(executionContext context.Context, address string, httpClient *http.Client) string
}

// venueAnswer is one way the venue may answer every request; no status means it hangs up without answering.
type venueAnswer struct {
	name       string
	statusCode int
	body       string
}

// recordVenueCalls makes every call against every answer, and writes down each request to the byte and what the call made of the answer.
func recordVenueCalls(t *testing.T, calls []venueCall, answers []venueAnswer) string {
	t.Helper()
	recorded := strings.Builder{}
	for _, call := range calls {
		fmt.Fprintf(&recorded, "=== %s\n", call.name)
		seenRequests := ""
		for _, answer := range answers {
			requests := strings.Builder{}
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				dumped, dumpError := httputil.DumpRequest(request, true)
				assert.NoError(t, dumpError)
				requests.WriteString(strings.ReplaceAll(string(dumped), request.Host, "venue"))
				if answer.statusCode == 0 {
					panic(http.ErrAbortHandler)
				}
				if strings.HasSuffix(answer.name, "cut short") {
					writer.Header().Set("Content-Length", "100000")
				}
				writer.WriteHeader(answer.statusCode)
				_, _ = writer.Write([]byte(answer.body))
			}))
			httpClient := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}}

			outcome := call.ask(t.Context(), server.URL, httpClient)
			httpClient.CloseIdleConnections()
			address := server.Listener.Addr().String()
			server.Close()

			// The requests are written out once, and again only when an answer led to others.
			if requests.String() != seenRequests {
				seenRequests = requests.String()
				recorded.WriteString(strings.ReplaceAll(seenRequests, "\r\n", "\n"))
			}
			// Every server listens on a port of its own.
			fmt.Fprintf(&recorded, "%s %d %s\n    -> %s\n",
				answer.name, answer.statusCode, answer.body, strings.ReplaceAll(outcome, address, "venue"))
		}
	}

	return recorded.String()
}

// assertMatchesGolden compares with the stored record; UPDATE_GOLDEN=1 writes it anew, which is only for added steps.
func assertMatchesGolden(t *testing.T, path string, recorded string) {
	t.Helper()
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(recorded), 0o600))
	}
	golden, readError := os.ReadFile(path)
	require.NoError(t, readError)
	assert.Equal(t, string(golden), recorded)
}
