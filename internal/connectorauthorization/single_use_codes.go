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
func (codes singleUseCodes) unredeemed(
	executionContext context.Context, codeDigest string,
) (ConnectorAuthorizationCodeDomain, error) {
	storedCode, findError := codes.connectorAuthorizationCodeRepository.FindOneByDigest(executionContext, codeDigest)
	if errors.Is(findError, ErrConnectorAuthorizationCodeNotFound) {
		return ConnectorAuthorizationCodeDomain{}, ErrConnectorGrantInvalid
	}
	if findError != nil {
		return ConnectorAuthorizationCodeDomain{}, findError
	}

	authorizationCode := storedCode.ToDomain()
	if authorizationCode.Redeemed() {
		return ConnectorAuthorizationCodeDomain{}, codes.revokedReplay(executionContext, authorizationCode)
	}

	return authorizationCode, nil
}

// redeem stores the session the code opens, unless a concurrent exchange of the same code was faster.
func (codes singleUseCodes) redeem(
	executionContext context.Context, codeDigest string, codeID uint, session user.Session,
) (user.Session, error) {
	savedSession, redeemError := codes.connectorAuthorizationCodeRepository.Redeem(executionContext, codeID, session)
	if !errors.Is(redeemError, ErrConnectorAuthorizationCodeAlreadyRedeemed) {
		return savedSession, redeemError
	}

	// The winner's chain is only known after it committed.
	redeemedCode, rereadError := codes.connectorAuthorizationCodeRepository.FindOneByDigest(executionContext, codeDigest)
	if rereadError != nil {
		return user.Session{}, rereadError
	}

	return user.Session{}, codes.revokedReplay(executionContext, redeemedCode.ToDomain())
}

// revokedReplay tears down the chain a replayed code produced; failing to revoke fails the request.
func (codes singleUseCodes) revokedReplay(
	executionContext context.Context, authorizationCode ConnectorAuthorizationCodeDomain,
) error {
	if authorizationCode.Redeemed() {
		if revokeError := codes.sessionChainRevoker.RevokeChain(
			executionContext, authorizationCode.SessionChainID()); revokeError != nil {
			return revokeError
		}
	}

	return ErrConnectorGrantInvalid
}
