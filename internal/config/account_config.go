package config

import (
	"strings"
	"time"
)

// AuthenticationConfig's signing key has no default, because a shared default key would let anyone
// forge tokens; unset means sign-in is refused.
type AuthenticationConfig struct {
	AccessTokenSigningKey string
	// AccessTokenLifetime is short because access tokens cannot be revoked, so it bounds how long a
	// signed-out token keeps working.
	AccessTokenLifetime time.Duration
	// RefreshTokenLifetime restarts at every renewal.
	RefreshTokenLifetime time.Duration
	// UserCacheTtl bounds how long an activated user's identity stays remembered in memory; zero disables caching.
	UserCacheTtl time.Duration
}

func newAuthenticationConfig() AuthenticationConfig {
	return AuthenticationConfig{
		AccessTokenSigningKey: stringWithDefault("AUTH_ACCESS_TOKEN_SIGNING_KEY", ""),
		// Named MINUTES (not the old HOURS) so an existing value of 24 is ignored rather than
		// silently reinterpreted.
		AccessTokenLifetime:  positiveDurationWithDefault("AUTH_ACCESS_TOKEN_LIFETIME_MINUTES", 15, time.Minute),
		RefreshTokenLifetime: positiveDurationWithDefault("AUTH_REFRESH_TOKEN_LIFETIME_DAYS", 30, 24*time.Hour),
		UserCacheTtl:         time.Duration(intWithDefault("AUTH_USER_CACHE_TTL_SECONDS", 0, 30)) * time.Second,
	}
}

// AccountActivationConfig has defaults because neither value is a secret.
type AccountActivationConfig struct {
	RequestMailbox string
	// SubjectPrefix is followed by the applicant's address so the inbox reads as a list of
	// applicants.
	SubjectPrefix string
}

func newAccountActivationConfig() AccountActivationConfig {
	return AccountActivationConfig{
		RequestMailbox: stringWithDefault(
			"ACCOUNT_ACTIVATION_REQUEST_MAILBOX", "james.afternoon.dev@gmail.com"),
		SubjectPrefix: stringWithDefault(
			"ACCOUNT_ACTIVATION_SUBJECT_PREFIX", "go-trading 開通申請"),
	}
}

// SignInLockoutConfig is configurable mainly so tests need not wait out a week-long lock.
type SignInLockoutConfig struct {
	FailureThreshold int
	LockoutDuration  time.Duration
}

func newSignInLockoutConfig() SignInLockoutConfig {
	return SignInLockoutConfig{
		FailureThreshold: positiveIntWithDefault("AUTH_SIGN_IN_FAILURE_THRESHOLD", 3),
		// A week is deliberate: short locks barely slow automated guessing, and with few users
		// an unlock is just one edited row.
		LockoutDuration: positiveDurationWithDefault("AUTH_SIGN_IN_LOCKOUT_DAYS", 7, 24*time.Hour),
	}
}

// SecretsConfig's key has no default, because a shared default key would leave secrets effectively
// in the open; unset means no secret can be stored.
type SecretsConfig struct {
	// SealKey is 32 bytes base64-encoded; any other length counts as no key rather than being
	// padded or truncated.
	SealKey string
}

func newSecretsConfig() SecretsConfig {
	return SecretsConfig{
		SealKey: stringWithDefault("SECRET_SEAL_KEY", ""),
	}
}

// ConnectorAuthorizationConfig takes public addresses from configuration rather than the request, because the proxies
// in front rewrite the scheme to http.
type ConnectorAuthorizationConfig struct {
	PublicBaseUrl       string
	FrontendBaseUrl     string
	TrustedRedirectUris []string
}

func newConnectorAuthorizationConfig(frontendBaseUrl string) ConnectorAuthorizationConfig {
	return ConnectorAuthorizationConfig{
		PublicBaseUrl:   strings.TrimRight(stringWithDefault("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		FrontendBaseUrl: frontendBaseUrl,
		TrustedRedirectUris: commaSeparatedListWithDefault("CONNECTOR_TRUSTED_REDIRECT_URIS", []string{
			"https://claude.ai/api/mcp/auth_callback",
			"https://claude.com/api/mcp/auth_callback",
			"https://oauth-redirect.googleusercontent.com/r/*",
			"https://oauth-redirect.googleusercontent.com/a/*",
			"https://oauth-redirect-sandbox.googleusercontent.com/r/*",
			"https://oauth-redirect-sandbox.googleusercontent.com/a/*",
			"https://oauth-redirect-test.googleusercontent.com/r/*",
			"https://oauth-redirect-test.googleusercontent.com/a/*",
		}),
	}
}
