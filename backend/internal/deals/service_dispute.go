package deals

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// DisputeDeal raises a dispute: the client must state, in writing, why they
// refuse the work, and the deal freezes in the 'disputed' arbitration state.
// Only the client (matched by client_email) can dispute.
//
// Disputing here does NOT move money. The hold stays held on the network —
// neither refunding the client nor paying the freelancer — until an arbiter
// resolves the dispute to released or refunded. This is the deliberate
// safeguard against pay → take the work → cancel: the funds are frozen and
// only an operator can release them. A client who changes their mind can
// still approve the deal instead (disputed -> released settles and pays).
func (s *Service) DisputeDeal(ctx context.Context, email, dealID, reason string) (*Deal, error) {
	if dealID == "" {
		return nil, fmt.Errorf("%w: deal id is required", ErrInvalidInput)
	}

	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, fmt.Errorf("%w: a dispute reason is required", ErrInvalidInput)
	}
	if length := len([]rune(reason)); length > maxDisputeReasonRunes {
		return nil, fmt.Errorf("%w: dispute reason must be at most %d characters", ErrInvalidInput, maxDisputeReasonRunes)
	}

	deal, err := s.repo.GetDealByID(ctx, dealID)
	if err != nil {
		return nil, err
	}

	if !strings.EqualFold(deal.ClientEmail, email) {
		return nil, ErrForbidden
	}

	switch deal.Status {
	case StatusLocked, StatusWorkSubmitted, StatusReviewing:
	default:
		return nil, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, deal.Status, StatusDisputed)
	}

	tx, err := s.repo.BeginTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()
	repo := s.repo.WithTx(tx)

	milestones, err := repo.GetMilestonesByDeal(ctx, dealID)
	if err != nil {
		return nil, fmt.Errorf("loading milestones for dispute %s: %w", dealID, err)
	}

	var toDispute []string
	for i := range milestones {
		locked, err := repo.GetMilestoneForUpdate(ctx, milestones[i].ID)
		if err != nil {
			return nil, fmt.Errorf("locking milestone %s for dispute: %w", milestones[i].ID, err)
		}
		if !CanMilestoneTransition(locked.Status, MilestoneDisputed) {
			continue
		}
		if locked.PayoutCheckingID != "" || locked.PayoutAttemptedAt.Valid {
			return nil, fmt.Errorf("%w: milestone %d payout is already attempted or in progress; clear or reconcile payout first", ErrInvalidTransition, locked.Order)
		}
		toDispute = append(toDispute, locked.ID)
	}

	// Guard the write against the still-valid status we just read. Without the
	// guard, a dispute racing an approve that already released the deal could
	// flip a released (money-moved) deal back to disputed.
	transitioned, err := repo.UpdateDisputeIfCurrent(ctx, dealID, deal.Status, reason)
	if err != nil {
		return nil, fmt.Errorf("raising dispute for deal %s: %w", dealID, err)
	}
	if !transitioned {
		return nil, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, deal.Status, StatusDisputed)
	}

	now := time.Now().UTC()
	for _, milestoneID := range toDispute {
		if err := repo.UpdateMilestoneStatus(ctx, milestoneID, MilestoneDisputed, &now); err != nil {
			return nil, fmt.Errorf("marking milestone %s disputed: %w", milestoneID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit transaction: %w", err)
	}

	deal.Status = StatusDisputed
	deal.DisputeReason = reason
	deal.DisputedAt = sql.NullTime{Time: now, Valid: true}

	s.notifyDisputed(deal)
	return deal, nil
}
