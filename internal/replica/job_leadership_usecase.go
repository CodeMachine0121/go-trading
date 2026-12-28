package replica

import (
	"context"
	"time"
)

// jobLeadershipLeaseName names the single duty every replica competes for.
const jobLeadershipLeaseName = "background-jobs"

// JobLeadershipUseCase is all a background job needs to know about replicas: whether this one is on duty, remembered so asking costs no storage read.
type JobLeadershipUseCase struct {
	jobLeadershipLeaseRepository IJobLeadershipLeaseRepository
	now                          func() time.Time
	term                         JobLeadershipTermDomain
	replicaName                  string
	duty                         heldDuty
}

func NewJobLeadershipUseCase(
	jobLeadershipLeaseRepository IJobLeadershipLeaseRepository,
	now func() time.Time,
	term JobLeadershipTermDomain,
	replicaName string,
) *JobLeadershipUseCase {
	return &JobLeadershipUseCase{
		jobLeadershipLeaseRepository: jobLeadershipLeaseRepository,
		now:                          now,
		term:                         term,
		replicaName:                  replicaName,
	}
}

// Renew takes or extends the duty; the time is read before the write so a slow write only shortens how long this replica trusts it.
// A failed write counts as not renewed: the duty is kept only until the last successful renewal runs out, never extended.
func (u *JobLeadershipUseCase) Renew(
	executionContext context.Context,
) (JobLeadershipChangeDto, error) {
	acquiredAt := u.now()

	acquired, acquireError := u.jobLeadershipLeaseRepository.Acquire(
		executionContext, jobLeadershipLeaseName, u.replicaName,
		acquiredAt, u.term.ExpiresAt(acquiredAt))

	if acquireError != nil {
		return u.duty.EndIfRunOut(acquiredAt), acquireError
	}

	return u.duty.Renew(acquired, u.term.HeldUntil(acquiredAt)), nil
}

// IsLeader reads the clock on every question, held or not, so each question is a moment the answer can be checked against.
func (u *JobLeadershipUseCase) IsLeader() bool {
	return u.duty.IsHeldAt(u.now())
}

// Release gives the duty back so the next replica need not wait out the lease, and reports whether there was one to give.
func (u *JobLeadershipUseCase) Release(executionContext context.Context) (bool, error) {
	if !u.duty.End() {
		return false, nil
	}

	return true, u.jobLeadershipLeaseRepository.Release(
		executionContext, jobLeadershipLeaseName, u.replicaName)
}
