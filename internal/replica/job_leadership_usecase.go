package replica

import (
	"context"
	"sync"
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

	mutex     sync.Mutex
	held      bool
	heldUntil time.Time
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

	jobLeadershipService.mutex.Lock()
	defer jobLeadershipService.mutex.Unlock()

	if acquireError != nil {
		// Reported as lost only once the last successful renewal has run out.
		ranOut := jobLeadershipService.held && !acquiredAt.Before(jobLeadershipService.heldUntil)
		if ranOut {
			jobLeadershipService.held = false
		}

		return JobLeadershipChangeDto{Lost: ranOut}, acquireError
	}

	wasHeld := jobLeadershipService.held
	jobLeadershipService.held = acquired
	jobLeadershipService.heldUntil = jobLeadershipService.term.HeldUntil(acquiredAt)

	change := JobLeadershipChangeDto{
		Gained: !wasHeld && jobLeadershipService.held,
		Lost:   wasHeld && !jobLeadershipService.held,
	}

	return change, nil
}

// IsLeader reads the clock on every question, held or not, so each question is a moment the answer can be checked against.
func (jobLeadershipService *JobLeadershipService) IsLeader() bool {
	now := jobLeadershipService.now()

	jobLeadershipService.mutex.Lock()
	defer jobLeadershipService.mutex.Unlock()

	return jobLeadershipService.held && now.Before(jobLeadershipService.heldUntil)
}

// Release gives the duty back so the next replica need not wait out the lease, and reports whether there was one to give.
func (jobLeadershipService *JobLeadershipService) Release(executionContext context.Context) (bool, error) {
	if !jobLeadershipService.forgetDuty() {
		return false, nil
	}

	return true, jobLeadershipService.jobLeadershipLeaseRepository.Release(
		executionContext, jobLeadershipLeaseName, jobLeadershipService.replicaName)
}

// forgetDuty exists to scope the lock with defer, so the storage write in Release happens after the lock is let go.
func (jobLeadershipService *JobLeadershipService) forgetDuty() bool {
	jobLeadershipService.mutex.Lock()
	defer jobLeadershipService.mutex.Unlock()

	wasHeld := jobLeadershipService.held
	jobLeadershipService.held = false

	return wasHeld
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
