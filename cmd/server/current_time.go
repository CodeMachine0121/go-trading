package main

import "time"

// currentTime is the moment every feature, job and proxy is told, always in UTC.
func currentTime() time.Time {
	return time.Now().UTC()
}
