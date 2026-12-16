package main

import "time"

const (
	// A send call this late waited for an instance slot: readers hold them.
	busyLate   = time.Second
	skipLate   = 3 * time.Second
	busyBudget = minCall + time.Second
)

// paceFor returns the tick's budget for a call that started late after its
// scheduled time; 0 means skip the tick. Reads always win: the host gives a
// cron no signal for free slots, so lateness is the signal.
func paceFor(late time.Duration) time.Duration {
	switch {
	case late >= skipLate:
		return 0
	case late >= busyLate:
		return busyBudget
	}
	return cronBudget
}

// truncation is what core's whole-second scheduled_at can lag the real fire
// time by; it is not lateness.
const truncation = time.Second

// lateness is how long after scheduled_at (RFC 3339) the call started, less the
// second core's timestamp drops; an empty or unreadable time counts as on time.
func lateness(scheduledAt string) time.Duration {
	t, err := time.Parse(time.RFC3339, scheduledAt)
	if err != nil {
		return 0
	}
	return max(0, now().Sub(t)-truncation)
}
