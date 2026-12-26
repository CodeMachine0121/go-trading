package testsupport

import (
	"testing"
	"time"
)

// NeverSleeps fails the test when the work under test waits, which only a write that failed makes it do.
func NeverSleeps(t *testing.T) func(time.Duration) {
	return func(pause time.Duration) { t.Errorf("nothing here waits, yet it slept %s", pause) }
}
