package deals

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// MilestoneService provides milestone-related operations for a deal.
func (s *Service) CreateMilestone(ctx context.Context, dealID, title string, amountSats int64, order int, deliveryDays ...int) (*Milestone, error) {
	title = strings.TrimSpace(title)
	if dealID == "" {
		return nil, fmt.Errorf("%w: deal id is required", ErrInvalidInput)
	}
	if title == "" {
		return nil, fmt.Errorf("%w: milestone title is required", ErrInvalidInput)
	}
	if len(title) > maxMilestoneTitleChars {
		return nil, fmt.Errorf("%w: milestone title is too long", ErrInvalidInput)
	}
	if amountSats <= 0 {
		return nil, fmt.Errorf("%w: milestone amount must be greater than zero", ErrInvalidInput)
	}
	if order < 1 {
		return nil, fmt.Errorf("%w: milestone order must be at least 1", ErrInvalidInput)
	}
	days := 7
	if len(deliveryDays) > 0 && deliveryDays[0] != 0 {
		days = deliveryDays[0]
	}
	if days < 1 || days > 3650 {
		return nil, fmt.Errorf("%w: milestone delivery days must be between 1 and 3650", ErrInvalidInput)
	}
	deal, err := s.repo.GetDealByID(ctx, dealID)
	if err != nil {
		return nil, err
	}
	if deal.Status == StatusReleased || deal.Status == StatusRefunded {
		return nil, fmt.Errorf("%w: cannot add milestones to a %s deal", ErrInvalidTransition, deal.Status)
	}
	existing, err := s.repo.GetMilestonesByDeal(ctx, dealID)
	if err != nil {
		return nil, err
	}
	if len(existing) >= maxMilestonesPerDeal {
		return nil, fmt.Errorf("%w: too many milestones", ErrInvalidInput)
	}
	milestone := &Milestone{
		DealID:       dealID,
		Title:        title,
		AmountSats:   amountSats,
		Order:        order,
		DeliveryDays: days,
		ReviewDays:   defaultMilestoneReviewDays,
		Status:       MilestonePending,
		CompletedAt:  sql.NullTime{},
	}
	if err := s.repo.CreateMilestone(ctx, milestone); err != nil {
		return nil, err
	}
	if err := s.repo.SyncDealAmountFromMilestones(ctx, dealID); err != nil {
		return nil, err
	}
	return milestone, nil
}

func (s *Service) GetMilestonesByDeal(ctx context.Context, dealID string) ([]Milestone, error) {
	milestones, err := s.repo.GetMilestonesByDeal(ctx, dealID)
	if err != nil {
		return nil, err
	}
	return milestones, nil
}

func (s *Service) GetMilestoneByID(ctx context.Context, milestoneID string) (*Milestone, error) {
	milestone, err := s.repo.GetMilestoneByID(ctx, milestoneID)
	if err != nil {
		return nil, err
	}
	return milestone, nil
}

func (s *Service) UpdateMilestoneStatus(ctx context.Context, dealID, milestoneID string, status MilestoneStatus, completedAt *time.Time) error {
	// Only non-escrow post-submission completion may be updated here.
	// Funding, submission, dispute, exit, release, and refund must all go
	// through their canonical service paths so hold verification, deliverable
	// checks, and payouts cannot be bypassed.
	switch status {
	case MilestoneReleased, MilestoneRefunded,
		MilestoneAwaitingPayment, MilestoneFunded, MilestoneInProgress,
		MilestoneWorkSubmitted, MilestoneDisputed, MilestoneRejected, MilestoneExited:
		return fmt.Errorf("%w: %s is a canonical transition (must use the dedicated workflow endpoint)", ErrInvalidTransition, status)
	}
	current, err := s.repo.GetMilestoneByID(ctx, milestoneID)
	if err != nil {
		return err
	}
	if current.DealID != dealID {
		return ErrMilestoneNotFound
	}
	if !CanMilestoneTransition(current.Status, status) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, current.Status, status)
	}
	if err := s.repo.UpdateMilestoneStatus(ctx, milestoneID, status, completedAt); err != nil {
		return err
	}
	_, _ = s.repo.UpdateDealStatusFromMilestones(ctx, dealID)
	return nil
}
