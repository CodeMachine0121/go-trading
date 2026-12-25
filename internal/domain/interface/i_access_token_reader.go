package _interface

//go:generate go tool mockgen -source=i_access_token_reader.go -destination=mocks/mock_i_access_token_reader.go -package=mocks

// IAccessTokenReader tells request admission whose access token a request carries.
type IAccessTokenReader interface {
	// UserIdentifiedBy returns the token's user, or an error for any token that does not hold.
	UserIdentifiedBy(accessToken string) (uint, error)
}
