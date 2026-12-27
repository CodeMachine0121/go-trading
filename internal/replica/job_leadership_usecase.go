package replica

import (
	"context"
	"time"
)

// jobLeadershipLeaseName names the single duty every replica competes for.
const jobLeadershipLeaseName = "background-jobs"

// JobLeadershipService remembers whether this replica is on duty, so asking costs no storage read.
type JobLeadershipService struct {
	jobLeadershipLeaseRepository IJobLeadershipLeaseRepository
	now                          func() time.Time
	term                         JobLeadershipTermDomain
	replicaName                  string
	duty                         heldDuty
}

func NewJobLeadershipService(
	jobLeadershipLeaseRepository IJobLeadershipLeaseRepository,
	now func() time.Time,
	term JobLeadershipTermDomain,
	replicaName string,
) *JobLeadershipService {
	return &JobLeadershipService{
		jobLeadershipLeaseRepository: jobLeadershipLeaseRepository,
		now:                          now,
		term:                         term,
		replicaName:                  replicaName,
	}
}

// Renew takes or extends the duty; the time is read before the write so a slow write only shortens how long this replica trusts it.
// A failed write counts as not renewed: the duty is kept only until the last successful renewal runs out, never extended.
func (jobLeadershipService *JobLeadershipService) Renew(
	executionContext context.Context,
) (JobLeadershipChangeDto, error) {
	acquiredAt := jobLeadershipService.now()

	acquired, acquireError := jobLeadershipService.jobLeadershipLeaseRepository.Acquire(
		executionContext, jobLeadershipLeaseName, jobLeadershipService.replicaName,
		acquiredAt, jobLeadershipService.term.ExpiresAt(acquiredAt))

	if acquireError != nil {
		return jobLeadershipService.duty.EndIfRunOut(acquiredAt), acquireError
	}

	return jobLeadershipService.duty.Renew(acquired, jobLeadershipService.term.HeldUntil(acquiredAt)), nil
}

// IsLeader reads the clock on every question, held or not, so each question is a moment the answer can be checked against.
func (jobLeadershipService *JobLeadershipService) IsLeader() bool {
	return jobLeadershipService.duty.IsHeldAt(jobLeadershipService.now())
}

// Release gives the duty back so the next replica need not wait out the lease, and reports whether there was one to give.
func (jobLeadershipService *JobLeadershipService) Release(executionContext context.Context) (bool, error) {
	if !jobLeadershipService.duty.End() {
		return false, nil
	}

	return true, jobLeadershipService.jobLeadershipLeaseRepository.Release(
		executionContext, jobLeadershipLeaseName, jobLeadershipService.replicaName)
}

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
