package config

import (
	"crypto/rand"
	"os"
	"time"
)

// ReplicaConfig names this server among its replicas; the name only says who holds a lease or claim right now.
type ReplicaConfig struct {
	Name string
	// HeartbeatInterval is how often this replica says it is alive; three missed beats make its unfinished work count as interrupted.
	HeartbeatInterval time.Duration
}

// newReplicaConfig names a replica without a name after its host (the pod name in Kubernetes) with a random tail, so two
// processes on one host never share a name and never both believe they hold the duty.
func newReplicaConfig() ReplicaConfig {
	hostname, hostnameError := os.Hostname()
	if hostnameError != nil || hostname == "" {
		hostname = "replica"
	}

	return ReplicaConfig{
		Name:              stringWithDefault("REPLICA_NAME", hostname+"-"+rand.Text()[:8]),
		HeartbeatInterval: positiveDurationWithDefault("REPLICA_HEARTBEAT_INTERVAL_SECONDS", 10, time.Second),
	}
}

// JobLeadershipConfig tunes how the replica on duty is chosen; the lease must outlast a renewal plus the safety margin.
type JobLeadershipConfig struct {
	LeaseDuration time.Duration
	RenewInterval time.Duration
	// SafetyMargin is how much earlier than the stored lease a replica stops acting as on duty.
	SafetyMargin time.Duration
}

func newJobLeadershipConfig() JobLeadershipConfig {
	return JobLeadershipConfig{
		LeaseDuration: positiveDurationWithDefault("JOB_LEADERSHIP_LEASE_SECONDS", 30, time.Second),
		RenewInterval: positiveDurationWithDefault("JOB_LEADERSHIP_RENEW_INTERVAL_SECONDS", 10, time.Second),
		SafetyMargin:  positiveDurationWithDefault("JOB_LEADERSHIP_SAFETY_MARGIN_SECONDS", 5, time.Second),
	}.consistent()
}

// consistent keeps renewals well inside the time a replica trusts its duty, or the duty would lapse between renewals and pass back and forth.
func (j JobLeadershipConfig) consistent() JobLeadershipConfig {
	trustedFor := j.LeaseDuration - j.SafetyMargin
	if j.SafetyMargin <= 0 || trustedFor <= 0 {
		j.SafetyMargin = j.LeaseDuration / 6
		trustedFor = j.LeaseDuration - j.SafetyMargin
	}
	if j.RenewInterval*2 > trustedFor {
		j.RenewInterval = trustedFor / 2
	}

	return j
}
