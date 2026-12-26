//go:build acceptance

package acceptance

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	password      = "made-up-Passw0rd"
	finishedLimit = time.Minute
)

var (
	momentPattern = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)`)
	secondPattern = regexp.MustCompile(`:\d{10}\b`)
	// Two access tokens of one user made in the same second are the same, so they are not told apart by name.
	accessTokenPattern = regexp.MustCompile(`eyJ[\w-]+\.[\w-]+\.[\w-]+`)
)

// journey is a visit to one feature. It writes every request and its whole answer down, and compares the record with the
// one kept in testdata. What differs from run to run stands in the record under a name: {now} for a moment since the
// test began, {access token}, {outside} for the address of the outside world, and the name a step remembered a value by.
type journey struct {
	service  *service
	began    time.Time
	record   strings.Builder
	names    []string
	valuesOf map[string]string
}

// step is one request. "{name}" in it stands for a value a step before remembered.
type step struct {
	as     string
	method string
	path   string
	body   string
	// remembers keeps fields of the answer, by the name they get. "field?key" is the value of a query key in an address,
	// and the field Location is the header.
	remembers map[string]string
	// until repeats the request until the answer holds this text, and only writes that answer down.
	until string
}

func newJourney(visited *service) *journey {
	return &journey{service: visited, began: time.Now().Add(-time.Minute), valuesOf: map[string]string{}}
}

// SignIn makes a user who may do everything a user may, and remembers the access token under the user's name.
func (j *journey) SignIn(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		credential := fmt.Sprintf(`{"email":"%s@example.com","password":%q}`, name, password)
		status, _, _ := j.ask(t, step{method: http.MethodPost, path: "/users", body: credential})
		require.Equal(t, http.StatusCreated, status)
		j.service.Store(t, `UPDATE "Users" SET is_enabled = true WHERE email = '`+name+`@example.com'`)
		status, headers, answer := j.ask(t, step{method: http.MethodPost, path: "/sessions", body: credential})
		require.Equal(t, http.StatusOK, status, answer)
		j.remember(t, map[string]string{name: "accessToken"}, headers, answer)
	}
}

// Take does the steps in order and writes them down.
func (j *journey) Take(t *testing.T, steps ...step) {
	t.Helper()
	for _, taken := range steps {
		status, headers, answer := j.ask(t, taken)
		for deadline := time.Now().Add(finishedLimit); taken.until != "" && !strings.Contains(answer, taken.until); {
			require.True(t, time.Now().Before(deadline), "%s never answered %s: %s", taken.path, taken.until, answer)
			time.Sleep(100 * time.Millisecond)
			status, headers, answer = j.ask(t, taken)
		}
		j.remember(t, taken.remembers, headers, answer)

		_, _ = fmt.Fprintf(&j.record, "%s %s", taken.method, taken.path)
		if taken.as != "" {
			_, _ = fmt.Fprintf(&j.record, " as %s", taken.as)
		}
		if taken.body != "" {
			_, _ = fmt.Fprintf(&j.record, "\n> %s", taken.body)
		}
		_, _ = fmt.Fprintf(&j.record, "\n%d %s\n", status, headers.Get("Content-Type"))
		if location := headers.Get("Location"); location != "" {
			_, _ = fmt.Fprintf(&j.record, "Location: %s\n", location)
		}
		_, _ = fmt.Fprintf(&j.record, "%s\n\n", strings.TrimSuffix(answer, "\n"))
	}
}

// Note writes down something seen elsewhere than in an answer.
func (j *journey) Note(format string, values ...any) {
	_, _ = fmt.Fprintf(&j.record, format+"\n\n", values...)
}

// Compare ends the journey. UPDATE_GOLDEN=1 keeps the record instead, which is only right for a new step.
func (j *journey) Compare(t *testing.T, name string) {
	t.Helper()
	record := accessTokenPattern.ReplaceAllString(j.record.String(), "{access token}")
	record = strings.ReplaceAll(record, j.service.World.address, "{outside}")
	for _, remembered := range j.names {
		record = strings.ReplaceAll(record, j.valuesOf[remembered], "{"+remembered+"}")
	}
	record = momentPattern.ReplaceAllStringFunc(record, func(text string) string {
		if moment, err := time.Parse(time.RFC3339, text); err != nil || moment.Before(j.began) {
			return text
		}
		return "{now}"
	})
	record = secondPattern.ReplaceAllStringFunc(record, func(text string) string {
		if second, err := strconv.ParseInt(text[1:], 10, 64); err != nil || second < j.began.Unix() {
			return text
		}
		return ":{now}"
	})

	path := filepath.Join("testdata", name+".golden.txt")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		require.Empty(t, os.Getenv("CI"), "a record is never written in CI")
		require.NoError(t, os.WriteFile(path, []byte(record), 0o600))
		return
	}
	kept, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(kept), record)
}

func (j *journey) ask(t *testing.T, asked step) (int, http.Header, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(
		t.Context(), asked.method, j.service.URL+j.filledIn(asked.path), strings.NewReader(j.filledIn(asked.body)))
	require.NoError(t, err)
	if strings.HasPrefix(asked.body, "{") || strings.HasPrefix(asked.body, "[") {
		request.Header.Set("Content-Type", "application/json")
	} else if asked.body != "" {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if asked.as != "" {
		request.Header.Set("Authorization", "Bearer "+j.valuesOf[asked.as])
	}
	client := http.Client{Timeout: finishedLimit, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return response.StatusCode, response.Header, string(answer)
}

func (j *journey) remember(t *testing.T, fields map[string]string, headers http.Header, answer string) {
	t.Helper()
	for name, field := range fields {
		field, key, isAddress := strings.Cut(field, "?")
		value := headers.Get(field)
		if value == "" {
			content := map[string]json.RawMessage{}
			require.NoError(t, json.Unmarshal([]byte(answer), &content), answer)
			require.NoError(t, json.Unmarshal(content[field], &value), "%s has no text %s", answer, field)
		}
		if isAddress {
			address, err := url.Parse(value)
			require.NoError(t, err)
			value = address.Query().Get(key)
		}
		require.NotEmpty(t, value, "%s holds no %s", answer, field)
		if _, known := j.valuesOf[name]; !known {
			j.names = append(j.names, name)
		}
		j.valuesOf[name] = value
	}
}

func (j *journey) filledIn(text string) string {
	for name, value := range j.valuesOf {
		text = strings.ReplaceAll(text, "{"+name+"}", value)
	}

	return text
}
