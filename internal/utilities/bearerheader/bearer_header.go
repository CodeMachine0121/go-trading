// Package bearerheader reads the token out of an Authorization header, the same way for everybody who asks who is
// calling.
package bearerheader

import "strings"

// AccessToken is empty when the header is missing or not a bearer token; the scheme is compared case-insensitively.
func AccessToken(authorizationHeader string) string {
	scheme, token, _ := strings.Cut(authorizationHeader, " ")
	if !strings.EqualFold(scheme, "bearer") {
		return ""
	}

	return strings.TrimSpace(token)
}
