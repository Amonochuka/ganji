package deals

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/Amonochuka/ganji-backend/internal/lnbits"
)

func isMilestoneTerminal(s MilestoneStatus) bool {
	return s == MilestoneReleased || s == MilestoneRefunded || s == MilestoneExited
}

func ensurePriorMilestonesTerminal(ms []Milestone, targetOrder int) error {
	for i := range ms {
		if ms[i].Order < targetOrder && !isMilestoneTerminal(ms[i].Status) {
			return fmt.Errorf("%w: milestone %d must be completed before milestone %d can be funded", ErrInvalidTransition, ms[i].Order, targetOrder)
		}
	}
	return nil
}

// FundDeal funds a deal or milestone hold through a linked client wallet.
// LNbits paid=true is not proof that funds are locked, so the deal only
// transitions from awaiting_payment to locked after the escrow node reports an
// accepted hold under the deal's payment hash.
func (s *Service) FundDeal(ctx context.Context, shareToken, milestoneID, walletURL, walletKey string) (*PublicDeal, error) {
	if strings.TrimSpace(shareToken) == "" {
		return nil, fmt.Errorf("%w: share token is required", ErrInvalidInput)
	}
	endpoint, err := s.validateWalletEndpoint(walletURL)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(walletKey)
	if key == "" {
		return nil, fmt.Errorf("%w: wallet key is required", ErrInvalidInput)
	}
	if s.acceptedHolds == nil {
		return nil, ErrVerificationUnavailable
	}

	deal, err := s.repo.GetDealByShareToken(ctx, shareToken)
	if err != nil {
		return nil, err
	}

	flightKey := deal.ID + ":fund:" + milestoneID
	return s.runFundExclusive(ctx, flightKey, func() (*PublicDeal, error) {
		ms, err := s.repo.GetMilestonesByDeal(ctx, deal.ID)
		if err != nil {
			return nil, err
		}
		if len(ms) == 0 {
			return nil, fmt.Errorf("%w: deal has no milestones", ErrInvalidTransition)
		}

		if milestoneID != "" {
			m, err := s.repo.GetMilestoneByID(ctx, milestoneID)
			if err != nil {
				return nil, err
			}
			if err := ensurePriorMilestonesTerminal(ms, m.Order); err != nil {
				return nil, err
			}
			return s.fundMilestoneHold(ctx, deal, shareToken, m, endpoint, key)
		}

		for i := range ms {
			if ms[i].Status == MilestoneAwaitingPayment || ms[i].Status == MilestonePending {
				if err := ensurePriorMilestonesTerminal(ms, ms[i].Order); err != nil {
					return nil, err
				}
				return s.fundMilestoneHold(ctx, deal, shareToken, &ms[i], endpoint, key)
			}
		}
		return nil, fmt.Errorf("%w: no milestone is awaiting payment", ErrInvalidTransition)
	})
}

func (s *Service) fundMilestoneHold(ctx context.Context, deal *Deal, shareToken string, m *Milestone, walletURL, walletKey string) (*PublicDeal, error) {
	if m.DealID != deal.ID {
		return nil, ErrMilestoneNotFound
	}
	if m.Status != MilestoneAwaitingPayment && m.Status != MilestonePending {
		return nil, fmt.Errorf("%w: milestone %d is %s", ErrInvalidTransition, m.Order, m.Status)
	}

	var err error
	if m.CheckingID == "" || m.Invoice == "" || m.PreimageHash == "" {
		if err = s.FundMilestone(ctx, deal, m); err != nil {
			return nil, err
		}
		m, err = s.repo.GetMilestoneByID(ctx, m.ID)
		if err != nil {
			return nil, err
		}
	}
	if err := s.refreshMilestonePayment(ctx, m); err != nil {
		return nil, fmt.Errorf("checking escrow hold: %w", err)
	}
	m, err = s.repo.GetMilestoneByID(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	if m.Status != MilestoneAwaitingPayment && m.Status != MilestonePending {
		return nil, fmt.Errorf("%w: milestone %d is already %s", ErrInvalidTransition, m.Order, m.Status)
	}

	m, err = s.payMilestoneHoldWithWallet(ctx, deal, m, walletURL, walletKey)
	if err != nil {
		return nil, err
	}
	accepted, err := s.waitForAcceptedHold(ctx, m.PreimageHash, m.AmountSats)
	if err != nil {
		return nil, fmt.Errorf("verifying accepted hold: %w", err)
	}
	if !accepted {
		return nil, fmt.Errorf("%w: escrow node did not accept the milestone hold", ErrInvalidTransition)
	}
	transitioned, err := s.repo.UpdateMilestoneStatusIfCurrent(ctx, m.ID, MilestoneAwaitingPayment, MilestoneInProgress)
	if err != nil {
		return nil, err
	}
	if !transitioned {
		transitioned, err = s.repo.UpdateMilestoneStatusIfCurrent(ctx, m.ID, MilestoneFunded, MilestoneInProgress)
		if err != nil {
			return nil, err
		}
	}
	if !transitioned {
		fresh, ferr := s.repo.GetMilestoneByID(ctx, m.ID)
		if ferr == nil && (fresh.Status == MilestoneDisputed || fresh.Status == MilestoneRejected || fresh.Status == MilestoneExited || fresh.Status == MilestoneRefunded) {
			_, _ = s.repo.UpdateDealStatusFromMilestones(ctx, deal.ID)
			return s.GetPublicDeal(ctx, shareToken)
		}
		if fresh != nil && fresh.Status == MilestoneInProgress {
			_, _ = s.repo.UpdateDealStatusFromMilestones(ctx, deal.ID)
			return s.GetPublicDeal(ctx, shareToken)
		}
		return nil, fmt.Errorf("%w: milestone %d is %s", ErrInvalidTransition, m.Order, m.Status)
	}
	_, _ = s.repo.UpdateDealStatusFromMilestones(ctx, deal.ID)
	return s.GetPublicDeal(ctx, shareToken)
}

// PrepareMilestoneFunding generates the hold invoice for a pending milestone so
// a client can fund it independently (for example, by copying the Lightning invoice).
func (s *Service) PrepareMilestoneFunding(ctx context.Context, shareToken, milestoneID string) (*PublicDeal, error) {
	if strings.TrimSpace(shareToken) == "" {
		return nil, fmt.Errorf("%w: share token is required", ErrInvalidInput)
	}
	if strings.TrimSpace(milestoneID) == "" {
		return nil, fmt.Errorf("%w: milestone id is required", ErrInvalidInput)
	}
	deal, err := s.repo.GetDealByShareToken(ctx, shareToken)
	if err != nil {
		return nil, err
	}
	flightKey := deal.ID + ":prepare:" + milestoneID
	return s.runFundExclusive(ctx, flightKey, func() (*PublicDeal, error) {
		ms, err := s.repo.GetMilestonesByDeal(ctx, deal.ID)
		if err != nil {
			return nil, err
		}
		m, err := s.repo.GetMilestoneByID(ctx, milestoneID)
		if err != nil {
			return nil, err
		}
		if m.DealID != deal.ID {
			return nil, ErrMilestoneNotFound
		}
		if err := ensurePriorMilestonesTerminal(ms, m.Order); err != nil {
			return nil, err
		}
		if err := s.refreshMilestonePayment(ctx, m); err != nil {
			return nil, fmt.Errorf("checking escrow hold: %w", err)
		}
		m, err = s.repo.GetMilestoneByID(ctx, milestoneID)
		if err != nil {
			return nil, err
		}
		if m.Status == MilestoneAwaitingPayment && m.CheckingID != "" && m.Invoice != "" {
			return s.GetPublicDeal(ctx, shareToken)
		}
		if m.Status != MilestonePending && m.Status != MilestoneAwaitingPayment {
			return nil, fmt.Errorf("%w: milestone %d is %s", ErrInvalidTransition, m.Order, m.Status)
		}
		if err := s.FundMilestone(ctx, deal, m); err != nil {
			return nil, err
		}
		_, _ = s.repo.UpdateDealStatusFromMilestones(ctx, deal.ID)
		return s.GetPublicDeal(ctx, shareToken)
	})
}

func (s *Service) payMilestoneHoldWithWallet(ctx context.Context, deal *Deal, m *Milestone, walletURL, walletKey string) (*Milestone, error) {
	wallet := lnbits.NewClient(lnbits.Config{URL: walletURL, AdminKey: walletKey})
	if _, err := wallet.PayInvoice(ctx, m.Invoice); err != nil {
		// Hold invoices intentionally block settlement, so LNbits PayInvoice can
		// hit its HTTP timeout even after the HTLC is already held on Es.
		accepted, checkErr := s.isHoldAcceptedAfterWalletError(ctx, m.PreimageHash, m.AmountSats, !errors.Is(err, lnbits.ErrPayoutRefused))
		if checkErr == nil && accepted {
			return m, nil
		}
		if !errors.Is(err, lnbits.ErrPayoutRefused) {
			return nil, fmt.Errorf("%w: %w", ErrWalletPaymentFailed, err)
		}
		if m.PreimageHash != "" {
			_, _ = s.lnbits.CancelHold(ctx, m.PreimageHash)
		}
		if err := s.FundMilestone(ctx, deal, m); err != nil {
			return nil, fmt.Errorf("refreshing stale escrow hold: %w", err)
		}
		refreshed, err := s.repo.GetMilestoneByID(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		if _, err := wallet.PayInvoice(ctx, refreshed.Invoice); err != nil {
			accepted, retryCheckErr := s.isHoldAcceptedAfterWalletError(ctx, refreshed.PreimageHash, refreshed.AmountSats, !errors.Is(err, lnbits.ErrPayoutRefused))
			if retryCheckErr == nil && accepted {
				return refreshed, nil
			}
			return nil, fmt.Errorf("%w: %w", ErrWalletPaymentFailed, err)
		}
		return refreshed, nil
	}
	return m, nil
}

func (s *Service) isHoldAcceptedAfterWalletError(ctx context.Context, paymentHash string, amountSats int64, retryBrief bool) (bool, error) {
	attempts := 1
	if retryBrief {
		attempts = 3
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		accepted, err := s.acceptedHolds.IsAcceptedHold(ctx, paymentHash, amountSats)
		if err == nil && accepted {
			return true, nil
		}
		lastErr = err
		if i == attempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			if lastErr != nil {
				return false, lastErr
			}
			return false, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return false, lastErr
}

func (s *Service) waitForAcceptedHold(ctx context.Context, paymentHash string, amountSats int64) (bool, error) {
	const attempts = 15
	const baseDelay = 2 * time.Second
	const jitter = 500 * time.Millisecond

	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		accepted, err := s.acceptedHolds.IsAcceptedHold(ctx, paymentHash, amountSats)
		if err != nil {
			lastErr = err
		} else {
			lastErr = nil
			if accepted {
				return true, nil
			}
		}
		if i == attempts-1 {
			break
		}
		delay := baseDelay + time.Duration(rand.Int63n(int64(jitter)))
		select {
		case <-ctx.Done():
			if lastErr != nil {
				return false, lastErr
			}
			return false, ctx.Err()
		case <-time.After(delay):
		}
	}
	if lastErr != nil {
		return false, lastErr
	}
	return false, nil
}
