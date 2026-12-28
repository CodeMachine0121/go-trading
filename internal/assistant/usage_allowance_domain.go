package assistant

import "time"

// DailyUsageAllowanceDomain is the assistant's per-UTC-day usage ceiling; usage is passed in because the day it is
// summed over is named here.
type DailyUsageAllowanceDomain struct {
	allowance int
	now       time.Time
}

func NewDailyUsageAllowanceDomain(allowance int, now time.Time) DailyUsageAllowanceDomain {
	return DailyUsageAllowanceDomain{allowance: allowance, now: now.UTC()}
}

// StartOfDay is the UTC midnight usage is summed from.
func (d DailyUsageAllowanceDomain) StartOfDay() time.Time {
	universalNow := d.now

	return time.Date(
		universalNow.Year(), universalNow.Month(), universalNow.Day(),
		0, 0, 0, 0, time.UTC)
}

// ResetsAt is when the allowance comes back.
func (d DailyUsageAllowanceDomain) ResetsAt() time.Time {
	return d.StartOfDay().AddDate(0, 0, 1)
}

// IsExhaustedBy treats reaching the allowance exactly as spent.
func (d DailyUsageAllowanceDomain) IsExhaustedBy(usageToday int) bool {
	return usageToday >= d.allowance
}

func (d DailyUsageAllowanceDomain) Allowance() int {
	return d.allowance
}

// CheckRemaining refuses a question once the day's allowance is spent, naming when it comes back.
func (d DailyUsageAllowanceDomain) CheckRemaining(usageToday int) error {
	if d.IsExhaustedBy(usageToday) {
		return DailyUsageAllowanceExhausted(d.Allowance(), d.ResetsAt())
	}

	return nil
}
