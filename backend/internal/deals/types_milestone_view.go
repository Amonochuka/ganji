package deals

import "time"

type MilestoneView struct {
	ID                   string    `json:"id"`
	Title                string    `json:"title"`
	AmountSats           int64     `json:"amount_sats"`
	Order                int       `json:"order"`
	Status               string    `json:"status"`
	Invoice              string    `json:"invoice,omitempty"`
	CompletedAt          *string   `json:"completed_at,omitempty"`
	DeliveryDays         int       `json:"delivery_days"`
	ReviewDays           int       `json:"review_days"`
	WorkStartAt          *string   `json:"work_start_at,omitempty"`
	WorkDueAt            *string   `json:"work_due_at,omitempty"`
	DueAt                *string   `json:"due_at,omitempty"`
	ReviewDueAt          *string   `json:"review_due_at,omitempty"`
	InvoiceExpiresAt     *string   `json:"invoice_expires_at,omitempty"`
	CreatedAt            time.Time `json:"created_at"`
	PayoutInvoiceSet     bool      `json:"payout_invoice_set,omitempty"`
	PayoutResetAvailable bool      `json:"payout_reset_available,omitempty"`
}

func milestoneViewFrom(m Milestone) MilestoneView {
	var completed *string
	if m.CompletedAt.Valid {
		s := m.CompletedAt.Time.UTC().Format(time.RFC3339)
		completed = &s
	}
	var workStartAt *string
	if m.WorkStartAt.Valid {
		s := m.WorkStartAt.Time.UTC().Format(time.RFC3339)
		workStartAt = &s
	}
	var workDueAt *string
	if m.WorkDueAt.Valid {
		s := m.WorkDueAt.Time.UTC().Format(time.RFC3339)
		workDueAt = &s
	}
	var dueAt *string
	if m.WorkDueAt.Valid {
		dueAt = workDueAt
	} else if m.FundedAt.Valid && m.DeliveryDays > 0 {
		s := m.FundedAt.Time.AddDate(0, 0, m.DeliveryDays).UTC().Format(time.RFC3339)
		dueAt = &s
	}
	var reviewDueAt *string
	if deadline, ok := milestoneReviewDeadline(&m); ok {
		s := deadline.Format(time.RFC3339)
		reviewDueAt = &s
	}
	var invoiceExpiresAt *string
	if expiry, ok := milestoneInvoiceExpiry(&m); ok {
		s := expiry.Format(time.RFC3339)
		invoiceExpiresAt = &s
	}
	return MilestoneView{ID: m.ID, Title: m.Title, AmountSats: m.AmountSats, Order: m.Order, Status: string(m.Status), Invoice: m.Invoice, CompletedAt: completed, DeliveryDays: m.DeliveryDays, ReviewDays: effectiveReviewDays(&m), WorkStartAt: workStartAt, WorkDueAt: workDueAt, DueAt: dueAt, ReviewDueAt: reviewDueAt, InvoiceExpiresAt: invoiceExpiresAt, CreatedAt: m.CreatedAt, PayoutInvoiceSet: m.PayeeInvoice != "", PayoutResetAvailable: canResetMilestonePayoutAttempt(&m)}
}
