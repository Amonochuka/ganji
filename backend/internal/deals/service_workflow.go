package deals

import (
	"context"
	"fmt"
)

func (s *Service) UpdateStatus(ctx context.Context, userID, dealID string, newStatus Status) error {
	deal, err := s.repo.GetDealByID(ctx, dealID)
	if err != nil {
		return err
	}

	if deal.FreelancerID != userID {
		return ErrForbidden
	}

	// locked, released, disputed and refunded are money moves that must be
	// driven by the backend — payment detection (webhook/poll), ApproveDeal,
	// or DisputeDeal — never by the freelancer's generic status endpoint.
	// Under the hold-invoice escrow, a freelancer self-marking a deal
	// "locked" (or worse "refunded") would be able to fake that escrow
	// funds are committed.
	switch newStatus {
	case StatusLocked, StatusReleased, StatusDisputed, StatusRefunded:
		return fmt.Errorf("%w: %s is a backend-only money transition (payment detection, approve, dispute)", ErrInvalidTransition, newStatus)
	}

	if !CanTransition(deal.Status, newStatus) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, deal.Status, newStatus)
	}
	return s.repo.UpdateStatus(ctx, dealID, newStatus)
}

// SubmitWork moves a funded/in-progress deal or milestone to work_submitted.
// Only the freelancer (the deal owner) can submit, and the target milestone
// (or deal in legacy mode) must already have at least one artifact.
func (s *Service) SubmitWork(ctx context.Context, userID, dealID string) (*Deal, error) {
	return s.SubmitMilestoneWork(ctx, userID, dealID, "")
}

// SubmitMilestoneWork submits deliverables for a specific milestone (or the
// first funded/in-progress milestone when milestoneID is empty).
func (s *Service) SubmitMilestoneWork(ctx context.Context, userID, dealID, milestoneID string) (*Deal, error) {
	if dealID == "" {
		return nil, fmt.Errorf("%w: deal id is required", ErrInvalidInput)
	}

	deal, err := s.repo.GetDealByID(ctx, dealID)
	if err != nil {
		return nil, err
	}
	if deal.FreelancerID != userID {
		return nil, ErrForbidden
	}

	ms, err := s.repo.GetMilestonesByDeal(ctx, dealID)
	if err != nil {
		return nil, err
	}
	if len(ms) > 0 {
		for i := range ms {
			if err := s.refreshMilestonePayment(ctx, &ms[i]); err != nil {
				return nil, fmt.Errorf("refreshing milestone %d payment: %w", ms[i].Order, err)
			}
		}
		ms, err = s.repo.GetMilestonesByDeal(ctx, dealID)
		if err != nil {
			return nil, fmt.Errorf("reloading milestones: %w", err)
		}
		idx := -1
		if milestoneID != "" {
			for i := range ms {
				if ms[i].ID == milestoneID {
					idx = i
					break
				}
			}
			if idx < 0 {
				return nil, ErrMilestoneNotFound
			}
			st := ms[idx].Status
			if st != MilestoneInProgress && st != MilestoneFunded && st != MilestoneWorkSubmitted {
				return nil, fmt.Errorf("%w: milestone %d is %s and cannot be submitted", ErrInvalidTransition, ms[idx].Order, st)
			}
		} else {
			for i := range ms {
				if ms[i].Status == MilestoneInProgress || ms[i].Status == MilestoneFunded {
					idx = i
					break
				}
			}
			if idx < 0 {
				for i := range ms {
					if ms[i].Status == MilestoneWorkSubmitted {
						idx = i
						break
					}
				}
			}
		}
		if idx < 0 {
			for i := range ms {
				if ms[i].Status == MilestoneAwaitingPayment || ms[i].Status == MilestonePending {
					return nil, fmt.Errorf("%w: milestone %d is awaiting payment before work can be submitted", ErrInvalidTransition, ms[i].Order)
				}
			}
			return nil, fmt.Errorf("%w: no active milestone to submit", ErrInvalidTransition)
		}
		payee := ms[idx].PayeeInvoice
		if payee == "" && ms[idx].Order <= 1 {
			payee = deal.PayeeInvoice
		}
		if payee == "" {
			return nil, fmt.Errorf("%w: set or generate a payout invoice for milestone %d before submitting work", ErrInvalidInput, ms[idx].Order)
		}
		// Milestone-mode submit requires fresh evidence for the target
		// milestone. Artifacts from earlier milestones stay on the deal for
		// the client/CV record but cannot satisfy another milestone's submit.
		artifacts, err := s.repo.ListArtifactsByDeal(ctx, dealID, &ms[idx].ID)
		if err != nil {
			return nil, fmt.Errorf("checking submitted artifacts: %w", err)
		}
		if len(artifacts) == 0 {
			return nil, fmt.Errorf("%w: submit requires at least one artifact", ErrInvalidInput)
		}
		if ms[idx].Status != MilestoneWorkSubmitted && ms[idx].Status != MilestoneReleased && ms[idx].Status != MilestoneCompleted {
			if err := s.repo.UpdateMilestoneStatus(ctx, ms[idx].ID, MilestoneWorkSubmitted, nil); err != nil {
				return nil, fmt.Errorf("update milestone status: %w", err)
			}
			ms[idx].Status = MilestoneWorkSubmitted
		}
		if nextStatus, err := s.repo.UpdateDealStatusFromMilestones(ctx, dealID); err == nil {
			deal.Status = nextStatus
		} else {
			deal.Status = StatusWorkSubmitted
		}
		return deal, nil
	}

	artifacts, err := s.repo.ListArtifactsByDeal(ctx, dealID, nil)
	if err != nil {
		return nil, fmt.Errorf("checking submitted artifacts: %w", err)
	}
	if len(artifacts) == 0 {
		return nil, fmt.Errorf("%w: submit requires at least one artifact", ErrInvalidInput)
	}
	if !CanTransition(deal.Status, StatusWorkSubmitted) {
		return nil, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, deal.Status, StatusWorkSubmitted)
	}
	if err := s.repo.UpdateStatus(ctx, dealID, StatusWorkSubmitted); err != nil {
		return nil, fmt.Errorf("submitting work for deal %s: %w", dealID, err)
	}
	deal.Status = StatusWorkSubmitted
	return deal, nil
}
