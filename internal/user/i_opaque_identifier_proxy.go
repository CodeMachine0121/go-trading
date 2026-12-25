package user

//go:generate go tool mockgen -source=i_opaque_identifier_proxy.go -destination=i_opaque_identifier_proxy_mock.go -package=user -self_package=github.com/CodeMachine0121/go-trading/internal/user -mock_names=IOpaqueIdentifierProxy=MockOpaqueIdentifierProxy

// IOpaqueIdentifierProxy mints unguessable identifiers such as client ids, request ids and authorization codes; refresh tokens stay with IRefreshTokenProxy.
type IOpaqueIdentifierProxy interface {
	// Mint returns the identifier together with a digest, for identifiers that must be stored only as a digest.
	Mint() (OpaqueIdentifierVo, error)
	// DigestOf is deterministic so an identifier stored as a digest can be looked up.
	DigestOf(identifier string) string
}
