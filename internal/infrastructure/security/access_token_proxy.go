package security

import (
	"fmt"
	"strconv"

	"github.com/golang-jwt/jwt/v5"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// accessTokenSigningMethod uses a shared HMAC key because only this service reads its tokens; switch to a key pair via
// a new implementation if that changes.
var accessTokenSigningMethod = jwt.SigningMethodHS256

// acceptedSigningMethods pins the algorithm so a token's header cannot claim a weaker one, such as none.
var acceptedSigningMethods = []string{accessTokenSigningMethod.Alg()}

// accessTokenWireClaims carries the connector as client_id, the claim name RFC 9068 §2.2 gives it.
type accessTokenWireClaims struct {
	jwt.RegisteredClaims
	ClientIdentifier string `json:"client_id,omitempty"`
}

// AccessTokenProxy issues stateless signed tokens, so they cannot be revoked before expiry.
type AccessTokenProxy struct {
	signingKey []byte
}

func NewAccessTokenProxy(signingKey string) *AccessTokenProxy {
	return &AccessTokenProxy{signingKey: []byte(signingKey)}
}

// Issue refuses to sign without a key rather than producing forgeable tokens.
func (p *AccessTokenProxy) Issue(
	claims user.AccessTokenClaimsVo,
) (user.AccessTokenVo, error) {
	if len(p.signingKey) == 0 {
		return user.AccessTokenVo{}, fmt.Errorf(
			"%w: 尚未設定憑證簽章鑰匙", user.ErrAccessTokenUnavailable)
	}

	wireClaims := accessTokenWireClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatUint(uint64(claims.UserID), 10),
			ExpiresAt: jwt.NewNumericDate(claims.ExpiresAt),
		},
		ClientIdentifier: claims.ConnectorClientIdentifier,
	}
	if claims.Audience != "" {
		wireClaims.Audience = jwt.ClaimStrings{claims.Audience}
	}

	signedToken, err := jwt.NewWithClaims(accessTokenSigningMethod, wireClaims).
		SignedString(p.signingKey)
	if err != nil {
		return user.AccessTokenVo{}, fmt.Errorf(
			"%w: %w", user.ErrAccessTokenUnavailable, err)
	}

	return user.AccessTokenVo{AccessToken: signedToken, ExpiresAt: claims.ExpiresAt.UTC()}, nil
}

// ClaimsOf returns one refusal for every invalid token so nothing about the token is revealed; the audience is not
// checked here because the service accepts tokens with or without one.
func (p *AccessTokenProxy) ClaimsOf(accessToken string) (user.AccessTokenClaimsVo, error) {
	if len(p.signingKey) == 0 {
		return user.AccessTokenClaimsVo{}, user.ErrAuthenticationRequired
	}

	wireClaims := accessTokenWireClaims{}

	_, err := jwt.ParseWithClaims(
		accessToken,
		&wireClaims,
		func(*jwt.Token) (any, error) { return p.signingKey, nil },
		jwt.WithValidMethods(acceptedSigningMethods),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return user.AccessTokenClaimsVo{}, user.ErrAuthenticationRequired
	}

	userID, err := strconv.ParseUint(wireClaims.Subject, 10, strconv.IntSize)
	if err != nil || userID == 0 {
		return user.AccessTokenClaimsVo{}, user.ErrAuthenticationRequired
	}

	audience := ""
	if len(wireClaims.Audience) > 0 {
		audience = wireClaims.Audience[0]
	}

	return user.AccessTokenClaimsVo{
		UserID:                    uint(userID),
		Audience:                  audience,
		ConnectorClientIdentifier: wireClaims.ClientIdentifier,
		ExpiresAt:                 wireClaims.ExpiresAt.UTC(),
	}, nil
}

func (p *AccessTokenProxy) UserIdentifiedBy(accessToken string) (uint, error) {
	claims, err := p.ClaimsOf(accessToken)
	if err != nil {
		return 0, err
	}

	return claims.UserID, nil
}
