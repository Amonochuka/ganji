package deals

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
)

const (
	maxDealTitleChars      = 200
	maxSourcePlatformChars = 100
	maxMilestoneTitleChars = 200
	maxMilestonesPerDeal   = 25
)

func (s *Service) CreateDealWithMilestones(ctx context.Context, deal *Deal, milestones []MilestoneInput) error {
	deal.Title = strings.TrimSpace(deal.Title)
	deal.SourcePlatform = strings.TrimSpace(deal.SourcePlatform)
	deal.PayeeInvoice = strings.TrimSpace(deal.PayeeInvoice)

	if deal.FreelancerID == "" {
		return fmt.Errorf("%w: freelancer id is required", ErrInvalidInput)
	}
	deal.ClientEmail = strings.ToLower(strings.TrimSpace(deal.ClientEmail))
	if !isValidEmail(deal.ClientEmail) {
		return fmt.Errorf("%w: valid client email is required", ErrInvalidInput)
	}
	if deal.Title == "" {
		return fmt.Errorf("%w: title is required", ErrInvalidInput)
	}
	if len(deal.Title) > maxDealTitleChars {
		return fmt.Errorf("%w: title is too long", ErrInvalidInput)
	}
	if deal.SourcePlatform == "" {
		return fmt.Errorf("%w: source platform is required", ErrInvalidInput)
	}
	if len(deal.SourcePlatform) > maxSourcePlatformChars {
		return fmt.Errorf("%w: source platform is too long", ErrInvalidInput)
	}
	if deal.PayeeInvoice == "" {
		return fmt.Errorf("%w: payee invoice is required", ErrInvalidInput)
	}
	if deal.Status == "" {
		deal.Status = StatusAwaitingPayment
	}

	if len(milestones) == 0 {
		return fmt.Errorf("%w: at least one milestone is required; every deal uses milestone-based escrow", ErrInvalidInput)
	}
	if len(milestones) > maxMilestonesPerDeal {
		return fmt.Errorf("%w: too many milestones", ErrInvalidInput)
	}

	var total int64
	for i, mi := range milestones {
		if err := normalizeMilestoneSchedule(&milestones[i]); err != nil {
			return err
		}
		if err := normalizeMilestoneReview(&milestones[i]); err != nil {
			return err
		}
		if milestones[i].DeliveryDays == 0 {
			milestones[i].DeliveryDays = 7
		} else if milestones[i].DeliveryDays < 1 || milestones[i].DeliveryDays > maxMilestoneScheduleDays {
			return fmt.Errorf("%w: milestone delivery days must be between 1 and %d", ErrInvalidInput, maxMilestoneScheduleDays)
		}
		milestones[i].Title = strings.TrimSpace(mi.Title)
		milestones[i].PayeeInvoice = strings.TrimSpace(mi.PayeeInvoice)
		if milestones[i].Title == "" || mi.AmountSats <= 0 {
			return fmt.Errorf("%w: each milestone needs a title and positive amount", ErrInvalidInput)
		}
		if len(milestones[i].Title) > maxMilestoneTitleChars {
			return fmt.Errorf("%w: milestone title is too long", ErrInvalidInput)
		}
		total += mi.AmountSats
	}
	deal.AmountSats = total

	payeeInvoices := make([]string, len(milestones))
	for i := range milestones {
		invoice := milestones[i].PayeeInvoice
		if i == 0 && invoice == "" {
			invoice = deal.PayeeInvoice
		}
		if invoice == "" {
			// Only M1 needs a payout invoice at creation; later milestones set
			// their own payout invoice when funded so no premature pending
			// invoices are created in the freelancer's wallet.
			continue
		}
		decoded, err := s.decodeAndValidatePayeeInvoice(ctx, invoice, milestones[i].AmountSats)
		if err != nil {
			return err
		}
		reviewScoped := &Milestone{
			AmountSats: milestones[i].AmountSats,
			ReviewDays: milestones[i].ReviewDays,
			WorkDueAt:  nullTimeFromPtr(milestones[i].WorkDueAt),
		}
		if err := validatePayeeInvoiceCoversReview(decoded, reviewScoped); err != nil {
			return err
		}
		payeeInvoices[i] = invoice
	}
	if len(payeeInvoices) > 0 {
		deal.PayeeInvoice = payeeInvoices[0]
	}

	shareToken, err := generateShareToken()
	if err != nil {
		return fmt.Errorf("generating share token: %w", err)
	}
	deal.ShareToken = shareToken

	first := &Milestone{
		Title:        milestones[0].Title,
		AmountSats:   milestones[0].AmountSats,
		DeliveryDays: milestones[0].DeliveryDays,
		ReviewDays:   milestones[0].ReviewDays,
		PayeeInvoice: payeeInvoices[0],
		WorkStartAt:  nullTimeFromPtr(milestones[0].WorkStartAt),
		WorkDueAt:    nullTimeFromPtr(milestones[0].WorkDueAt),
		Order:        1,
		Status:       MilestonePending,
	}
	if err := s.prepareMilestoneHold(ctx, deal, first); err != nil {
		return err
	}
	deal.Status = StatusAwaitingPayment

	tx, err := s.repo.BeginTx(ctx)
	if err != nil {
		if first.PreimageHash != "" {
			s.cancelOrphanHold(ctx, first.PreimageHash)
		}
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()
	repo := s.repo.WithTx(tx)

	if err := repo.CreateDeal(ctx, deal); err != nil {
		if first.PreimageHash != "" {
			s.cancelOrphanHold(ctx, first.PreimageHash)
		}
		return err
	}

	for i, mi := range milestones {
		m := &Milestone{DealID: deal.ID, Title: mi.Title, AmountSats: mi.AmountSats, DeliveryDays: mi.DeliveryDays, ReviewDays: mi.ReviewDays, PayeeInvoice: payeeInvoices[i], WorkStartAt: nullTimeFromPtr(mi.WorkStartAt), WorkDueAt: nullTimeFromPtr(mi.WorkDueAt), Order: i + 1, Status: MilestonePending}
		if i == 0 {
			*m = *first
			m.DealID = deal.ID
		}
		if err := repo.CreateMilestone(ctx, m); err != nil {
			if m.PreimageHash != "" {
				s.cancelOrphanHold(ctx, m.PreimageHash)
			}
			return err
		}
		if err := repo.UpdateMilestonePayeeInvoice(ctx, m.ID, payeeInvoices[i]); err != nil {
			if m.PreimageHash != "" {
				s.cancelOrphanHold(ctx, m.PreimageHash)
			}
			return fmt.Errorf("persisting milestone payee invoice: %w", err)
		}
		if i == 0 {
			if err := repo.UpdateMilestoneEscrow(ctx, m); err != nil {
				s.cancelOrphanHold(ctx, m.PreimageHash)
				return err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		if first.PreimageHash != "" {
			s.cancelOrphanHold(ctx, first.PreimageHash)
		}
		return fmt.Errorf("commit transaction: %w", err)
	}

	deal.Status = StatusAwaitingPayment
	return nil
}

// cancelOrphanHold tears down a hold invoice that was drawn before its deal
// row could be persisted, so a paying client is never stranded against a hold
// with no DB row behind it. Best-effort: cancellation failure is logged, not
// returned — the caller's original error is the one the client must see (and
// the hold-expiry sweep is the backstop for anything left standing).
func (s *Service) cancelOrphanHold(_ context.Context, preimageHash string) {
	cancelCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := s.lnbits.CancelHold(cancelCtx, preimageHash); err != nil {
		log.Printf("warn: cancelling orphaned hold %s: %v", preimageHash, err)
	}
}
