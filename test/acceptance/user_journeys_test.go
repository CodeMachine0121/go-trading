//go:build acceptance

package acceptance

import (
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

func TestUserJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	const credential = `{"email":"trader@example.com","password":"` + password + `"}`

	visit.Take(t,
		step{method: "GET", path: "/health"},
		step{method: "GET", path: "/no-such-path"},
		step{method: "GET", path: "/users/me"},
		step{method: "POST", path: "/users", body: `[]`},
		step{method: "POST", path: "/users", body: `{"email":"trader","password":"short"}`},
		step{method: "POST", path: "/users", body: credential},
		step{method: "POST", path: "/users", body: credential},
		// Not enabled yet, a user can sign in but do nothing more.
		step{method: "POST", path: "/sessions", body: credential,
			remembers: map[string]string{"waiting": "accessToken", "waitingRefresh": "refreshToken"}},
		step{as: "waiting", method: "GET", path: "/users/me"},
		step{as: "waiting", method: "GET", path: "/strategy-scripts"},
	)
	visit.service.Store(t, `UPDATE "Users" SET is_enabled = true`)
	visit.Take(t,
		step{method: "POST", path: "/sessions", body: `{"email":"trader@example.com","password":"wrong"}`},
		step{method: "POST", path: "/sessions", body: credential,
			remembers: map[string]string{"trader": "accessToken", "refresh": "refreshToken"}},
		step{as: "trader", method: "GET", path: "/users/me"},
		step{method: "POST", path: "/sessions/renewal", body: `{"refreshToken":"{refresh}"}`,
			remembers: map[string]string{"renewed": "accessToken", "renewedRefresh": "refreshToken"}},
		step{as: "renewed", method: "POST", path: "/users/me/password", body: `{"currentPassword":"wrong","newPassword":"another-Passw0rd"}`},
		step{as: "renewed", method: "POST", path: "/users/me/password", body: `{"currentPassword":"` + password + `","newPassword":"another-Passw0rd"}`},
		step{method: "POST", path: "/sessions", body: `{"email":"trader@example.com","password":"another-Passw0rd"}`,
			remembers: map[string]string{"again": "accessToken", "againRefresh": "refreshToken"}},
		step{method: "POST", path: "/sessions/revocation", body: `{"refreshToken":"{againRefresh}"}`},
		step{method: "POST", path: "/sessions/renewal", body: `{"refreshToken":"{againRefresh}"}`},
		// A user who may do everything a user may is still no administrator.
		step{as: "again", method: "GET", path: "/symbol-screening-runs"},
	)
	visit.Compare(t, "user")
}

func TestConnectorAuthorizationJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")
	const verifier = "made-up-verifier-that-is-long-enough-for-the-rule-1234567890"
	digest := sha256.Sum256([]byte(verifier))
	start := "/oauth/authorize?response_type=code&client_id={client}&redirect_uri=http://localhost:7777/callback" +
		"&code_challenge=" + base64.RawURLEncoding.EncodeToString(digest[:]) + "&code_challenge_method=S256&state=kept&resource=http://localhost:8080"

	visit.Take(t,
		step{method: "GET", path: "/.well-known/oauth-authorization-server"},
		step{method: "POST", path: "/oauth/register", body: `{"redirect_uris":["http://evil.example.com/callback"],"client_name":"Evil"}`},
		step{method: "POST", path: "/oauth/register", body: `{"redirect_uris":["http://localhost:7777/callback"],"client_name":"Connector"}`,
			remembers: map[string]string{"client": "client_id"}},
		step{method: "GET", path: start, remembers: map[string]string{"denied": "Location?request"}},
		step{method: "GET", path: "/oauth/authorization-requests/{denied}"},
		step{method: "POST", path: "/oauth/authorization-requests/{denied}/denial"},
		step{method: "GET", path: "/oauth/authorization-requests/{denied}"},
		step{method: "GET", path: start, remembers: map[string]string{"approved": "Location?request"}},
		step{method: "POST", path: "/oauth/authorization-requests/{approved}/approval"},
		step{as: "trader", method: "POST", path: "/oauth/authorization-requests/{approved}/approval",
			remembers: map[string]string{"code": "redirectTo?code"}},
		step{method: "POST", path: "/oauth/token", body: "grant_type=password"},
		step{method: "POST", path: "/oauth/token", body: "grant_type=authorization_code&code={code}&client_id={client}" +
			"&redirect_uri=http://localhost:7777/callback&code_verifier=" + verifier,
			remembers: map[string]string{"connector": "access_token", "connectorRefresh": "refresh_token"}},
		step{method: "POST", path: "/oauth/introspection", body: "token={connector}"},
		step{method: "POST", path: "/oauth/introspection", body: "token=made-up"},
		step{as: "connector", method: "GET", path: "/users/me"},
		// A connector may not do what only a person at the web page may.
		step{as: "connector", method: "GET", path: "/users/me/binance-trading-key"},
		step{method: "POST", path: "/oauth/token", body: "grant_type=refresh_token&refresh_token={connectorRefresh}&client_id={client}",
			remembers: map[string]string{"renewed": "access_token", "renewedRefresh": "refresh_token"}},
	)
	visit.Compare(t, "connector_authorization")
}

func TestTelegramDeliveryJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")

	visit.Take(t,
		step{as: "trader", method: "GET", path: "/users/me/telegram-delivery"},
		step{as: "trader", method: "POST", path: "/users/me/telegram-delivery/test-message", body: `{"message":"Hello"}`},
		step{as: "trader", method: "PUT", path: "/users/me/telegram-delivery", body: `{"botToken":"","chatId":""}`},
		step{as: "trader", method: "PUT", path: "/users/me/telegram-delivery", body: `{"botToken":"123456:made-up-token","chatId":"404"}`},
		step{as: "trader", method: "POST", path: "/users/me/telegram-delivery/test-message", body: `{"message":"Hello"}`},
		step{as: "trader", method: "PUT", path: "/users/me/telegram-delivery", body: `{"botToken":"123456:made-up-token","chatId":"42"}`},
		step{as: "trader", method: "GET", path: "/users/me/telegram-delivery"},
		step{as: "trader", method: "POST", path: "/users/me/telegram-delivery/test-message", body: `{"message":"Hello"}`},
		step{as: "trader", method: "DELETE", path: "/users/me/telegram-delivery"},
		step{as: "trader", method: "GET", path: "/users/me/telegram-delivery"},
	)
	visit.Note("sent over Telegram: %q", visit.service.World.Messages())
	visit.Compare(t, "telegram_delivery")
}

func TestBinanceTradingKeyJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")

	visit.Take(t,
		step{as: "trader", method: "GET", path: "/users/me/binance-trading-key"},
		step{as: "trader", method: "PUT", path: "/users/me/binance-trading-key", body: `{"apiKey":"","secretKey":""}`},
		step{as: "trader", method: "PUT", path: "/users/me/binance-trading-key",
			body: `{"apiKey":"made-up-api-key-made-up-api-key-1234","secretKey":"made-up-secret-key-made-up-secret-5678"}`},
		step{as: "trader", method: "GET", path: "/users/me/binance-trading-key"},
		step{as: "trader", method: "GET", path: "/users/me/binance-trading-key/status"},
		step{as: "trader", method: "DELETE", path: "/users/me/binance-trading-key"},
		step{as: "trader", method: "GET", path: "/users/me/binance-trading-key/status"},
	)
	visit.Compare(t, "binance_trading_key")
}
