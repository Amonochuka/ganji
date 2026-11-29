package deals

import (
	"context"
	"fmt"
	"strings"
)

// UpdatePayeeInvoice lets the freelancer replace the payout destination for the
// active milestone while the deal is still open. If the original payee invoice
// expired mid-deal the approve-time payout leg would fail and leave the escrow
// settled but the deal unreleased; a fresh invoice here unsticks it —
// re-approving then forwards the funds to the new invoice. Frozen once the deal
// is released or refunded.
func (s *Service) UpdatePayeeInvoice(ctx context.Context, userID, dealID, bolt11 string) (*Deal, error) {
	return s.UpdateMilestonePayeeInvoice(ctx, userID, dealID, "", bolt11)
}

func (s *Service) UpdateMilestonePayeeInvoice(ctx context.Context, userID, dealID, milestoneID, bolt11 string) (*Deal, error) {
	dealID = strings.TrimSpace(dealID)
	milestoneID = strings.TrimSpace(milestoneID)
	bolt11 = strings.TrimSpace(bolt11)

	if dealID == "" {
		return nil, fmt.Errorf("%w: deal id is required", ErrInvalidInput)
	}

	if bolt11 == "" {
		return nil, fmt.Errorf("%w: payee invoice is required", ErrInvalidInput)
	}

	deal, err := s.repo.GetDealByID(ctx, dealID)
	if err != nil {
		return nil, err
	}

	if deal.FreelancerID != userID {
		return nil, ErrForbidden
	}

	switch deal.Status {
	case StatusReleased, StatusRefunded:
		return nil, fmt.Errorf("%w: payee invoice is frozen once the deal is %s", ErrInvalidInput, deal.Status)
	}

	ms, err := s.repo.GetMilestonesByDeal(ctx, dealID)
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, fmt.Errorf("%w: deal has no milestones", ErrInvalidTransition)
	}
	var target *Milestone
	if milestoneID != "" {
		for i := range ms {
			if ms[i].ID == milestoneID {
				target = &ms[i]
				break
			}
		}
		if target == nil {
			return nil, ErrMilestoneNotFound
		}
		if target.Status == MilestoneReleased || target.Status == MilestoneRefunded || target.Status == MilestoneExited {
			return nil, fmt.Errorf("%w: payee invoice is frozen once milestone %d is %s", ErrInvalidTransition, target.Order, target.Status)
		}
	} else {
		for i := range ms {
			if ms[i].Status == MilestoneReleased || ms[i].Status == MilestoneRefunded || ms[i].Status == MilestoneExited {
				continue
			}
			target = &ms[i]
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("%w: no open milestone is waiting for a payout invoice", ErrInvalidTransition)
	}
	if err := s.validatePayeeInvoiceAmount(ctx, bolt11, target.AmountSats); err != nil {
		return nil, err
	}

	if err := s.repo.UpdateMilestonePayeeInvoice(ctx, target.ID, bolt11); err != nil {
		return nil, fmt.Errorf("updating milestone payee invoice: %w", err)
	}
	if target.Order <= 1 || ActiveMilestone(ms) != nil && ActiveMilestone(ms).ID == target.ID {
		if err := s.repo.UpdatePayeeInvoice(ctx, dealID, bolt11); err != nil {
			return nil, fmt.Errorf("updating payee invoice: %w", err)
		}
		deal.PayeeInvoice = bolt11
	}

	return deal, nil
}
