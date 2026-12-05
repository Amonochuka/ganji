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

// RequestAssist submits an assistance request from a freelancer for a deal.
// The deal must be non-terminal and have no pending assistance request.
// Notifies deal participants so the client is aware before operator review.
func (s *Service) RequestAssist(ctx context.Context, dealID, freelancerID, reason string) (*OperatorAssist, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, fmt.Errorf("%w: reason is required", ErrInvalidInput)
	}
	if len(reason) > maxAssistReasonChars {
		return nil, fmt.Errorf("%w: reason must be at most %d characters", ErrInvalidInput, maxAssistReasonChars)
	}

	deal, err := s.repo.GetDealByID(ctx, dealID)
	if err != nil {
		return nil, fmt.Errorf("getting deal: %w", err)
	}
	if deal.FreelancerID != freelancerID {
		return nil, fmt.Errorf("%w: freelancer is not associated with this deal", ErrForbidden)
	}

	// Allow all open deal statuses (including locked, where refund/exit help may be needed).
	switch deal.Status {
	case StatusReleased, StatusRefunded:
		return nil, fmt.Errorf("%w: assistance cannot be requested for deal in %s status", ErrInvalidInput, string(deal.Status))
	}

	existing, err := s.repo.ListOperatorAssists(ctx, dealID, freelancerID)
	if err != nil {
		return nil, fmt.Errorf("checking existing operator assists: %w", err)
	}
	for i := range existing {
		if existing[i].Status == AssistStatusPending {
			return nil, fmt.Errorf("%w: an assistance request is already pending for this deal", ErrInvalidInput)
		}
	}

	now := time.Now().UTC()
	assist := &OperatorAssist{
		DealID:       dealID,
		FreelancerID: freelancerID,
		Reason:       strings.TrimSpace(reason),
		Status:       AssistStatusPending,
		CreatedAt:    now,
	}

	if err := s.repo.CreateOperatorAssist(ctx, assist); err != nil {
		return nil, fmt.Errorf("creating operator assist: %w", err)
	}

	s.notifyAssistRequested(deal, assist.Reason)
	log.Printf("Operator assist requested by freelancer %s for deal %s: %s", freelancerID, dealID, assist.Reason)
	return assist, nil
}

func selectAssistMilestone(milestones []Milestone, includeAwaiting bool) *Milestone {
	var selected *Milestone
	for i := range milestones {
		m := &milestones[i]
		if m.PreimageHash == "" && m.CheckingID == "" {
			continue
		}
		eligible := false
		switch m.Status {
		case MilestoneFunded, MilestoneInProgress, MilestoneWorkSubmitted, MilestoneCompleted, MilestoneDisputed, MilestoneRejected:
			eligible = true
		case MilestoneAwaitingPayment:
			eligible = includeAwaiting
		}
		if eligible && (selected == nil || m.Order > selected.Order) {
			selected = m
		}
	}
	return selected
}

// ResolveAssist resolves an operator assistance request.
// resolution: "release" → releases the milestone hold and pays freelancer
//
//	"refund" → cancels the hold and refunds client
func (s *Service) ResolveAssist(ctx context.Context, assistID, resolution, resolvedBy string) error {
	if resolution != "release" && resolution != "refund" {
		return fmt.Errorf("%w: invalid resolution type, must be 'release' or 'refund'", ErrInvalidInput)
	}
	resolvedBy = strings.TrimSpace(resolvedBy)
	if resolvedBy == "" {
		return fmt.Errorf("%w: resolvedBy is required", ErrInvalidInput)
	}

	assist, err := s.repo.GetOperatorAssist(ctx, assistID)
	if err != nil {
		return fmt.Errorf("getting operator assist: %w", err)
	}

	if assist.Status != AssistStatusPending {
		return fmt.Errorf("%w: assist is already resolved", ErrInvalidInput)
	}

	deal, err := s.repo.GetDealByID(ctx, assist.DealID)
	if err != nil {
		return fmt.Errorf("getting deal: %w", err)
	}

	milestones, err := s.repo.GetMilestonesByDeal(ctx, assist.DealID)
	if err != nil {
		return fmt.Errorf("listing milestones: %w", err)
	}

	now := time.Now().UTC()

	switch resolution {
	case "release":
		activeMilestone := selectAssistMilestone(milestones, false)
		if activeMilestone == nil {
			return fmt.Errorf("%w: no active held milestone to release", ErrInvalidInput)
		}

		if _, err := s.releaseMilestoneViaCanonicalPath(ctx, deal, activeMilestone); err != nil {
			return fmt.Errorf("releasing milestone: %w", err)
		}
		if nextStatus, err := s.repo.UpdateDealStatusFromMilestones(ctx, deal.ID); err != nil {
			return fmt.Errorf("updating deal status: %w", err)
		} else {
			if nextStatus != StatusDisputed {
				_ = s.repo.UpdateDisputeResolution(ctx, deal.ID, nextStatus, resolvedBy)
			}
			if nextStatus == StatusReleased {
				deal.Status = StatusReleased
				s.notifyReleased(deal)
			}
		}

	case "refund":
		activeMilestone := selectAssistMilestone(milestones, true)
		if activeMilestone == nil {
			return fmt.Errorf("%w: no active hold to refund", ErrInvalidInput)
		}

		if err := s.cancelMilestoneHold(ctx, activeMilestone); err != nil {
			return fmt.Errorf("cancelling milestone hold: %w", err)
		}
		if err := s.repo.UpdateMilestoneStatus(ctx, activeMilestone.ID, MilestoneRefunded, &now); err != nil {
			return fmt.Errorf("updating milestone status: %w", err)
		}
		if nextStatus, err := s.repo.UpdateDealStatusFromMilestones(ctx, deal.ID); err != nil {
			return fmt.Errorf("updating deal status: %w", err)
		} else if nextStatus != StatusDisputed {
			_ = s.repo.UpdateDisputeResolution(ctx, deal.ID, nextStatus, resolvedBy)
		}
		s.notifyExited(deal)
	}

	assist.Status = AssistStatusResolved
	assist.ResolvedAt = &now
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
