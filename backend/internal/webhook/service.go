package webhook

import (
	"context"
	"errors"
	"fmt"
	"github.com/Amonochuka/ganji-backend/internal/deals"
	"github.com/Amonochuka/ganji-backend/internal/lnbits"
)

// Sentinel errors so the handler can map to distinct HTTP status codes.
var (
	ErrMalformedPayload = errors.New("malformed webhook payload")
	ErrPaymentFailed    = errors.New("payment not successful")
	ErrDealNotFound     = errors.New("no deal for checking_id")
)

// DealReader abstracts the deal and milestone repository methods the webhook needs.
type DealReader interface {
	GetMilestoneByCheckingID(ctx context.Context, checkingID string) (*deals.Milestone, error)
	UpdateMilestoneStatusIfCurrent(ctx context.Context, milestoneID string, expected, status deals.MilestoneStatus) (bool, error)
	UpdateDealStatusFromMilestones(ctx context.Context, dealID string) (deals.Status, error)
	GetDealByID(ctx context.Context, id string) (*deals.Deal, error)
	GetDealByCheckingID(ctx context.Context, checkingID string) (*deals.Deal, error)
	UpdateStatusIfCurrent(ctx context.Context, dealID string, expected, status deals.Status) (bool, error)
}

// PaymentChecker abstracts the LNbits method needed by the webhook.
type PaymentChecker interface {
	CheckPayment(ctx context.Context, checkingID string) (*lnbits.CheckPaymentResponse, error)
}

// EmailSender abstracts the email service for notifications.
type EmailSender interface {
	PaymentLocked(ctx context.Context, deal *deals.Deal)
}

type Service struct {
	repo          DealReader
	lnbits        PaymentChecker
	email         EmailSender
	acceptedHolds deals.AcceptedHoldChecker
}

func NewService(repo DealReader, lnbitsClient PaymentChecker, emailSvcs ...EmailSender) *Service {
	s := &Service{
		repo:   repo,
		lnbits: lnbitsClient,
	}
	if len(emailSvcs) > 0 {
		s.email = emailSvcs[0]
	}
	return s
}

func (s *Service) SetAcceptedHoldChecker(checker deals.AcceptedHoldChecker) {
	s.acceptedHolds = checker
}

// HandlePayment processes an LNbits payment notification and transitions the
// matching milestone (or legacy deal) from awaiting_payment to in_progress/locked
// only when the escrow node has accepted the hold.
func (s *Service) HandlePayment(ctx context.Context, notification *PaymentNotification) error {
	if notification.CheckingID == "" {
		return fmt.Errorf("%w: missing checking_id", ErrMalformedPayload)
	}

	if _, err := s.lnbits.CheckPayment(ctx, notification.CheckingID); err != nil {
		return fmt.Errorf("verify payment with lnbits: %w", err)
	}

	milestone, err := s.repo.GetMilestoneByCheckingID(ctx, notification.CheckingID)
	if err == nil {
		return s.handleMilestonePayment(ctx, milestone)
	}
	if !errors.Is(err, deals.ErrMilestoneNotFound) {
		return fmt.Errorf("lookup milestone by checking_id: %w", err)
	}

	deal, err := s.repo.GetDealByCheckingID(ctx, notification.CheckingID)
	if err != nil {
		if errors.Is(err, deals.ErrDealNotFound) {
			return fmt.Errorf("%w: %s", ErrDealNotFound, notification.CheckingID)
		}

		return fmt.Errorf("lookup deal by checking_id: %w", err)
	}
	if deal.Status != deals.StatusAwaitingPayment {
		return nil
	}
	if s.acceptedHolds == nil {
		return fmt.Errorf("verify accepted hold with escrow node: %w", deals.ErrVerificationUnavailable)
	}

	accepted, err := s.acceptedHolds.IsAcceptedHold(ctx, deal.PreimageHash, deal.AmountSats)
	if err != nil {
		return fmt.Errorf("verify accepted hold with escrow node: %w", err)
	}
	if !accepted {
		return fmt.Errorf("%w: escrow node has not accepted the hold", ErrPaymentFailed)
	}

	transitioned, err := s.repo.UpdateStatusIfCurrent(ctx, deal.ID, deals.StatusAwaitingPayment, deals.StatusLocked)
	if err != nil {
		return fmt.Errorf("transition deal %s to locked: %w", deal.ID, err)
	}
	if transitioned && s.email != nil {
		s.email.PaymentLocked(context.Background(), deal)
	}

	return nil
}

func (s *Service) handleMilestonePayment(ctx context.Context, m *deals.Milestone) error {
	if m.Status != deals.MilestoneAwaitingPayment {
		return nil
	}
	if s.acceptedHolds == nil || m.PreimageHash == "" {
		return fmt.Errorf("verify accepted hold with escrow node: %w", deals.ErrVerificationUnavailable)
	}

	accepted, err := s.acceptedHolds.IsAcceptedHold(ctx, m.PreimageHash, m.AmountSats)
	if err != nil {
		return fmt.Errorf("verify accepted hold with escrow node: %w", err)
	}
	if !accepted {
		return fmt.Errorf("%w: escrow node has not accepted the hold", ErrPaymentFailed)
	}

	transitioned, err := s.repo.UpdateMilestoneStatusIfCurrent(ctx, m.ID, deals.MilestoneAwaitingPayment, deals.MilestoneInProgress)
	if err != nil {
		return fmt.Errorf("transition milestone %s to in_progress: %w", m.ID, err)
	}
	if !transitioned {
		return nil
	}

	nextStatus, err := s.repo.UpdateDealStatusFromMilestones(ctx, m.DealID)
	if err == nil && nextStatus == deals.StatusLocked && s.email != nil {
		if deal, derr := s.repo.GetDealByID(ctx, m.DealID); derr == nil {
			s.email.PaymentLocked(context.Background(), deal)
		}
	}
	return nil
}
