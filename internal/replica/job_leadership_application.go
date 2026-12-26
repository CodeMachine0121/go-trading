package replica

import (
	"context"
)

// JobLeadershipApplication is all a background job needs to know about replicas: whether this one is on duty.
type JobLeadershipApplication struct {
	jobLeadershipService *JobLeadershipService
}

func NewJobLeadershipApplication(jobLeadershipService *JobLeadershipService) *JobLeadershipApplication {
	return &JobLeadershipApplication{jobLeadershipService: jobLeadershipService}
}

func (jobLeadershipApplication *JobLeadershipApplication) RenewLeadership(
	executionContext context.Context,
) (JobLeadershipChangeDto, error) {
	return jobLeadershipApplication.jobLeadershipService.Renew(executionContext)
}

// IsLeader reads memory only, so a job can ask at the top of every round.
func (jobLeadershipApplication *JobLeadershipApplication) IsLeader() bool {
	return jobLeadershipApplication.jobLeadershipService.IsLeader()
}

// ReleaseLeadership reports whether this replica had the duty to give back.
func (jobLeadershipApplication *JobLeadershipApplication) ReleaseLeadership(executionContext context.Context) (bool, error) {
	return jobLeadershipApplication.jobLeadershipService.Release(executionContext)
}
