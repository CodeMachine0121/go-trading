package security

import (
	"fmt"
	"strconv"

	"github.com/golang-jwt/jwt/v5"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// accessTokenSigningMethod uses a shared HMAC key because only this service reads its tokens; switch to a key pair via a new implementation if that changes.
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
func (accessTokenProxy *AccessTokenProxy) Issue(
	claims user.AccessTokenClaimsVo,
) (user.AccessTokenVo, error) {
	if len(accessTokenProxy.signingKey) == 0 {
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

	signedToken, signError := jwt.NewWithClaims(accessTokenSigningMethod, wireClaims).
		SignedString(accessTokenProxy.signingKey)
	if signError != nil {
		return user.AccessTokenVo{}, fmt.Errorf(
			"%w: %w", user.ErrAccessTokenUnavailable, signError)
	}

	return user.AccessTokenVo{AccessToken: signedToken, ExpiresAt: claims.ExpiresAt.UTC()}, nil
}

// ClaimsOf returns one refusal for every invalid token so nothing about the token is revealed; the audience is not checked here because the service accepts tokens with or without one.
func (accessTokenProxy *AccessTokenProxy) ClaimsOf(accessToken string) (user.AccessTokenClaimsVo, error) {
	if len(accessTokenProxy.signingKey) == 0 {
		return user.AccessTokenClaimsVo{}, user.ErrAuthenticationRequired
	}

	wireClaims := accessTokenWireClaims{}

	_, parseError := jwt.ParseWithClaims(
		accessToken,
		&wireClaims,
		func(*jwt.Token) (any, error) { return accessTokenProxy.signingKey, nil },
		jwt.WithValidMethods(acceptedSigningMethods),
		jwt.WithExpirationRequired(),
	)
	if parseError != nil {
		return user.AccessTokenClaimsVo{}, user.ErrAuthenticationRequired
	}

	userID, parseIdentifierError := strconv.ParseUint(wireClaims.Subject, 10, strconv.IntSize)
	if parseIdentifierError != nil || userID == 0 {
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

func (accessTokenProxy *AccessTokenProxy) UserIdentifiedBy(accessToken string) (uint, error) {
	claims, claimsError := accessTokenProxy.ClaimsOf(accessToken)
	if claimsError != nil {
		return 0, claimsError
	}

	return claims.UserID, nil
}
