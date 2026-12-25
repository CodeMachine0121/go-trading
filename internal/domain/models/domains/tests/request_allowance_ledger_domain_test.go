package domains_test

import (
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

var (
	generalBudget    = vo.RequestBudgetVo{RequestsPerMinute: 600, Burst: 120}
	credentialBudget = vo.RequestBudgetVo{RequestsPerMinute: 10, Burst: 10}
	firstRequestAt   = time.Date(2026, 9, 25, 8, 0, 0, 0, time.UTC)
)

type admission struct {
	requesterKey string
	after        time.Duration
}

func TestRequestAllowanceLedgerAdmitsUntilTheAllowanceIsSpent(t *testing.T) {
	testCases := []struct {
		name               string
		budget             vo.RequestBudgetVo
		earlier            []admission
		then               admission
		expectedRetryAfter time.Duration
		expectedMessage    string
	}{
		{
			name:    "the saved-up allowance covers a burst",
			budget:  generalBudget,
			earlier: repeated("address:A", 0, 119),
			then:    admission{requesterKey: "address:A"},
		},
		{
			name:               "the request past the burst waits a tenth of a second",
			budget:             generalBudget,
			earlier:            repeated("address:A", 0, 120),
			then:               admission{requesterKey: "address:A"},
			expectedRetryAfter: 100 * time.Millisecond,
			expectedMessage:    "請求太頻繁，請 1 秒後再試",
		},
		{
			name:    "a refused request spends nothing, so the next share arrives on time",
			budget:  generalBudget,
			earlier: repeated("address:A", 0, 121),
			then:    admission{requesterKey: "address:A", after: 100 * time.Millisecond},
		},
		{
			name:    "one requester running out does not touch another",
			budget:  generalBudget,
			earlier: repeated("address:A", 0, 121),
			then:    admission{requesterKey: "address:D"},
		},
		{
			name:               "the credential budget waits six seconds past its ten",
			budget:             credentialBudget,
			earlier:            repeated("address:A", 0, 10),
			then:               admission{requesterKey: "address:A"},
			expectedRetryAfter: 6 * time.Second,
			expectedMessage:    "請求太頻繁，請 6 秒後再試",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ledger := domains.NewRequestAllowanceLedgerDomain(testCase.budget)
			for _, earlier := range testCase.earlier {
				_ = ledger.Admit(earlier.requesterKey, firstRequestAt.Add(earlier.after))
			}

			admitError := ledger.Admit(testCase.then.requesterKey, firstRequestAt.Add(testCase.then.after))

			if testCase.expectedRetryAfter == 0 {
				assert.NoError(t, admitError)
				return
			}
			var rateExceeded domains.RequestRateExceededError
			require.True(t, errors.As(admitError, &rateExceeded))
			assert.ErrorIs(t, admitError, domains.ErrRequestRateExceeded)
			assert.Equal(t, testCase.expectedRetryAfter, rateExceeded.RetryAfter)
			assert.Equal(t, testCase.expectedMessage, admitError.Error())
		})
	}
}

func TestRequestAllowanceLedgerForgetsOnlyRequestersWhoseAllowanceHasRefilled(t *testing.T) {
	t.Run("ten thousand refilled sources are evicted progressively with bounded per-request work", func(t *testing.T) {
		ledger := domains.NewRequestAllowanceLedgerDomain(generalBudget)
		for _, earlier := range distinct(10000, 0) {
			require.NoError(t, ledger.Admit(earlier.requesterKey, firstRequestAt.Add(earlier.after)))
		}
		assert.Equal(t, 10000, ledger.TrackedRequesterCount())

		// A single request after refill performs bounded cleanup (at most 64 in target shard + 64 in one peer shard), never an O(N) full scan.
		require.NoError(t, ledger.Admit("address:Z", firstRequestAt.Add(time.Minute)))
		afterOneSweep := ledger.TrackedRequesterCount()
		assert.Less(t, afterOneSweep, 10000)
		assert.Greater(t, afterOneSweep, 9800)

		// Over subsequent requests, peer-shard round-robin sweeps progressively evict every refilled source.
		for index := range 320 {
			_ = ledger.Admit("address:Z", firstRequestAt.Add(time.Minute+time.Duration(index)*time.Millisecond))
		}
		assert.Equal(t, 1, ledger.TrackedRequesterCount())
	})

	t.Run("a source still refilling is remembered and keeps what it spent across sweeps", func(t *testing.T) {
		ledger := domains.NewRequestAllowanceLedgerDomain(credentialBudget)
		require.NoError(t, ledger.Admit("address:X", firstRequestAt))
		for range 10 {
			require.NoError(t, ledger.Admit("address:A", firstRequestAt.Add(30*time.Second)))
		}

		// Drive enough requests at +1m so every shard is swept at least once.
		for range 128 {
			_ = ledger.Admit("address:Y", firstRequestAt.Add(time.Minute))
		}
		assert.Equal(t, 2, ledger.TrackedRequesterCount())

		admittedFromA := 0
		for range 6 {
			if ledger.Admit("address:A", firstRequestAt.Add(time.Minute)) == nil {
				admittedFromA++
			}
		}
		assert.Equal(t, 5, admittedFromA)
	})
}

func TestRequestAllowanceLedgerIsSafeUnderConcurrentLoad(t *testing.T) {
	ledger := domains.NewRequestAllowanceLedgerDomain(generalBudget)
	var waitGroup sync.WaitGroup

	for worker := range 32 {
		waitGroup.Add(1)
		go func(workerID int) {
			defer waitGroup.Done()
			for step := range 200 {
				key := "address:" + strconv.Itoa((workerID*17+step)%256)
				timestamp := firstRequestAt.Add(time.Duration(step) * time.Second)
				_ = ledger.Admit(key, timestamp)
				if step%25 == 0 {
					_ = ledger.TrackedRequesterCount()
				}
			}
		}(worker)
	}

	waitGroup.Wait()
	assert.GreaterOrEqual(t, ledger.TrackedRequesterCount(), 0)
}

func repeated(requesterKey string, after time.Duration, count int) []admission {
	admissions := make([]admission, 0, count)
	for range count {
		admissions = append(admissions, admission{requesterKey: requesterKey, after: after})
	}

	return admissions
}

func distinct(count int, after time.Duration) []admission {
	admissions := make([]admission, 0, count)
	for index := range count {
		admissions = append(admissions, admission{requesterKey: "address:" + strconv.Itoa(index), after: after})
	}

	return admissions
}
