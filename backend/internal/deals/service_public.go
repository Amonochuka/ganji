package deals

import (
	"context"
	"fmt"
	"strings"
)

// GetPublicDeal returns a safe, public view of the deal for the shareable
// link. No auth required — anyone holding the (unguessable, rotatable)
// share_token can see it. We expose only the fields needed to pay and track
// the deal, never secrets (preimage, payee_invoice, client_email,
// checking_id, the internal deal id, or the share token itself).
//
// Before answering, GetPublicDeal re-checks the hold's status with LNbits and
// LND and locks the deal if the payment landed. The client who opens this link has no
// account, so they can never hit the freelancer-only poll endpoint — without
// this refresh the page would stay "awaiting_payment" if the webhook was
// delayed, lost, or never configured. LNbits being down is not a visitor
// error: we just fall back to the last known status.
func (s *Service) GetPublicDeal(ctx context.Context, shareToken string) (*PublicDeal, error) {
	if shareToken == "" {
		return nil, fmt.Errorf("%w: share token is required", ErrInvalidInput)
	}
	deal, err := s.repo.GetDealByShareToken(ctx, shareToken)
	if err != nil {
		return nil, err
	}
	ms, _ := s.repo.GetMilestonesByDeal(ctx, deal.ID)
	for i := range ms {
		_ = s.refreshMilestonePayment(ctx, &ms[i])
	}
	ms, _ = s.repo.GetMilestonesByDeal(ctx, deal.ID)
	views := make([]MilestoneView, 0, len(ms))
	activeInvoice := deal.Invoice
	if len(ms) > 0 {
		activeInvoice = ""
	}
	activeStatus := deal.Status
	payoutResetAvailable := false
	for i := range ms {
		view := milestoneViewFrom(ms[i])
		view.PayoutResetAvailable = canResetMilestonePayoutAttempt(&ms[i])
		views = append(views, view)
		payoutResetAvailable = payoutResetAvailable || view.PayoutResetAvailable
		if ms[i].Status == MilestoneAwaitingPayment && ms[i].Invoice != "" && activeInvoice == "" {
			activeInvoice = ms[i].Invoice
		}
		if ms[i].Status == MilestoneAwaitingPayment {
			activeStatus = StatusAwaitingPayment
		}
	}
	if active := ActiveMilestone(ms); active != nil {
		if activeInvoice == "" && (active.Status == MilestoneFunded || active.Status == MilestoneInProgress) && active.Invoice != "" {
			activeInvoice = active.Invoice
		}
		switch active.Status {
		case MilestoneAwaitingPayment, MilestonePending:
			activeStatus = StatusAwaitingPayment
		case MilestoneDisputed, MilestoneRejected:
			activeStatus = StatusDisputed
		case MilestoneFunded, MilestoneInProgress:
			activeStatus = StatusLocked
		case MilestoneWorkSubmitted, MilestoneCompleted:
			activeStatus = StatusWorkSubmitted
		}
	} else if len(ms) > 0 {
		if freshDeal, err := s.repo.GetDealByID(ctx, deal.ID); err == nil && freshDeal != nil {
			activeStatus = freshDeal.Status
		}
	}
	return &PublicDeal{
		Title:                deal.Title,
		AmountSats:           deal.AmountSats,
		SourcePlatform:       deal.SourcePlatform,
		Invoice:              activeInvoice,
		Status:               activeStatus,
		PayoutResetAvailable: payoutResetAvailable,
		DisputeReason:        deal.DisputeReason,
		CreatedAt:            deal.CreatedAt,
		Milestones:           views,
	}, nil
}

func (s *Service) AuthorizePublicClient(ctx context.Context, shareToken, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return ErrForbidden
	}
	deal, err := s.repo.GetDealByShareToken(ctx, shareToken)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(deal.ClientEmail), email) {
		return ErrForbidden
	}
	return nil
}
