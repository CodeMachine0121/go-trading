package venuehttp

import (
	"net/http"
	"time"
)

const (
	marketDataMaxIdleConns        = 100
	marketDataMaxIdleConnsPerHost = 32
	marketDataMaxConnsPerHost     = 64
	marketDataIdleConnTimeout     = 90 * time.Second
)

// marketDataTransport pools keep-alive connections across all market-data proxies while staying bulkhead-isolated from
// exchange trading and assistant traffic. ResponseHeaderTimeout stays zero so long archive downloads are governed only
// by each client's Timeout and request context.
var marketDataTransport = func() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = marketDataMaxIdleConns
	transport.MaxIdleConnsPerHost = marketDataMaxIdleConnsPerHost
	transport.MaxConnsPerHost = marketDataMaxConnsPerHost
	transport.IdleConnTimeout = marketDataIdleConnTimeout
	transport.ResponseHeaderTimeout = 0

	return transport
}()

// NewHttpClient gives a venue its own time limit and every venue the same pooled connections.
func NewHttpClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: marketDataTransport,
	}
}
