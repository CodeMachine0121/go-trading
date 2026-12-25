package domains

import "strings"

// BearerAuthorizationDomain is the Authorization header a user signs their requests with.
type BearerAuthorizationDomain struct {
	header string
}

func NewBearerAuthorizationDomain(header string) BearerAuthorizationDomain {
	return BearerAuthorizationDomain{header: header}
}

// AccessToken is empty when the header is missing or not a bearer token; the scheme is compared case-insensitively.
func (authorizationDomain BearerAuthorizationDomain) AccessToken() string {
	scheme, token, _ := strings.Cut(authorizationDomain.header, " ")
	if !strings.EqualFold(scheme, "bearer") {
		return ""
	}

	return strings.TrimSpace(token)
}
