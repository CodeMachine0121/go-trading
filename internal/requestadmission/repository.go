package requestadmission

// IAccessTokenReader tells request admission whose access token a request carries.
type IAccessTokenReader interface {
	// UserIdentifiedBy returns the token's user, or an error for any token that does not hold.
	UserIdentifiedBy(accessToken string) (uint, error)
}
