package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestCurrentTimeIsNowInUtc(t *testing.T) {
	reportedTime := currentTime()

	assert.Equal(t, time.UTC, reportedTime.Location())
	assert.WithinDuration(t, time.Now().UTC(), reportedTime, time.Second)
}
