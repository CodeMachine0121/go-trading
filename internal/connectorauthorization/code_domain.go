package connectorauthorization

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"regexp"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

type ConnectorAuthorizationCodeDomain struct {
	authorizationCode ConnectorAuthorizationCode
}

func NewConnectorAuthorizationCodeDomain(
	authorizationCode ConnectorAuthorizationCode,
) ConnectorAuthorizationCodeDomain {
	return ConnectorAuthorizationCodeDomain{authorizationCode: authorizationCode}
}

func (connectorAuthorizationCodeDomain ConnectorAuthorizationCodeDomain) ID() uint {
	return connectorAuthorizationCodeDomain.authorizationCode.ID
}

func (connectorAuthorizationCodeDomain ConnectorAuthorizationCodeDomain) UserID() uint {
	return connectorAuthorizationCodeDomain.authorizationCode.UserID
}

// ToAccessTokenClaims marks the token with both the audience and the connector, so it can never pass for a web sign-in.
func (connectorAuthorizationCodeDomain ConnectorAuthorizationCodeDomain) ToAccessTokenClaims(
	expiresAt time.Time,
) user.AccessTokenClaimsVo {
	authorizationCode := connectorAuthorizationCodeDomain.authorizationCode

	return user.AccessTokenClaimsVo{
		UserID:                    authorizationCode.UserID,
		Audience:                  authorizationCode.Resource,
		ConnectorClientIdentifier: authorizationCode.ConnectorClientIdentifier,
		ExpiresAt:                 expiresAt,
	}
}

func (connectorAuthorizationCodeDomain ConnectorAuthorizationCodeDomain) Redeemed() bool {
	return connectorAuthorizationCodeDomain.authorizationCode.SessionChainID != ""
}

func (connectorAuthorizationCodeDomain ConnectorAuthorizationCodeDomain) SessionChainID() string {
	return connectorAuthorizationCodeDomain.authorizationCode.SessionChainID
}

func (connectorAuthorizationCodeDomain ConnectorAuthorizationCodeDomain) Expired(now time.Time) bool {
	return !now.Before(connectorAuthorizationCodeDomain.authorizationCode.ExpiresAt)
}

// Accepts compares the redirect address exactly (no port leniency here) and proves possession via S256; a code bound to no resource predates the requirement and is refused.
func (connectorAuthorizationCodeDomain ConnectorAuthorizationCodeDomain) Accepts(
	exchange ConnectorAuthorizationCodeExchangeDomain,
) bool {
	authorizationCode := connectorAuthorizationCodeDomain.authorizationCode
	verifierDigest := sha256.Sum256([]byte(exchange.CodeVerifier()))
	derivedChallenge := base64.RawURLEncoding.EncodeToString(verifierDigest[:])

	return authorizationCode.Resource != "" &&
		authorizationCode.ConnectorClientIdentifier == exchange.ClientIdentifier() &&
		authorizationCode.RedirectUri == exchange.RedirectUri() &&
		subtle.ConstantTimeCompare([]byte(derivedChallenge), []byte(authorizationCode.CodeChallenge)) == 1
}

// ToSession opens a new chain identified by the renewal-token digest, remembering the connector and audience.
func (connectorAuthorizationCodeDomain ConnectorAuthorizationCodeDomain) ToSession(
	refreshTokenDigest string, now time.Time, lifetime time.Duration,
) user.Session {
	authorizationCode := connectorAuthorizationCodeDomain.authorizationCode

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

func (connectorAuthorizationCodeExchangeDomain ConnectorAuthorizationCodeExchangeDomain) Code() string {
	return connectorAuthorizationCodeExchangeDomain.exchangeDto.Code
}

func (connectorAuthorizationCodeExchangeDomain ConnectorAuthorizationCodeExchangeDomain) ClientIdentifier() string {
	return connectorAuthorizationCodeExchangeDomain.exchangeDto.ClientIdentifier
}

func (connectorAuthorizationCodeExchangeDomain ConnectorAuthorizationCodeExchangeDomain) RedirectUri() string {
	return connectorAuthorizationCodeExchangeDomain.exchangeDto.RedirectUri
}

func (connectorAuthorizationCodeExchangeDomain ConnectorAuthorizationCodeExchangeDomain) CodeVerifier() string {
	return connectorAuthorizationCodeExchangeDomain.exchangeDto.CodeVerifier
}
