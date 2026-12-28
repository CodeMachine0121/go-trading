package connectorauthorization

import (
	"context"
	"errors"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// singleUseCodes keeps an authorization code to one exchange: a code presented again has leaked, so the sign-in it opened is ended.
type singleUseCodes struct {
	connectorAuthorizationCodeRepository IConnectorAuthorizationCodeRepository
	sessionChainRevoker                  ISessionChainRevoker
}

// unredeemed answers an unknown code and a replayed one with the same refusal.
func (s singleUseCodes) unredeemed(
	ctx context.Context, codeDigest string,
) (ConnectorAuthorizationCodeDomain, error) {
	storedCode, findError := s.connectorAuthorizationCodeRepository.FindByDigest(ctx, codeDigest)
	if errors.Is(findError, ErrConnectorAuthorizationCodeNotFound) {
		return ConnectorAuthorizationCodeDomain{}, ErrConnectorGrantInvalid
	}
	if findError != nil {
		return ConnectorAuthorizationCodeDomain{}, findError
	}

	authorizationCode := storedCode.ToDomain()
	if authorizationCode.IsRedeemed() {
		return ConnectorAuthorizationCodeDomain{}, s.revokedReplay(ctx, authorizationCode)
	}

	return authorizationCode, nil
}

// redeem stores the session the code opens, unless a concurrent exchange of the same code was faster.
func (s singleUseCodes) redeem(
	ctx context.Context, codeDigest string, codeID uint, session user.Session,
) (user.Session, error) {
	savedSession, redeemError := s.connectorAuthorizationCodeRepository.Redeem(ctx, codeID, session)
	if !errors.Is(redeemError, ErrConnectorAuthorizationCodeAlreadyRedeemed) {
		return savedSession, redeemError
	}

	// The winner's chain is only known after it committed.
	redeemedCode, rereadError := s.connectorAuthorizationCodeRepository.FindByDigest(ctx, codeDigest)
	if rereadError != nil {
		return user.Session{}, rereadError
	}

	return user.Session{}, s.revokedReplay(ctx, redeemedCode.ToDomain())
}

// revokedReplay tears down the chain a replayed code produced; failing to revoke fails the request.
func (s singleUseCodes) revokedReplay(
	ctx context.Context, authorizationCode ConnectorAuthorizationCodeDomain,
) error {
	if authorizationCode.IsRedeemed() {
		if revokeError := s.sessionChainRevoker.RevokeChain(
			ctx, authorizationCode.SessionChainID()); revokeError != nil {
			return revokeError
		}
	}

	return ErrConnectorGrantInvalid
}
