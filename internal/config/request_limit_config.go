package config

import "time"

// RequestLimitConfig bounds what one client can ask of the service; defaults sit far above what the front end
// and the MCP plugin need.
type RequestLimitConfig struct {
	// TrustedProxyCidrs empty means no forwarding header is believed.
	TrustedProxyCidrs []string
	// ClientIpHeaders are read, in order, only when the direct peer is a trusted proxy.
	ClientIpHeaders []string
	BodyLimitBytes  int64
	ReadTimeout     time.Duration
	IdleTimeout     time.Duration
	// RequestsPerMinute and RequestBurst apply per requester: the signed-in user, otherwise the address.
	RequestsPerMinute int
	RequestBurst      int
	// CredentialRequestsPerMinute and CredentialRequestBurst apply per address to register, sign-in, renewal and
	// password change, each of which costs a deliberately slow hash.
	CredentialRequestsPerMinute int
	CredentialRequestBurst      int
	// OAuthTokenRequestsPerMinute and OAuthTokenRequestBurst apply per address to OAuth token exchanges and renewals.
	OAuthTokenRequestsPerMinute int
	OAuthTokenRequestBurst      int
	// IntrospectionRequestsPerMinute and IntrospectionRequestBurst apply per verified user (or address for invalid
	// tokens) on /oauth/introspection.
	IntrospectionRequestsPerMinute int
	IntrospectionRequestBurst      int
	LiveStreamsPerClient           int
	LiveStreamsTotal               int
}

func newRequestLimitConfig() RequestLimitConfig {
	return RequestLimitConfig{
		TrustedProxyCidrs: commaSeparatedList("TRUSTED_PROXY_CIDRS"),
		ClientIpHeaders: commaSeparatedListWithDefault(
			"CLIENT_IP_HEADERS", []string{"X-Forwarded-For", "X-Real-IP"}),
		BodyLimitBytes: int64(positiveIntWithDefault("REQUEST_BODY_LIMIT_KILOBYTES", 1024)) << 10,
		ReadTimeout:    positiveDurationWithDefault("SERVER_READ_TIMEOUT_SECONDS", 30, time.Second),
		// Above the reverse proxy's 90-second idle timeout, so the proxy never reuses a connection we just closed.
		IdleTimeout:       positiveDurationWithDefault("SERVER_IDLE_TIMEOUT_SECONDS", 120, time.Second),
		RequestsPerMinute: positiveIntWithDefault("RATE_LIMIT_REQUESTS_PER_MINUTE", 600),
		RequestBurst:      positiveIntWithDefault("RATE_LIMIT_BURST", 120),
		CredentialRequestsPerMinute: positiveIntWithDefault(
			"RATE_LIMIT_CREDENTIAL_REQUESTS_PER_MINUTE", 10),
		CredentialRequestBurst: positiveIntWithDefault("RATE_LIMIT_CREDENTIAL_BURST", 10),
		OAuthTokenRequestsPerMinute: positiveIntWithDefault(
			"RATE_LIMIT_OAUTH_TOKEN_REQUESTS_PER_MINUTE", 60),
		OAuthTokenRequestBurst: positiveIntWithDefault("RATE_LIMIT_OAUTH_TOKEN_BURST", 20),
		IntrospectionRequestsPerMinute: positiveIntWithDefault(
			"RATE_LIMIT_INTROSPECTION_REQUESTS_PER_MINUTE", 600),
		IntrospectionRequestBurst: positiveIntWithDefault("RATE_LIMIT_INTROSPECTION_BURST", 120),
		LiveStreamsPerClient:      positiveIntWithDefault("LIVE_STREAM_CONNECTIONS_PER_CLIENT", 20),
		LiveStreamsTotal:          positiveIntWithDefault("LIVE_STREAM_CONNECTIONS_TOTAL", 1000),
	}
}
