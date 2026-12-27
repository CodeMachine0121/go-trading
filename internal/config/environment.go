package config

import (
	"cmp"
	"os"
	"strconv"
	"strings"
	"time"
)

// intWithDefault falls back to defaultValue for anything unreadable or below least.
func intWithDefault(key string, least int, defaultValue int) int {
	value, parseError := strconv.Atoi(os.Getenv(key))
	if parseError != nil || value < least {
		return defaultValue
	}

	return value
}

// positiveIntWithDefault treats zero or less as a mistake.
func positiveIntWithDefault(key string, defaultValue int) int {
	return intWithDefault(key, 1, defaultValue)
}

// positiveDurationWithDefault reads a whole number of units, and treats zero or less as a mistake.
func positiveDurationWithDefault(key string, defaultValue int, unit time.Duration) time.Duration {
	return time.Duration(positiveIntWithDefault(key, defaultValue)) * unit
}

// jobIntervalWithDefault treats zero or less as switching the job off, not as a mistake.
func jobIntervalWithDefault(key string, defaultValue int, unit time.Duration) time.Duration {
	value, parseError := strconv.Atoi(os.Getenv(key))
	if parseError != nil {
		return time.Duration(defaultValue) * unit
	}
	if value <= 0 {
		return 0
	}

	return time.Duration(value) * unit
}

// timeOfDayWithDefault parses HH:MM into an offset from midnight.
func timeOfDayWithDefault(key string, defaultValue time.Duration) time.Duration {
	timeOfDay, parseError := time.Parse("15:04", os.Getenv(key))
	if parseError != nil {
		return defaultValue
	}

	return time.Duration(timeOfDay.Hour())*time.Hour + time.Duration(timeOfDay.Minute())*time.Minute
}

func stringWithDefault(key string, defaultValue string) string {
	return cmp.Or(os.Getenv(key), defaultValue)
}

func commaSeparatedListWithDefault(key string, defaultValue []string) []string {
	entries := commaSeparatedList(key)
	if len(entries) == 0 {
		return defaultValue
	}

	return entries
}

// commaSeparatedList trims entries and drops empty ones; a missing variable is an empty list.
func commaSeparatedList(key string) []string {
	entries := make([]string, 0)
	for _, entry := range strings.Split(os.Getenv(key), ",") {
		trimmedEntry := strings.TrimSpace(entry)
		if trimmedEntry != "" {
			entries = append(entries, trimmedEntry)
		}
	}

	return entries
}
