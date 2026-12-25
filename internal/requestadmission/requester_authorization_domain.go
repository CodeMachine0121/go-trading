package requestadmission

import "strings"

// RequesterAuthorizationDomain is the Authorization header read only to tell requesters apart, not to let anyone in.
type RequesterAuthorizationDomain struct {
	header string
}

func NewRequesterAuthorizationDomain(header string) RequesterAuthorizationDomain {
	return RequesterAuthorizationDomain{header: header}
}

// AccessToken is empty when the header is missing or not a bearer token; the scheme is compared case-insensitively.
func (authorizationDomain RequesterAuthorizationDomain) AccessToken() string {
	scheme, token, _ := strings.Cut(authorizationDomain.header, " ")
	if !strings.EqualFold(scheme, "bearer") {
		return ""
	}

	return strings.TrimSpace(token)
}
