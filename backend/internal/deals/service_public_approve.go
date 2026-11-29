package deals

import (
	"context"
	"fmt"
)

// PublicApproveDeal allows a client to approve a deal from the public share link.
// Milestone mode: releases the next submitted/completed milestone escrow independently without auto-funding or starting other milestones; marks the deal released once all milestones are released.
// Legacy mode (no milestones / deal-level escrow): releases the single deal hold.
func (s *Service) PublicApproveDeal(ctx context.Context, shareToken string) (*Deal, error) {
	if shareToken == "" {
		return nil, fmt.Errorf("%w: share token is required", ErrInvalidInput)
	}

	deal, err := s.repo.GetDealByShareToken(ctx, shareToken)
	if err != nil {
		return nil, err
	}

	ms, err := s.repo.GetMilestonesByDeal(ctx, deal.ID)
	if err != nil {
		return nil, err
	}
	for i := range ms {
		_ = s.refreshMilestonePayment(ctx, &ms[i])
	}
	ms, _ = s.repo.GetMilestonesByDeal(ctx, deal.ID)
	idx := -1
	for i := range ms {
		st := ms[i].Status
		if st == MilestoneWorkSubmitted || st == MilestoneCompleted {
			idx = i
			break
		}
	}
	if idx < 0 {
		for i := range ms {
			if ms[i].Status == MilestoneDisputed || ms[i].Status == MilestoneRejected {
				return nil, fmt.Errorf("%w: milestone %d is under review/dispute; independent resolution required", ErrInvalidTransition, ms[i].Order)
			}
			if ms[i].Status == MilestoneAwaitingPayment || ms[i].Status == MilestonePending || ms[i].Status == MilestoneFunded || ms[i].Status == MilestoneInProgress {
				return nil, fmt.Errorf("%w: milestone %d is not submitted for approval", ErrInvalidTransition, ms[i].Order)
			}
		}
		return nil, fmt.Errorf("%w: no milestone available for approval", ErrInvalidTransition)
	}
	target := ms[idx]
	if err := ensurePriorMilestonesTerminal(ms, target.Order); err != nil {
		return nil, err
	}
	if _, err := s.releaseMilestoneViaCanonicalPath(ctx, deal, &target); err != nil {
		return nil, err
	}
	rel, _ := s.repo.GetMilestoneByID(ctx, target.ID)
	nextStatus, err := s.repo.UpdateDealStatusFromMilestones(ctx, deal.ID)
	if err == nil {
		deal.Status = nextStatus
	}
	if rel != nil && rel.Status == MilestoneReleased {
		if nextStatus == StatusReleased {
			s.notifyReleased(deal)
		} else {
			s.notifyMilestoneMoved(deal, target.Order, target.Order+1)
		}
	}
	fresh, _ := s.repo.GetDealByID(ctx, deal.ID)
	if fresh != nil {
		return fresh, nil
	}
	return deal, nil
}
