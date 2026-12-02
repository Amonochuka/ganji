package deals

import (
	"context"
	"fmt"
	"log"
	"strings"
)

// anchorReleasedDeal writes the Live CV anchors for accepted work. Best-effort
// and deliberately off the money path: a failed anchor must never roll back a
// completed release, and the public CV self-heals any missing anchors on its
// next read anyway.
func (s *Service) anchorReleasedDeal(ctx context.Context, deal *Deal) {
	if s.cv == nil {
		return
	}
	if err := s.cv.AnchorReleasedDeal(ctx, deal.FreelancerID, deal.ID); err != nil {
		log.Printf("cv: anchoring released deal %s: %v", deal.ID, err)
	}
}

// checkOutgoingPayout reports whether an outgoing payout payment is confirmed,
// failed, or still ambiguous. It reports:
//   - confirmed=true when the payout is verifiably done (paid + a terminal
//     success status);
//   - failed=true when the payout is verifiably NOT done (a terminal failure
//     status);
//   - otherwise ambiguous — the payout may still be in flight.
func (s *Service) checkOutgoingPayout(ctx context.Context, payoutCheckingID string) (confirmed, failed bool, err error) {
	payment, err := s.lnbits.CheckPayment(ctx, payoutCheckingID)
	if err != nil {
		return false, false, err
	}
	if payment.Paid && isPayoutConfirmed(payment.Details.Status) {
		return true, false, nil
	}
	if isPayoutFailed(payment.Details.Status) {
		return false, true, nil
	}
	return false, false, nil
}

// checkOutgoingPayoutWithTracker prefers deterministic node tracking
// (LND TrackPaymentV2 by 32-byte payment_hash) when an OutgoingPaymentTracker
// is configured, falling back to LNbits CheckPayment otherwise.
// Transport/node errors always return err != nil and never report failed=true.
func (s *Service) checkOutgoingPayoutWithTracker(ctx context.Context, paymentHash, payoutCheckingID string) (confirmed, failed, nodeUnknown bool, err error) {
	hash := strings.TrimSpace(paymentHash)
	if hash == "" && len(strings.TrimSpace(payoutCheckingID)) == 64 {
		hash = strings.TrimSpace(payoutCheckingID)
	}
	if s.outgoingTracker != nil && hash != "" {
		state, trackErr := s.outgoingTracker.TrackOutgoingPayment(ctx, hash)
		if trackErr != nil {
			return false, false, false, trackErr
		}
		switch state {
		case "SUCCEEDED":
			return true, false, false, nil
		case "FAILED":
			return false, true, false, nil
		case "IN_FLIGHT":
			return false, false, false, nil
		case "UNKNOWN":
			if payoutCheckingID == "" {
				return false, false, true, nil
			}
			ok, lnbitsFailed, lnbitsErr := s.checkOutgoingPayout(ctx, payoutCheckingID)
			if lnbitsErr != nil {
				return false, false, false, lnbitsErr
			}
			return ok, lnbitsFailed, false, nil
		}
	}
	if payoutCheckingID == "" {
		return false, false, false, nil
	}
	ok, lnbitsFailed, lnbitsErr := s.checkOutgoingPayout(ctx, payoutCheckingID)
	return ok, lnbitsFailed, false, lnbitsErr
}

func (s *Service) isMilestoneHoldSettled(ctx context.Context, m *Milestone) (bool, error) {
	if m == nil || m.CheckingID == "" {
		return false, fmt.Errorf("%w: milestone has no escrow invoice", ErrInvalidInput)
	}
	payment, err := s.lnbits.CheckPayment(ctx, m.CheckingID)
	if err != nil {
		return false, err
	}
	return isHoldSettled(payment.Details.Status), nil
}
