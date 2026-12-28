package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBaselineCount__Run(t *testing.T) {
	const start = "package main\n\nconst baseline = \"stood here\"\n\nvar agreedExceptions = []exceptionVo{\n"
	tests := []struct {
		name       string
		content    string
		wantCode   int
		wantOutput string
	}{
		{name: "no entry", content: start + "}\n", wantOutput: "0\n"},
		{name: "entries on one line each", wantOutput: "2\n",
			content: start + "\t{function: \"shop.greet\", reason: baseline},\n\t{function: \"shop.turn\", reason: baseline},\n}\n"},
		{name: "an entry over several lines counts", wantOutput: "1\n",
			content: start + "\t{\n\t\tfunction: \"shop.greet\",\n\t\treason:   baseline,\n\t},\n}\n"},
		{name: "an entry without field names counts", wantOutput: "1\n", content: start + "\t{\"shop.greet\", baseline},\n}\n"},
		{name: "a reason of its own and a comment do not count", wantOutput: "0\n",
			content: start + "\t// reason: baseline},\n\t{function: \"shop.greet\", reason: \"the owner agreed\"},\n}\n"},
		{name: "a file that cannot be read is not taken for an empty one", content: "package main\n\nvar (", wantCode: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "exceptions.go")
			require.NoError(t, os.WriteFile(path, []byte(tt.content), 0o600))
			var stdout, stderr bytes.Buffer

			code := baselineCount{path: path}.Run(&stdout, &stderr)

			assert.Equal(t, tt.wantCode, code)
			assert.Equal(t, tt.wantOutput, stdout.String())
			assert.Equal(t, tt.wantCode != 0, stderr.Len() > 0)
		})
	}
}
