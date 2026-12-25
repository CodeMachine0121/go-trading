//go:build acceptance

package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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

// Linux cannot name a program whose whole path is longer than 4096 bytes, so a service started from there, by a
// shorter path relative to its folder, does not find its own binary.
func TestAServiceThatCannotFindItsOwnBinaryRefusesToStart(t *testing.T) {
	t.Parallel()
	if prepared.template == "" {
		t.Skip("TEST_POSTGRES_DSN is not set")
	}
	if runtime.GOOS != "linux" {
		t.Skip("only Linux loses a program's own path this way")
	}
	const halfOfTheLongestPath = 2048
	folderName := strings.Repeat("d", 200)
	deepFolders := strings.Repeat(folderName+"/", halfOfTheLongestPath/len(folderName)+1)
	workingFolder := filepath.Join(t.TempDir(), deepFolders)
	require.NoError(t, os.MkdirAll(workingFolder, 0o755))
	workingRoot, err := os.OpenRoot(workingFolder)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, workingRoot.Close()) })
	require.NoError(t, workingRoot.MkdirAll(filepath.Clean(deepFolders), 0o755))
	binary, err := os.ReadFile(filepath.Join(prepared.folder, "server"))
	require.NoError(t, err)
	require.NoError(t, workingRoot.WriteFile(deepFolders+"server", binary, 0o755))

	tests := []struct {
		name            string
		trustedProxies  string
		expectedRefusal string
	}{
		{
			name:            "readable proxy ranges: the missing binary is the reason",
			trustedProxies:  "10.42.0.0/16",
			expectedRefusal: `failed to locate the server binary for script compartments: .+`,
		},
		{
			name:            "unreadable proxy ranges too: the ranges are the reason, because they are checked first",
			trustedProxies:  "not-a-range",
			expectedRefusal: `invalid TRUSTED_PROXY_CIDRS: invalid IP address: not-a-range`,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			refused := exec.CommandContext(t.Context(), "./"+deepFolders+"server")
			refused.Dir = workingFolder
			refused.Env = append(databaseEnvironment(prepared.address.Database),
				"SERVER_PORT="+unusedPort(t), "BACKGROUND_JOBS_ENABLED=false",
				"TRUSTED_PROXY_CIDRS="+testCase.trustedProxies)

			output, err := refused.CombinedOutput()

			var exitError *exec.ExitError
			require.ErrorAs(t, err, &exitError)
			assert.Equal(t, 1, exitError.ExitCode())
			assert.Regexp(t, `(?m)^\S+ \S+ `+testCase.expectedRefusal+`$`, string(output))
		})
	}
}
