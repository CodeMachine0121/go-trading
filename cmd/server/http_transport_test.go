package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewOutboundHttpTransport_TunesConnectionPoolAndReusesConnections(t *testing.T) {
	transport := newOutboundHttpTransport()
	t.Cleanup(transport.CloseIdleConnections)

	assert.Equal(t, 100, transport.MaxIdleConns)
	assert.Equal(t, 32, transport.MaxIdleConnsPerHost)
	assert.Equal(t, 64, transport.MaxConnsPerHost)
	assert.Equal(t, 90*time.Second, transport.IdleConnTimeout)
	assert.Zero(t, transport.ResponseHeaderTimeout)
	assert.True(t, transport.ForceAttemptHTTP2)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte("ok"))
	}))
	t.Cleanup(server.Close)

	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: transport,
	}

	reused := false
	for attempt := 0; attempt < 2; attempt++ {
		trace := &httptrace.ClientTrace{
			GotConn: func(info httptrace.GotConnInfo) {
				if attempt == 1 {
					reused = info.Reused
				}
			},
		}
		request, err := http.NewRequestWithContext(
			httptrace.WithClientTrace(t.Context(), trace),
			http.MethodGet,
			server.URL,
			nil,
		)
		require.NoError(t, err)

		response, err := client.Do(request)
		require.NoError(t, err)
		_, err = io.Copy(io.Discard, response.Body)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
	}

	assert.True(t, reused, "second request to the same host should reuse the pooled keep-alive connection")
}
