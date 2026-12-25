package requestadmission

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=requestadmission -self_package=github.com/CodeMachine0121/go-trading/internal/requestadmission -mock_names=IAccessTokenReader=MockAccessTokenReader

// IAccessTokenReader tells request admission whose access token a request carries.
type IAccessTokenReader interface {
	// UserIdentifiedBy returns the token's user, or an error for any token that does not hold.
	UserIdentifiedBy(accessToken string) (uint, error)
}
