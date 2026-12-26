package connectorauthorization

import (
	"net/url"
	"strings"
)

const connectorRedirectUriLengthLimit = 2048

var loopbackHostnames = []string{"localhost", "127.0.0.1", "::1"}

// ConnectorRedirectUriDomain accepts plain-http loopback addresses and, for hosted connectors, only the https exact addresses or /* path prefixes the operator trusts: any other reachable address would let a stranger collect someone else's code.
type ConnectorRedirectUriDomain struct {
	address  *url.URL
	loopback bool
}

func NewConnectorRedirectUriDomain(
	rawAddress string, trustedRedirectUris []string,
) (ConnectorRedirectUriDomain, error) {
	if len(rawAddress) > connectorRedirectUriLengthLimit {
		return ConnectorRedirectUriDomain{}, ErrConnectorRedirectUriInvalid
	}

	address, parseError := url.Parse(rawAddress)
	if parseError != nil ||
		address.User != nil ||
		address.Fragment != "" ||
		strings.Contains(rawAddress, "#") {
		return ConnectorRedirectUriDomain{}, ErrConnectorRedirectUriInvalid
	}

	if strings.EqualFold(address.Scheme, "https") {
		for _, trustedEntry := range trustedRedirectUris {
			if !strings.Contains(trustedEntry, "*") {
				if trustedEntry == rawAddress {
					return ConnectorRedirectUriDomain{address: address}, nil
				}
				continue
			}

			if prefix, valid := newTrustedRedirectUriPrefix(trustedEntry); valid && prefix.matches(address, rawAddress) {
				return ConnectorRedirectUriDomain{address: address}, nil
			}
		}
	}

	if !strings.EqualFold(address.Scheme, "http") {
		return ConnectorRedirectUriDomain{}, ErrConnectorRedirectUriInvalid
	}
	for _, loopbackHostname := range loopbackHostnames {
		if strings.EqualFold(address.Hostname(), loopbackHostname) {
			return ConnectorRedirectUriDomain{address: address, loopback: true}, nil
		}
	}

	return ConnectorRedirectUriDomain{}, ErrConnectorRedirectUriInvalid
}

// Matches ignores the port only between loopback addresses, per RFC 8252 §7.3: a loopback connector picks a fresh port on every launch.
func (connectorRedirectUriDomain ConnectorRedirectUriDomain) Matches(
	other ConnectorRedirectUriDomain,
) bool {
	if !connectorRedirectUriDomain.loopback || !other.loopback {
		return connectorRedirectUriDomain.address.String() == other.address.String()
	}

	return strings.EqualFold(connectorRedirectUriDomain.address.Scheme, other.address.Scheme) &&
		strings.EqualFold(connectorRedirectUriDomain.address.Hostname(), other.address.Hostname()) &&
		connectorRedirectUriDomain.address.EscapedPath() == other.address.EscapedPath() &&
		connectorRedirectUriDomain.address.RawQuery == other.address.RawQuery
}

// WithParameters keeps any query the connector registered and adds the given parameters to it.
func (connectorRedirectUriDomain ConnectorRedirectUriDomain) WithParameters(parameters url.Values) string {
	address := *connectorRedirectUriDomain.address
	query := address.Query()
	for name, values := range parameters {
		query[name] = values
	}
	address.RawQuery = query.Encode()

	return address.String()
}

type trustedRedirectUriPrefix struct {
	hostname string
	port     string
	path     string
}

func newTrustedRedirectUriPrefix(rawRule string) (trustedRedirectUriPrefix, bool) {
	prefixRaw, hasWildcardSuffix := strings.CutSuffix(rawRule, "*")
	if !hasWildcardSuffix || !strings.HasSuffix(prefixRaw, "/") || strings.Contains(prefixRaw, "*") {
		return trustedRedirectUriPrefix{}, false
	}
	if strings.ContainsAny(prefixRaw, "?#") {
		return trustedRedirectUriPrefix{}, false
	}

	prefixUrl, parseError := url.Parse(prefixRaw)
	if parseError != nil ||
		!strings.EqualFold(prefixUrl.Scheme, "https") ||
		prefixUrl.Hostname() == "" ||
		prefixUrl.User != nil {
		return trustedRedirectUriPrefix{}, false
	}

	prefixPath := rawUrlPath(prefixRaw)
	trimmedPrefixPath := strings.TrimPrefix(strings.TrimSuffix(prefixPath, "/"), "/")
	if prefixPath != prefixUrl.EscapedPath() || !hasCleanPathSegments(trimmedPrefixPath) {
		return trustedRedirectUriPrefix{}, false
	}

	return trustedRedirectUriPrefix{
		hostname: prefixUrl.Hostname(),
		port:     prefixUrl.Port(),
		path:     prefixPath,
	}, true
}

func (trustedRedirectUriPrefix trustedRedirectUriPrefix) matches(address *url.URL, rawAddress string) bool {
	if strings.Contains(rawAddress, "?") {
		return false
	}
	if !strings.EqualFold(address.Hostname(), trustedRedirectUriPrefix.hostname) ||
		address.Port() != trustedRedirectUriPrefix.port {
		return false
	}

	rawPath := rawUrlPath(rawAddress)
	if rawPath != address.EscapedPath() {
		return false
	}

	suffix, hasPrefix := strings.CutPrefix(rawPath, trustedRedirectUriPrefix.path)
	if !hasPrefix {
		return false
	}

	return hasCleanPathSegments(suffix)
}

func rawUrlPath(rawUrl string) string {
	_, afterAuthorityStart, _ := strings.Cut(rawUrl, "://")
	slashIndex := strings.IndexByte(afterAuthorityStart, '/')
	if slashIndex < 0 {
		return ""
	}

	return afterAuthorityStart[slashIndex:]
}

func hasCleanPathSegments(escapedPath string) bool {
	lowered := strings.ToLower(escapedPath)
	if strings.Contains(lowered, "%2f") ||
		strings.Contains(lowered, "%5c") ||
		strings.Contains(lowered, "%2e") {
		return false
	}

	for segment := range strings.SplitSeq(escapedPath, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}

	return true
}
