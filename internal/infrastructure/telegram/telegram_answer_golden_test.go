package telegram

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const deliveriesGolden = "testdata/deliveries.golden.txt"

// TestADeliveryIsSentAndReadAsItAlwaysHas holds the request to the byte, and what every status with every body is taken for.
func TestADeliveryIsSentAndReadAsItAlwaysHas(t *testing.T) {
	bodies := []string{
		`{"ok":true}`,
		`{"ok":false,"description":"Something new"}`,
		`{"ok":false,"description":"Bad Request: CHAT not found","parameters":{"retry_after":7}}`,
		// These cannot be read whole, but part of them can.
		`{"ok":true,"error_code":"x","description":"chat not found"}`,
		`{"ok":true,"description":"chat not found","parameters":{"retry_after":"7"}}`,
		`{"ok":true} trailing`,
		`{"ok":true`,
		`<html>chat not found</html>`,
		``,
	}
	recorded := strings.Builder{}
	seenRequest := ""
	for _, statusCode := range []int{200, 201, 400, 401, 403, 404, 409, 429, 500, 502} {
		for _, body := range bodies {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				dumped, dumpError := httputil.DumpRequest(request, true)
				assert.NoError(t, dumpError)
				if sent := strings.ReplaceAll(string(dumped), request.Host, "telegram"); sent != seenRequest {
					seenRequest = sent
					fmt.Fprintf(&recorded, "%s\n", strings.ReplaceAll(sent, "\r\n", "\n"))
				}
				writer.WriteHeader(statusCode)
				_, _ = writer.Write([]byte(body))
			}))

			result, err := NewTelegramMessageDeliveryProxy(server.URL+"//", server.Client()).
				Deliver(t.Context(), aCredential, "哈囉 <b>&</b>\n\"第二行\"")
			server.Close()

			fmt.Fprintf(&recorded, "%d %s\n    -> %+v | %v\n", statusCode, body, result, err)
		}
	}

	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(deliveriesGolden, []byte(recorded.String()), 0o600))
	}
	golden, readError := os.ReadFile(deliveriesGolden)
	require.NoError(t, readError)
	assert.Equal(t, string(golden), recorded.String())
}

// TestADeliveryThatCannotBeBuiltNeverSaysTheToken holds the one error text that could carry the address.
func TestADeliveryThatCannotBeBuiltNeverSaysTheToken(t *testing.T) {
	_, err := NewTelegramMessageDeliveryProxy("http://bad host", http.DefaultClient).Deliver(t.Context(), aCredential, "哈囉")

	assert.EqualError(t, err, "build message request failed")
}
