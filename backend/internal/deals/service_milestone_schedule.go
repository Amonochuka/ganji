package deals

import (
	"database/sql"
	"fmt"
	"time"
)

const (
	maxMilestoneScheduleDays   = 3650
	defaultMilestoneReviewDays = 7
	maxMilestoneReviewDays     = 365
	// milestoneReviewAllowance is a one-day cushion added after the review
	// window before an invoice is allowed to expire. It covers the last review
	// day itself plus settlement latency, so a client approving on the final
	// day can still have the payout invoice paid.
	milestoneReviewAllowance = 24 * time.Hour
)

func normalizeMilestoneSchedule(in *MilestoneInput) error {
	if in.WorkStartAt == nil && in.WorkDueAt == nil {
		return nil
	}
	if in.WorkStartAt == nil || in.WorkDueAt == nil {
		return fmt.Errorf("%w: milestone work_start_at and work_due_at must be provided together", ErrInvalidInput)
	}
	start := in.WorkStartAt.UTC()
	due := in.WorkDueAt.UTC()
	if !due.After(start) {
		return fmt.Errorf("%w: milestone work_due_at must be after work_start_at", ErrInvalidInput)
	}
	if !due.After(time.Now().UTC()) {
		return fmt.Errorf("%w: milestone work_due_at must be in the future", ErrInvalidInput)
	}
	days := int(due.Sub(start).Hours()/24) + 1
	if days < 1 || days > maxMilestoneScheduleDays {
		return fmt.Errorf("%w: milestone work dates must be within %d days", ErrInvalidInput, maxMilestoneScheduleDays)
	}
	in.DeliveryDays = days
	return nil
}

// normalizeMilestoneReview defaults and validates the per-milestone client
// review window. It is independent of the work dates: the review window starts
// after the submission deadline.
func normalizeMilestoneReview(in *MilestoneInput) error {
	if in.ReviewDays == 0 {
		in.ReviewDays = defaultMilestoneReviewDays
	}
	if in.ReviewDays < 1 || in.ReviewDays > maxMilestoneReviewDays {
		return fmt.Errorf("%w: milestone review_days must be between 1 and %d", ErrInvalidInput, maxMilestoneReviewDays)
	}
	return nil
}

func effectiveReviewDays(m *Milestone) int {
	if m.ReviewDays > 0 {
		return m.ReviewDays
	}
	return defaultMilestoneReviewDays
}

// milestoneReviewDeadline is the last instant the client may review/approve:
// work_due_at + review_days. Returns false when the milestone has no explicit
// submission deadline.
func milestoneReviewDeadline(m *Milestone) (time.Time, bool) {
	if m == nil || !m.WorkDueAt.Valid {
		return time.Time{}, false
	}
	return m.WorkDueAt.Time.UTC().AddDate(0, 0, effectiveReviewDays(m)), true
}

// milestoneInvoiceExpiry is when the escrow hold and payout invoices should
// expire: work_due_at + review_days + one-day allowance. Invoices must outlive
// the review window so a client approving on the final day can still be paid.
func milestoneInvoiceExpiry(m *Milestone) (time.Time, bool) {
	deadline, ok := milestoneReviewDeadline(m)
	if !ok {
		return time.Time{}, false
	}
	return deadline.Add(milestoneReviewAllowance), true
}

func milestoneHoldExpirySeconds(m *Milestone, now time.Time) (int64, error) {
	if expiry, ok := milestoneInvoiceExpiry(m); ok {
		seconds := int64(expiry.Sub(now.UTC()).Seconds())
		if seconds <= 0 {
			return 0, fmt.Errorf("%w: milestone work due date plus review window must be in the future", ErrInvalidInput)
		}
		return seconds, nil
	}
	days := m.DeliveryDays
	if days <= 0 {
		days = 7
	}
	return int64(days)*86400 + int64(effectiveReviewDays(m))*86400 + int64(milestoneReviewAllowance.Seconds()), nil
}

func nullTimeFromPtr(t *time.Time) sql.NullTime {
	if t == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: t.UTC(), Valid: true}
}
