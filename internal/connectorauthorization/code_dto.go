package connectorauthorization

// ConnectorAuthorizationCodeExchangeDto is what a connector sends to exchange a code. CodeVerifier proves that it is
// the one that asked for it.
type ConnectorAuthorizationCodeExchangeDto struct {
	Code             string
	RedirectUri      string
	ClientIdentifier string
	CodeVerifier     string
}
