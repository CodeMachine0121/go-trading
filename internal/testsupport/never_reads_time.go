package testsupport

import (
	"testing"
	"time"
)

// NeverReadsTime fails the test when the work under test asks what time it is.
func NeverReadsTime(t *testing.T) func() time.Time {
	return func() time.Time {
		t.Errorf("nothing here depends on the time, yet it was read")

		return time.Time{}
	}
}
