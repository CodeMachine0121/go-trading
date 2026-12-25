//go:build acceptance

package acceptance

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAServiceWithAnUnreadableProxyRangeRefusesToStart(t *testing.T) {
	t.Parallel()
	if prepared.template == "" {
		t.Skip("TEST_POSTGRES_DSN is not set")
	}
	refused := exec.CommandContext(t.Context(), filepath.Join(prepared.folder, "server"))
	refused.Dir = t.TempDir()
	// The service only connects before it refuses, so the database the tests were given stays as it is.
	refused.Env = append(databaseEnvironment(prepared.address.Database),
		"SERVER_PORT="+unusedPort(t), "BACKGROUND_JOBS_ENABLED=false", "TRUSTED_PROXY_CIDRS=not-a-range")

	output, err := refused.CombinedOutput()

	var exitError *exec.ExitError
	require.ErrorAs(t, err, &exitError)
	assert.Equal(t, 1, exitError.ExitCode())
	assert.Regexp(t, `(?m)^\S+ \S+ invalid TRUSTED_PROXY_CIDRS: invalid IP address: not-a-range$`, string(output))
}
