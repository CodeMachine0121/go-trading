package main

import (
	"net/http"
	"time"
)

const (
	outboundMaxIdleConns        = 100
	outboundMaxIdleConnsPerHost = 32
	outboundMaxConnsPerHost     = 64
	outboundIdleConnTimeout     = 90 * time.Second
)

// newOutboundHttpTransport clones http.DefaultTransport so proxy, HTTP/2, dialer keep-alive, and TLS timeouts stay
// intact while raising per-host pooling far above Go's default of two idle connections. ResponseHeaderTimeout remains
// zero so long assistant turns are governed solely by each request's context deadline.
func newOutboundHttpTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = outboundMaxIdleConns
	transport.MaxIdleConnsPerHost = outboundMaxIdleConnsPerHost
	transport.MaxConnsPerHost = outboundMaxConnsPerHost
	transport.IdleConnTimeout = outboundIdleConnTimeout
	transport.ResponseHeaderTimeout = 0

	return transport
}
