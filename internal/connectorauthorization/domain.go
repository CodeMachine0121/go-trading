package connectorauthorization

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

type ConnectorAuthorizationRequestDomain struct {
	authorizationRequest ConnectorAuthorizationRequest
	trustedRedirectUris  []string
}

func NewConnectorAuthorizationRequestDomain(
	authorizationRequest ConnectorAuthorizationRequest, trustedRedirectUris []string,
) ConnectorAuthorizationRequestDomain {
	return ConnectorAuthorizationRequestDomain{
		authorizationRequest: authorizationRequest,
		trustedRedirectUris:  trustedRedirectUris,
	}
}

// IsOpen treats the expiry instant itself as past, a decided request as gone, and one without a resource as gone too since its code could never be exchanged.
func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) IsOpen(now time.Time) bool {
	return connectorAuthorizationRequestDomain.authorizationRequest.Resource != "" &&
		connectorAuthorizationRequestDomain.authorizationRequest.DecidedAt == nil &&
		now.Before(connectorAuthorizationRequestDomain.authorizationRequest.ExpiresAt)
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) ID() uint {
	return connectorAuthorizationRequestDomain.authorizationRequest.ID
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) ConnectorClientIdentifier() string {
	return connectorAuthorizationRequestDomain.authorizationRequest.ConnectorClientIdentifier
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) ToDto(
	clientName string,
) ConnectorAuthorizationRequestDto {
	return ConnectorAuthorizationRequestDto{
		ClientName: clientName,
		ExpiresAt:  connectorAuthorizationRequestDomain.authorizationRequest.ExpiresAt.UTC(),
	}
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) ToAuthorizationCode(
	userID uint, codeDigest string, now time.Time, lifetime time.Duration,
) ConnectorAuthorizationCode {
	authorizationRequest := connectorAuthorizationRequestDomain.authorizationRequest

	return ConnectorAuthorizationCode{
		CodeDigest:                codeDigest,
		UserID:                    userID,
		ConnectorClientIdentifier: authorizationRequest.ConnectorClientIdentifier,
		RedirectUri:               authorizationRequest.RedirectUri,
		CodeChallenge:             authorizationRequest.CodeChallenge,
		Resource:                  authorizationRequest.Resource,
		ExpiresAt:                 now.Add(lifetime).UTC(),
		CreatedAt:                 now.UTC(),
	}
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) ApprovalRedirect(
	code string,
) (ConnectorAuthorizationRedirectDto, error) {
	return connectorAuthorizationRequestDomain.redirectWith(url.Values{"code": {code}})
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) DenialRedirect() (
	ConnectorAuthorizationRedirectDto, error,
) {
	return connectorAuthorizationRequestDomain.redirectWith(url.Values{"error": {"access_denied"}})
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) redirectWith(
	parameters url.Values,
) (ConnectorAuthorizationRedirectDto, error) {
	authorizationRequest := connectorAuthorizationRequestDomain.authorizationRequest

	redirectUri, redirectUriError := NewConnectorRedirectUriDomain(
		authorizationRequest.RedirectUri, connectorAuthorizationRequestDomain.trustedRedirectUris)
	if redirectUriError != nil {
		return ConnectorAuthorizationRedirectDto{}, redirectUriError
	}
	if authorizationRequest.State != "" {
		parameters.Set("state", authorizationRequest.State)
	}

	return ConnectorAuthorizationRedirectDto{RedirectTo: redirectUri.WithParameters(parameters)}, nil
}

var ErrConnectorRedirectUriInvalid = errors.New("送回地址只能是本機的 http 位址")

var ErrConnectorClientMetadataInvalid = errors.New("外掛登記內容不合格")

var ErrConnectorClientNotFound = errors.New("外掛不存在")

// ErrConnectorRedirectUriNotRegistered is never answered with a redirect, since the address itself is untrusted.
var ErrConnectorRedirectUriNotRegistered = errors.New("送回地址不是這個外掛登記過的")

// ErrConnectorAuthorizationRequestNotFound covers unknown, expired and already decided alike.
var ErrConnectorAuthorizationRequestNotFound = errors.New("這筆外掛授權請求不存在、已過期或已經決定過")

var ErrConnectorAuthorizationCodeNotFound = errors.New("authorization code not found")

// ErrConnectorAuthorizationCodeAlreadyRedeemed reports the write-time single-use check; callers treat it as reuse.
var ErrConnectorAuthorizationCodeAlreadyRedeemed = errors.New("authorization code already redeemed")

// ErrConnectorResourceInvalid is only ever sent back to a trusted redirect address, as invalid_target.
var ErrConnectorResourceInvalid = errors.New("對象服務（resource）必須是完整的 https 網址（本機可用 http），且不得帶 #、? 或帳號密碼")

var ErrConnectorTokenRequestInvalid = errors.New("換授權的請求缺少必要資料或格式不合格")

var ErrConnectorGrantTypeUnsupported = errors.New("只支援 authorization_code 與 refresh_token")

// ErrConnectorGrantInvalid covers every refused code alike so nothing about the code is revealed.
var ErrConnectorGrantInvalid = errors.New("授權碼無效")

const (
	connectorCodeChallengeMethod    = "S256"
	connectorEchoedValueLengthLimit = 2048
)

// connectorCodeChallengeShape is an unpadded base64url SHA-256 digest, the only challenge S256 can produce (RFC 7636 §4.2).
var connectorCodeChallengeShape = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// ConnectorAuthorizationStartDomain is built only after the redirect address is trusted, so every refusal here may be sent back to it.
type ConnectorAuthorizationStartDomain struct {
	startDto    ConnectorAuthorizationStartDto
	redirectUri ConnectorRedirectUriDomain
}

func NewConnectorAuthorizationStartDomain(
	startDto ConnectorAuthorizationStartDto, redirectUri ConnectorRedirectUriDomain,
) ConnectorAuthorizationStartDomain {
	return ConnectorAuthorizationStartDomain{startDto: startDto, redirectUri: redirectUri}
}

// RefusalRedirect sends the browser back to the connector when the request is incomplete; scope is deliberately not looked at, but a resource is required so no connector token can pass for a web one.
func (connectorAuthorizationStartDomain ConnectorAuthorizationStartDomain) RefusalRedirect() (
	ConnectorAuthorizationRedirectDto, bool,
) {
	startDto := connectorAuthorizationStartDomain.startDto
	errorCode, description := "invalid_request", ""
	_, resourceError := NewConnectorResourceDomain(startDto.Resource)
	switch {
	case startDto.ResponseType != connectorCodeResponseType:
		description = "只支援授權碼（response_type=code）"
	case startDto.CodeChallenge == "":
		description = "缺少挑戰（code_challenge）"
	case startDto.CodeChallengeMethod != connectorCodeChallengeMethod:
		description = "挑戰方式只支援 S256"
	case !connectorCodeChallengeShape.MatchString(startDto.CodeChallenge):
		description = "挑戰（code_challenge）必須是 43 字元的 base64url"
	case len(startDto.State) > connectorEchoedValueLengthLimit ||
		len(startDto.Resource) > connectorEchoedValueLengthLimit:
		description = "請求內容過長"
	case startDto.Resource == "":
		description = "缺少對象服務（resource）"
	case resourceError != nil:
		errorCode, description = "invalid_target", resourceError.Error()
	default:
		return ConnectorAuthorizationRedirectDto{}, false
	}

	parameters := url.Values{
		"error":             {errorCode},
		"error_description": {description},
	}
	if startDto.State != "" {
		parameters.Set("state", startDto.State)
	}

	return ConnectorAuthorizationRedirectDto{
		RedirectTo: connectorAuthorizationStartDomain.redirectUri.WithParameters(parameters),
	}, true
}

func (connectorAuthorizationStartDomain ConnectorAuthorizationStartDomain) ToEntity(
	requestIdentifier string, now time.Time, lifetime time.Duration,
) ConnectorAuthorizationRequest {
	startDto := connectorAuthorizationStartDomain.startDto

	return ConnectorAuthorizationRequest{
		RequestIdentifier:         requestIdentifier,
		ConnectorClientIdentifier: startDto.ClientIdentifier,
		RedirectUri:               startDto.RedirectUri,
		CodeChallenge:             startDto.CodeChallenge,
		State:                     startDto.State,
		Resource:                  startDto.Resource,
		ExpiresAt:                 now.Add(lifetime).UTC(),
		CreatedAt:                 now.UTC(),
	}
}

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

	if strings.EqualFold(address.Scheme, "https") &&
		slices.ContainsFunc(trustedRedirectUris, func(trustedEntry string) bool {
			if !strings.Contains(trustedEntry, "*") {
				return trustedEntry == rawAddress
			}
			prefix, valid := newTrustedRedirectUriPrefix(trustedEntry)

			return valid && prefix.matches(address, rawAddress)
		}) {
		return ConnectorRedirectUriDomain{address: address}, nil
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

// ConnectorResourceDomain is the service a connector's tokens are bound to; RFC 8707 §2 requires an absolute address without a fragment and advises against a query.
type ConnectorResourceDomain struct {
	address *url.URL
}

// NewConnectorResourceDomain allows plain http only on loopback, so a local connector server can still be developed against.
func NewConnectorResourceDomain(rawResource string) (ConnectorResourceDomain, error) {
	address, parseError := url.Parse(rawResource)
	if parseError != nil ||
		address.Hostname() == "" ||
		address.User != nil ||
		strings.ContainsAny(rawResource, "#?") {
		return ConnectorResourceDomain{}, ErrConnectorResourceInvalid
	}

	loopback := slices.ContainsFunc(loopbackHostnames, func(loopbackHostname string) bool {
		return strings.EqualFold(address.Hostname(), loopbackHostname)
	})
	if !strings.EqualFold(address.Scheme, "https") && (!loopback || !strings.EqualFold(address.Scheme, "http")) {
		return ConnectorResourceDomain{}, ErrConnectorResourceInvalid
	}

	return ConnectorResourceDomain{address: address}, nil
}
