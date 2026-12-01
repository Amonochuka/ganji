package deals

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
)

const (
	maxAssistReasonChars = 2000
)

// RequestAssist submits a assistance request from a freelancer for a deal.
// The deal must be in a state where the freelancer can request operator help.
// This is independent of the client exit flow.
func (s *Service) RequestAssist(ctx context.Context, dealID, freelancerID, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: reason is required", ErrInvalidInput)
	}
	if len(reason) > maxAssistReasonChars {
		return fmt.Errorf("%w: reason must be at most %d characters", ErrInvalidInput, maxAssistReasonChars)
	}

	// Verify the freelancer is associated with this deal
	deal, err := s.repo.GetDealByID(ctx, dealID)
	if err != nil {
		return fmt.Errorf("getting deal: %w", err)
	}
	if deal.FreelancerID != freelancerID {
		return fmt.Errorf("%w: freelancer is not associated with this deal", ErrForbidden)
	}

	// Verify the deal is in a state where assistance can be requested
	// Allowed deal statuses: awaiting_payment, work_submitted, reviewing, disputed
	allowedDealStatuses := map[Status]bool{
		StatusAwaitingPayment:   true,
		StatusWorkSubmitted:     true,
		StatusReviewing:         true,
		StatusDisputed:          true,
	}
	if !allowedDealStatuses[deal.Status] {
		return fmt.Errorf("%w: assistance cannot be requested for deal in %s status", ErrInvalidInput, string(deal.Status))
	}

	now := time.Now()
	assist := &OperatorAssist{
		DealID:     dealID,
		FreelancerID: freelancerID,
		Reason:     strings.TrimSpace(reason),
		Status:     AssistStatusPending,
		CreatedAt:  GGTime(now),
	}

	if err := s.repo.CreateOperatorAssist(ctx, assist); err != nil {
		return fmt.Errorf("creating operator assist: %w", err)
	}

	log.Printf("Operator assist requested by freelancer %s for deal %s: %s", freelancerID, dealID, reason)
	return nil
}

// ResolveAssist resolves an operator assistance request.
// resolution: "release" → releases the milestone hold and pays freelancer
//             "refund" → cancels the hold and refunds client
func (s *Service) ResolveAssist(ctx context.Context, assistID, resolution, resolvedBy string) error {
	if resolution != "release" && resolution != "refund" {
		return fmt.Errorf("%w: invalid resolution type, must be 'release' or 'refund'", ErrInvalidInput)
	}

	assist, err := s.repo.GetOperatorAssist(ctx, assistID)
	if err != nil {
		return fmt.Errorf("getting operator assist: %w", err)
	}

	if assist.Status != AssistStatusPending {
		return fmt.Errorf("%w: assist is already resolved", ErrInvalidInput)
	}

	// Find the deal
	deal, err := s.repo.GetDealByID(ctx, assist.DealID)
	if err != nil {
		return fmt.Errorf("getting deal: %w", err)
	}

	switch resolution {
	case "release":
		// Release the milestone and pay the freelancer
		// Find the active milestone (not released/refunded/exited)
		milestones, err := s.repo.GetMilestonesByDeal(ctx, assist.DealID)
		if err != nil {
			return fmt.Errorf("listing milestones: %w", err)
		}

		var activeMilestone *Milestone
		for _, m := range milestones {
			if m.Status != MilestoneReleased && m.Status != MilestoneRefunded && m.Status != MilestoneExited {
				activeMilestone = &m
				break
			}
		}

		if activeMilestone == nil {
			return fmt.Errorf("%w: no active milestone to release", ErrInvalidInput)
		}

		// Use the canonical release path - returns (*Milestone, error)
		_, err = s.releaseMilestoneViaCanonicalPath(ctx, deal, activeMilestone)
		if err != nil {
			return fmt.Errorf("releasing milestone: %w", err)
		}

	case "refund":
		// Cancel the hold and refund the client
		// Find the active milestone's hold (has CheckingID and not terminal status)
		milestones, err := s.repo.GetMilestonesByDeal(ctx, assist.DealID)
		if err != nil {
			return fmt.Errorf("listing milestones: %w", err)
		}

		var activeMilestone *Milestone
		for _, m := range milestones {
			if m.Status != MilestoneReleased && m.Status != MilestoneRefunded && m.Status != MilestoneExited && m.CheckingID != "" {
				activeMilestone = &m
				break
			}
		}

		if activeMilestone == nil {
			return fmt.Errorf("%w: no active hold to refund", ErrInvalidInput)
		}

		// Cancel the hold (void function, no return value)
		s.cancelOrphanHold(ctx, activeMilestone.CheckingID)
	}

	// Mark assist as resolved
	assist.Status = AssistStatusResolved
	now := time.Now()
	assist.ResolvedAt = &GGTime(now)
	assist.ResolvedBy = resolvedBy

	if err := s.repo.UpdateOperatorAssist(ctx, assist); err != nil {
		return fmt.Errorf("updating operator assist: %w", err)
	}

	log.Printf("Operator assist resolved for assist %s: %s", assistID, resolution)
	return nil
}

// GetOperatorAssist retrieves an operator assist by ID
func (s *Service) GetOperatorAssist(ctx context.Context, assistID string) (*OperatorAssist, error) {
	return s.repo.GetOperatorAssist(ctx, assistID)
}

// ListOperatorAssists lists operator assists for a deal or freelancer
func (s *Service) ListOperatorAssists(ctx context.Context, dealID, freelancerID string) ([]OperatorAssist, error) {
	return s.repo.ListOperatorAssists(ctx, dealID, freelancerID)
}
