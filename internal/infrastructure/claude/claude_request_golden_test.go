package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
)

const assistantRequestsGolden = "testdata/assistant_requests.golden.txt"

// TestClaudeAssistantProxy_TheAssistantIsAskedAndReadAsItAlwaysHas holds what is sent to the byte, since the cached
// part of it must never move, and what an answer is taken for.
func TestClaudeAssistantProxy_TheAssistantIsAskedAndReadAsItAlwaysHas(t *testing.T) {
	looked := aTurnRequest()
	looked.Rounds = []assistant.AssistantQueryRoundVo{
		{Narration: "先看一下", Exchanges: []assistant.AssistantQueryExchangeVo{
			{Call: assistant.AssistantQueryCallVo{CallID: "call_1", Name: "list_trading_symbols", Arguments: `{"symbol":"BTCUSDT"}`}, Outcome: "[]"},
			{Call: assistant.AssistantQueryCallVo{CallID: "call_2", Name: "list_trading_symbols", Arguments: `{}`}, Outcome: "不行", Rejected: true},
		}},
		{Exchanges: []assistant.AssistantQueryExchangeVo{
			{Call: assistant.AssistantQueryCallVo{CallID: "call_3", Name: "list_trading_symbols", Arguments: `{"b":1,"a":2}`}, Outcome: "ok"},
		}},
	}
	spent := looked
	spent.QueryLimitReached = true
	spentAtOnce := aTurnRequest()
	spentAtOnce.QueryLimitReached = true
	unreadableTool := aTurnRequest()
	unreadableTool.Declarations = []assistant.AssistantQueryDeclarationVo{{Name: "broken", ArgumentSchema: `{"properties":1}`}}
	bareTool := aTurnRequest()
	bareTool.Declarations = []assistant.AssistantQueryDeclarationVo{{Name: "bare", ArgumentSchema: `{}`}}

	const (
		mixed = `{"id":"m","type":"message","role":"assistant","model":"x","stop_reason":"tool_use","content":[` +
			`{"type":"text","text":"甲"},{"type":"tool_use","id":"c1","name":"n1","input":{"b": 1,"a":[2]}},` +
			`{"type":"thinking","thinking":"hm","signature":"s"},{"type":"text","text":"乙"},{"type":"tool_use","id":"c2","name":"n2","input":{}}],` +
			`"usage":{"input_tokens":1,"output_tokens":20,"cache_creation_input_tokens":300,"cache_read_input_tokens":4000}}`
		refused = `{"type":"error","error":{"type":"invalid_request_error","message":"no"}}`
	)

	recorded := strings.Builder{}
	for _, step := range []struct {
		name       string
		request    assistant.AssistantTurnRequestVo
		statusCode int
		answer     string
	}{
		{"a first question", aTurnRequest(), 200, answeredResponse},
		{"after two rounds of queries", looked, 200, mixed},
		{"queries spent after two rounds", spent, 200, answeredResponse},
		{"queries spent at once", spentAtOnce, 200, answeredResponse},
		{"nothing to say", assistant.AssistantTurnRequestVo{QueryLimitReached: true, AnswerLengthLimit: 1}, 200, answeredResponse},
		{"a tool without arguments", bareTool, 200, answeredResponse},
		{"a tool nobody can read", unreadableTool, 200, answeredResponse},
		{"refused", aTurnRequest(), 400, refused},
	} {
		fmt.Fprintf(&recorded, "=== %s\n", step.name)
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			sent, err := io.ReadAll(request.Body)
			assert.NoError(t, err)
			indented := bytes.Buffer{}
			assert.NoError(t, json.Indent(&indented, sent, "", " "))
			fmt.Fprintf(&recorded, "%s %s key=%s version=%s\n%s\n", request.Method, request.URL,
				request.Header.Get("X-Api-Key"), request.Header.Get("Anthropic-Version"), indented.String())
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(step.statusCode)
			_, _ = writer.Write([]byte(step.answer))
		}))

		reply, err := NewClaudeAssistantProxy("test-key", "claude-opus-5", "low", server.URL, 5*time.Second, nil).
			Reply(t.Context(), step.request)
		described := strings.ReplaceAll(fmt.Sprintf("%+v | %v", reply, err), server.URL, "claude")
		server.Close()
		fmt.Fprintf(&recorded, "-> %s\n", described)
	}

	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(assistantRequestsGolden, []byte(recorded.String()), 0o600))
	}
	golden, err := os.ReadFile(assistantRequestsGolden)
	require.NoError(t, err)
	assert.Equal(t, string(golden), recorded.String())
}
