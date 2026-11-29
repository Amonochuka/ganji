package deals

import (
	"context"
	"fmt"
	"log"
	"time"
)

func (s *Service) ExitDeal(ctx context.Context, dealID string) error {
	deal, err := s.repo.GetDealByID(ctx, dealID)
	if err != nil {
		return err
	}
	return s.exitDeal(ctx, deal)
}

func (s *Service) PublicExitDeal(ctx context.Context, shareToken string) (*PublicDeal, error) {
	if shareToken == "" {
		return nil, fmt.Errorf("%w: share token is required", ErrInvalidInput)
	}
	deal, err := s.repo.GetDealByShareToken(ctx, shareToken)
	if err != nil {
		return nil, err
	}
	if err := s.exitDeal(ctx, deal); err != nil {
		return nil, err
	}
	return s.GetPublicDeal(ctx, shareToken)
}

func (s *Service) exitDeal(ctx context.Context, deal *Deal) error {
	now := time.Now().UTC()

	tx1, err := s.repo.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx1.Rollback()
	repo1 := s.repo.WithTx(tx1)

	lockedDeal, err := repo1.GetDealForUpdate(ctx, deal.ID)
	if err != nil {
		return err
	}
	milestones, err := repo1.GetMilestonesByDeal(ctx, deal.ID)
	if err != nil {
		return err
	}
	if len(milestones) == 0 {
		return fmt.Errorf("%w: deal has no milestones", ErrInvalidTransition)
	}

	var (
		exitableCount int
		toExit        []string
		toDispute     []string
		toCancel      []Milestone
	)
	for i := range milestones {
		m, err := repo1.GetMilestoneForUpdate(ctx, milestones[i].ID)
		if err != nil {
			return err
		}
		if m.Status == MilestoneReleased || m.Status == MilestoneRefunded || m.Status == MilestoneExited || m.Status == MilestoneDisputed {
			continue
		}
		exitableCount++
		switch m.Status {
		case MilestoneAwaitingPayment, MilestoneFunded, MilestoneInProgress, MilestonePending:
			if m.PreimageHash != "" && m.Status != MilestonePending {
				toCancel = append(toCancel, *m)
			} else {
				toExit = append(toExit, m.ID)
			}
		case MilestoneWorkSubmitted, MilestoneCompleted, MilestoneRejected:
			if m.PayoutCheckingID != "" || m.PayoutAttemptedAt.Valid {
				return fmt.Errorf("%w: milestone %d payout is already attempted or in progress; clear or reconcile payout first", ErrInvalidTransition, m.Order)
			}
			toDispute = append(toDispute, m.ID)
		default:
			toExit = append(toExit, m.ID)
		}
	}
	if exitableCount == 0 {
		return fmt.Errorf("%w: deal cannot be exited (all milestones are already resolved or under dispute)", ErrInvalidTransition)
	}

	for _, id := range toExit {
		if err := repo1.UpdateMilestoneStatus(ctx, id, MilestoneExited, &now); err != nil {
			return err
		}
	}
	for _, id := range toDispute {
		if err := repo1.UpdateMilestoneStatus(ctx, id, MilestoneDisputed, &now); err != nil {
			return err
		}
	}
	if len(toDispute) > 0 && lockedDeal.DisputeReason == "" {
		reason := "exit requested while milestone requires review (post-submission)"
		if err := repo1.UpdateDealDisputeReason(ctx, deal.ID, reason); err != nil {
			return err
		}
		deal.DisputeReason = reason
	}
	if len(toCancel) == 0 {
		if _, err := repo1.UpdateDealStatusFromMilestones(ctx, deal.ID); err != nil {
			return err
		}
	}
	if err := tx1.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	if len(toCancel) > 0 {
		for i := range toCancel {
			if err := s.cancelMilestoneHold(ctx, &toCancel[i]); err != nil {
				log.Printf("warn: cancel milestone hold on exit deal=%s milestone=%s: %v", deal.ID, toCancel[i].ID, err)
				// Best-effort exit: a failed cancel does not block the
				// exit, but the milestone is still marked refunded so the
				// deal can terminate; hold-expiry sweep is the backstop for
				// an old hold that could not be cancelled. Mirrors the
				// milestone-mode exit contract in the redesign notes.
			}
		}

		tx2, err := s.repo.BeginTx(ctx)
		if err != nil {
			return fmt.Errorf("begin transaction: %w", err)
		}
		defer tx2.Rollback()
		repo2 := s.repo.WithTx(tx2)

		for i := range toCancel {
			m, err := repo2.GetMilestoneForUpdate(ctx, toCancel[i].ID)
			if err != nil {
				return err
			}
			switch m.Status {
			case MilestoneReleased, MilestoneRefunded, MilestoneExited, MilestoneDisputed:
				continue
			case MilestoneWorkSubmitted, MilestoneCompleted, MilestoneRejected:
				if m.PayoutCheckingID != "" || m.PayoutAttemptedAt.Valid {
					return fmt.Errorf("%w: milestone %d payout is already attempted or in progress", ErrInvalidTransition, m.Order)
				}
				if err := repo2.UpdateMilestoneStatus(ctx, m.ID, MilestoneDisputed, &now); err != nil {
					return err
				}
				if lockedDeal.DisputeReason == "" {
					reason := "exit requested while milestone requires review (post-submission)"
					_ = repo2.UpdateDealDisputeReason(ctx, deal.ID, reason)
					deal.DisputeReason = reason
				}
			default:
				if err := repo2.UpdateMilestoneStatus(ctx, m.ID, MilestoneRefunded, &now); err != nil {
					return err
				}
			}
		}
		if _, err := repo2.UpdateDealStatusFromMilestones(ctx, deal.ID); err != nil {
			return err
		}
		if err := tx2.Commit(); err != nil {
			return fmt.Errorf("commit transaction: %w", err)
		}
	}

	s.notifyExited(deal)
	return nil
}
