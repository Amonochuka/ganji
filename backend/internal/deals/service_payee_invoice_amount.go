package deals

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Amonochuka/ganji-backend/internal/lnbits"
)

func (s *Service) validatePayeeInvoiceAmount(ctx context.Context, bolt11 string, expectedSats int64) error {
	_, err := s.decodeAndValidatePayeeInvoice(ctx, bolt11, expectedSats)
	return err
}

func (s *Service) decodeAndValidatePayeeInvoice(ctx context.Context, bolt11 string, expectedSats int64) (*lnbits.DecodedPayment, error) {
	bolt11 = strings.TrimSpace(bolt11)
	if bolt11 == "" {
		return nil, fmt.Errorf("%w: payee invoice is required", ErrInvalidInput)
	}
	if expectedSats <= 0 {
		return nil, fmt.Errorf("%w: expected amount must be positive", ErrInvalidInput)
	}
	decoded, err := s.lnbits.DecodePayment(ctx, bolt11)
	if err != nil {
		return nil, fmt.Errorf("could not decode payee invoice: %w", err)
	}
	if decoded.AmountMsat <= 0 {
		return nil, fmt.Errorf("%w: payee invoice must have a fixed amount", ErrInvalidInput)
	}
	if decoded.AmountMsat%1000 != 0 {
		return nil, fmt.Errorf("%w: payee invoice amount must be a whole sat amount", ErrInvalidInput)
	}
	got := decoded.AmountMsat / 1000
	if got != expectedSats {
		return nil, fmt.Errorf("%w: payee invoice amount %d sats does not match expected %d sats", ErrInvalidInput, got, expectedSats)
	}
	if err := validatePayeeInvoiceExpiry(decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

func validatePayeeInvoiceExpiry(decoded *lnbits.DecodedPayment) error {
	if decoded == nil || decoded.Expiry <= 0 {
		return nil
	}
	issuedAt := decoded.Date
	if issuedAt <= 0 {
		issuedAt = decoded.Timestamp
	}
	if issuedAt <= 0 {
		return fmt.Errorf("%w: payee invoice expiry cannot be verified", ErrInvalidInput)
	}
	expiresAt := time.Unix(issuedAt+decoded.Expiry, 0).UTC()
	if !time.Now().Before(expiresAt) {
		return fmt.Errorf("%w: payee invoice has expired", ErrInvalidInput)
	}
	return nil
}

// validatePayeeInvoiceCoversReview guards against a payout invoice that dies
// before the client's review window ends (work_due_at + review_days + one-day
// allowance). Without this, a client approving after the old due-date-bound
// expiry could no longer pay the freelancer.
func validatePayeeInvoiceCoversReview(decoded *lnbits.DecodedPayment, m *Milestone) error {
	required, ok := milestoneInvoiceExpiry(m)
	if !ok || decoded == nil {
		return nil
	}
	if decoded.Expiry <= 0 {
		return nil // no expiry configured: valid indefinitely
	}
	issuedAt := decoded.Date
	if issuedAt <= 0 {
		issuedAt = decoded.Timestamp
	}
	if issuedAt <= 0 {
		return fmt.Errorf("%w: payee invoice expiry cannot be verified", ErrInvalidInput)
	}
	expiresAt := time.Unix(issuedAt+decoded.Expiry, 0).UTC()
	if expiresAt.Before(required) {
		return fmt.Errorf("%w: payee invoice expires %s, before the milestone review window ends %s; generate an invoice valid through %s",
			ErrInvalidInput, expiresAt.Format(time.RFC3339), required.Format(time.RFC3339), required.Format(time.RFC3339))
	}
	return nil
}
