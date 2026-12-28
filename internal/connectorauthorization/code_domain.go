package connectorauthorization

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"regexp"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// ConnectorAuthorizationCodeDomain decides whether a code may still be exchanged, and by whom.
type ConnectorAuthorizationCodeDomain struct {
	authorizationCode ConnectorAuthorizationCode
}

func (c ConnectorAuthorizationCodeDomain) ID() uint {
	return c.authorizationCode.ID
}

func (c ConnectorAuthorizationCodeDomain) UserID() uint {
	return c.authorizationCode.UserID
}

// ToAccessTokenClaims marks the token with both the audience and the connector, so it can never pass for a web sign-in.
func (c ConnectorAuthorizationCodeDomain) ToAccessTokenClaims(
	expiresAt time.Time,
) user.AccessTokenClaimsVo {
	authorizationCode := c.authorizationCode

	return user.AccessTokenClaimsVo{
		UserID:                    authorizationCode.UserID,
		Audience:                  authorizationCode.Resource,
		ConnectorClientIdentifier: authorizationCode.ConnectorClientIdentifier,
		ExpiresAt:                 expiresAt,
	}
}

func (c ConnectorAuthorizationCodeDomain) IsRedeemed() bool {
	return c.authorizationCode.SessionChainID != ""
}

func (c ConnectorAuthorizationCodeDomain) SessionChainID() string {
	return c.authorizationCode.SessionChainID
}

func (c ConnectorAuthorizationCodeDomain) IsExpired(now time.Time) bool {
	return !now.Before(c.authorizationCode.ExpiresAt)
}

// CanBeExchangedBy compares the redirect address exactly (no port leniency here) and proves possession via S256; a code
// bound to no resource predates the requirement and is refused.
func (c ConnectorAuthorizationCodeDomain) CanBeExchangedBy(
	exchange ConnectorAuthorizationCodeExchangeDomain,
) bool {
	authorizationCode := c.authorizationCode
	verifierDigest := sha256.Sum256([]byte(exchange.CodeVerifier()))
	derivedChallenge := base64.RawURLEncoding.EncodeToString(verifierDigest[:])

	return authorizationCode.Resource != "" &&
		authorizationCode.ConnectorClientIdentifier == exchange.ClientIdentifier() &&
		authorizationCode.RedirectUri == exchange.RedirectUri() &&
		subtle.ConstantTimeCompare([]byte(derivedChallenge), []byte(authorizationCode.CodeChallenge)) == 1
}

// ToSession opens a new chain identified by the renewal-token digest, remembering the connector and audience.
func (c ConnectorAuthorizationCodeDomain) ToSession(
	refreshTokenDigest string, now time.Time, lifetime time.Duration,
) user.Session {
	authorizationCode := c.authorizationCode

	return user.Session{
		UserID:                    authorizationCode.UserID,
		ChainID:                   refreshTokenDigest,
		RefreshTokenDigest:        refreshTokenDigest,
		ExpiresAt:                 now.Add(lifetime).UTC(),
		ConnectorClientIdentifier: authorizationCode.ConnectorClientIdentifier,
		Audience:                  authorizationCode.Resource,
	}
}

// connectorCodeVerifierShape is RFC 7636 §4.1: 43 to 128 unreserved characters.
var connectorCodeVerifierShape = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// ConnectorAuthorizationCodeExchangeDomain is a well-formed request to exchange a code; whether the code allows it is
// for ConnectorAuthorizationCodeDomain to say.
type ConnectorAuthorizationCodeExchangeDomain struct {
	exchangeDto ConnectorAuthorizationCodeExchangeDto
}

func NewConnectorAuthorizationCodeExchangeDomain(
	exchangeDto ConnectorAuthorizationCodeExchangeDto,
) (ConnectorAuthorizationCodeExchangeDomain, error) {
	if exchangeDto.Code == "" || exchangeDto.RedirectUri == "" ||
		exchangeDto.ClientIdentifier == "" || !connectorCodeVerifierShape.MatchString(exchangeDto.CodeVerifier) {
		return ConnectorAuthorizationCodeExchangeDomain{}, ErrConnectorTokenRequestInvalid
	}

	return ConnectorAuthorizationCodeExchangeDomain{exchangeDto: exchangeDto}, nil
}

func (c ConnectorAuthorizationCodeExchangeDomain) Code() string {
	return c.exchangeDto.Code
}

func (c ConnectorAuthorizationCodeExchangeDomain) ClientIdentifier() string {
	return c.exchangeDto.ClientIdentifier
}

func (c ConnectorAuthorizationCodeExchangeDomain) RedirectUri() string {
	return c.exchangeDto.RedirectUri
}

func (c ConnectorAuthorizationCodeExchangeDomain) CodeVerifier() string {
	return c.exchangeDto.CodeVerifier
}
