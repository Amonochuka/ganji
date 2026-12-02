package webhook

import (
	"context"
	"errors"
	"testing"

	"github.com/Amonochuka/ganji-backend/internal/deals"
	"github.com/Amonochuka/ganji-backend/internal/lnbits"
)

type fakePaymentChecker struct {
	payment *lnbits.CheckPaymentResponse
	err     error

	lastCheckingID string
}

func (f *fakePaymentChecker) CheckPayment(
	ctx context.Context,
	checkingID string,
) (*lnbits.CheckPaymentResponse, error) {
	f.lastCheckingID = checkingID

	if f.err != nil {
		return nil, f.err
	}

	return f.payment, nil
}

type fakeDealReader struct {
	deal      *deals.Deal
	milestone *deals.Milestone
	err       error

	updatedDealID          string
	updatedStatus          deals.Status
	updatedMilestoneID     string
	updatedMilestoneStatus deals.MilestoneStatus
}

func (f *fakeDealReader) GetMilestoneByCheckingID(
	ctx context.Context,
	checkingID string,
) (*deals.Milestone, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.milestone != nil && f.milestone.CheckingID == checkingID {
		return f.milestone, nil
	}
	return nil, deals.ErrMilestoneNotFound
}

func (f *fakeDealReader) UpdateMilestoneStatusIfCurrent(
	ctx context.Context,
	milestoneID string,
	expected, status deals.MilestoneStatus,
) (bool, error) {
	if f.milestone == nil || f.milestone.ID != milestoneID || f.milestone.Status != expected {
		return false, nil
	}
	f.updatedMilestoneID = milestoneID
	f.updatedMilestoneStatus = status
	f.milestone.Status = status
	return true, nil
}

func (f *fakeDealReader) UpdateDealStatusFromMilestones(
	ctx context.Context,
	dealID string,
) (deals.Status, error) {
	if f.deal != nil && f.deal.ID == dealID && f.milestone != nil && f.milestone.Status == deals.MilestoneInProgress {
		f.deal.Status = deals.StatusLocked
		f.updatedDealID = dealID
		f.updatedStatus = deals.StatusLocked
		return deals.StatusLocked, nil
	}
	return deals.StatusAwaitingPayment, nil
}

func (f *fakeDealReader) GetDealByID(
	ctx context.Context,
	id string,
) (*deals.Deal, error) {
	if f.deal != nil && f.deal.ID == id {
		return f.deal, nil
	}
	return nil, deals.ErrDealNotFound
}

func TestHandlePaymentRequiresAcceptedHoldVerifier(t *testing.T) {
	paymentChecker := &fakePaymentChecker{
		payment: &lnbits.CheckPaymentResponse{
			Paid: true,
		},
	}

	dealReader := &fakeDealReader{
		deal: &deals.Deal{
			ID:         "deal-123",
			Status:     deals.StatusAwaitingPayment,
			AmountSats: 5000,
		},
		milestone: &deals.Milestone{
			ID:           "ms-1",
			DealID:       "deal-123",
			CheckingID:   "checking-123",
			PreimageHash: "hash-1",
			AmountSats:   5000,
			Status:       deals.MilestoneAwaitingPayment,
		},
	}

	service := NewService(dealReader, paymentChecker)

	notification := &PaymentNotification{
		CheckingID: "checking-123",
	}

	err := service.HandlePayment(context.Background(), notification)
	if !errors.Is(err, deals.ErrVerificationUnavailable) {
		t.Fatalf("expected verification unavailable, got %v", err)
	}

	if paymentChecker.lastCheckingID != "checking-123" {
		t.Fatalf(
			"expected checking ID checking-123, got %s",
			paymentChecker.lastCheckingID,
		)
	}

	if dealReader.updatedDealID != "" {
		t.Fatalf("expected no deal update, got %q", dealReader.updatedDealID)
	}
}

func TestHandlePaymentDoesNotLockUnpaidDeal(t *testing.T) {
	paymentChecker := &fakePaymentChecker{
		payment: &lnbits.CheckPaymentResponse{
			Paid: false,
		},
	}

	dealReader := &fakeDealReader{
		deal: &deals.Deal{
			ID:         "deal-123",
			Status:     deals.StatusAwaitingPayment,
			AmountSats: 5000,
		},
		milestone: &deals.Milestone{
			ID:           "ms-1",
			DealID:       "deal-123",
			CheckingID:   "checking-123",
			PreimageHash: "hash-1",
			AmountSats:   5000,
			Status:       deals.MilestoneAwaitingPayment,
		},
	}

	service := NewService(dealReader, paymentChecker)
	service.SetAcceptedHoldChecker(&fakeAcceptedHoldChecker{})

	notification := &PaymentNotification{
		CheckingID: "checking-123",
	}

	err := service.HandlePayment(context.Background(), notification)
	if !errors.Is(err, ErrPaymentFailed) {
		t.Fatalf("expected ErrPaymentFailed, got %v", err)
	}

	if dealReader.updatedDealID != "" {
		t.Fatalf("expected deal not to be updated")
	}
}

func TestHandlePaymentRejectsMissingCheckingID(t *testing.T) {
	paymentChecker := &fakePaymentChecker{
		payment: &lnbits.CheckPaymentResponse{
			Paid: true,
		},
	}

	dealReader := &fakeDealReader{}

	service := NewService(dealReader, paymentChecker)

	err := service.HandlePayment(
		context.Background(),
		&PaymentNotification{},
	)

	if !errors.Is(err, ErrMalformedPayload) {
		t.Fatalf("expected ErrMalformedPayload, got %v", err)
	}
}

func TestHandlePaymentHandlesMissingDeal(t *testing.T) {
	paymentChecker := &fakePaymentChecker{
		payment: &lnbits.CheckPaymentResponse{
			Paid: true,
		},
	}

	dealReader := &fakeDealReader{
		err: deals.ErrMilestoneNotFound,
	}

	service := NewService(dealReader, paymentChecker)

	notification := &PaymentNotification{
		CheckingID: "checking-123",
	}

	err := service.HandlePayment(
		context.Background(),
		notification,
	)

	if !errors.Is(err, ErrDealNotFound) {
		t.Fatalf("expected ErrDealNotFound, got %v", err)
	}
}

func TestHandlePaymentDoesNotUpdateAlreadyLockedDeal(t *testing.T) {
	paymentChecker := &fakePaymentChecker{
		payment: &lnbits.CheckPaymentResponse{
			Paid: true,
		},
	}

	dealReader := &fakeDealReader{
		deal: &deals.Deal{
			ID:     "deal-123",
			Status: deals.StatusLocked,
		},
		milestone: &deals.Milestone{
			ID:         "ms-1",
			DealID:     "deal-123",
			CheckingID: "checking-123",
			Status:     deals.MilestoneInProgress,
		},
	}

	service := NewService(dealReader, paymentChecker)

	notification := &PaymentNotification{
		CheckingID: "checking-123",
	}

	err := service.HandlePayment(
		context.Background(),
		notification,
	)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if dealReader.updatedDealID != "" {
		t.Fatalf("expected already locked deal not to be updated")
	}
}

func TestHandlePaymentReturnsLNbitsError(t *testing.T) {
	expectedErr := errors.New("lnbits unavailable")

	paymentChecker := &fakePaymentChecker{
		err: expectedErr,
	}

	dealReader := &fakeDealReader{
		deal: &deals.Deal{
			ID:     "deal-123",
			Status: deals.StatusAwaitingPayment,
		},
		milestone: &deals.Milestone{
			ID:         "ms-1",
			DealID:     "deal-123",
			CheckingID: "checking-123",
			Status:     deals.MilestoneAwaitingPayment,
		},
	}

	service := NewService(dealReader, paymentChecker)

	err := service.HandlePayment(
		context.Background(),
		&PaymentNotification{
			CheckingID: "checking-123",
		},
	)

	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected wrapped LNbits error, got %v", err)
	}

	if dealReader.updatedDealID != "" {
		t.Fatalf("expected no deal update, got %q", dealReader.updatedDealID)
	}
}

type fakeAcceptedHoldChecker struct {
	accepted    bool
	err         error
	calls       int
	paymentHash string
	amountSats  int64
}

func (f *fakeAcceptedHoldChecker) IsAcceptedHold(_ context.Context, paymentHash string, amountSats int64) (bool, error) {
	f.calls++
	f.paymentHash = paymentHash
	f.amountSats = amountSats
	return f.accepted, f.err
}

func TestHandlePaymentLocksOnlyAcceptedHold(t *testing.T) {
	paymentChecker := &fakePaymentChecker{
		payment: &lnbits.CheckPaymentResponse{Paid: false},
	}
	dealReader := &fakeDealReader{
		deal: &deals.Deal{
			ID:         "deal-123",
			Status:     deals.StatusAwaitingPayment,
			AmountSats: 5000,
		},
		milestone: &deals.Milestone{
			ID:           "ms-1",
			DealID:       "deal-123",
			CheckingID:   "checking-123",
			PreimageHash: "hash-1",
			AmountSats:   5000,
			Status:       deals.MilestoneAwaitingPayment,
		},
	}
	checker := &fakeAcceptedHoldChecker{accepted: true}
	service := NewService(dealReader, paymentChecker)
	service.SetAcceptedHoldChecker(checker)

	err := service.HandlePayment(context.Background(), &PaymentNotification{CheckingID: "checking-123"})
	if err != nil {
		t.Fatalf("expected accepted hold to be confirmed, got %v", err)
	}
	if dealReader.updatedStatus != deals.StatusLocked {
		t.Fatalf("expected deal to lock, got %s", dealReader.updatedStatus)
	}
	if checker.calls != 1 || checker.paymentHash != "hash-1" || checker.amountSats != 5000 {
		t.Fatalf("unexpected checker call: %+v", checker)
	}
}

func TestHandlePaymentRejectsPaidButUnacceptedHold(t *testing.T) {
	paymentChecker := &fakePaymentChecker{
		payment: &lnbits.CheckPaymentResponse{Paid: true},
	}
	dealReader := &fakeDealReader{
		deal: &deals.Deal{
			ID:         "deal-123",
			Status:     deals.StatusAwaitingPayment,
			AmountSats: 5000,
		},
		milestone: &deals.Milestone{
			ID:           "ms-1",
			DealID:       "deal-123",
			CheckingID:   "checking-123",
			PreimageHash: "hash-1",
			AmountSats:   5000,
			Status:       deals.MilestoneAwaitingPayment,
		},
	}
	service := NewService(dealReader, paymentChecker)
	service.SetAcceptedHoldChecker(&fakeAcceptedHoldChecker{})

	err := service.HandlePayment(context.Background(), &PaymentNotification{CheckingID: "checking-123"})
	if !errors.Is(err, ErrPaymentFailed) {
		t.Fatalf("expected unaccepted hold to be rejected, got %v", err)
	}
	if dealReader.updatedDealID != "" {
		t.Fatalf("expected no deal update, got %q", dealReader.updatedDealID)
	}
}

func TestHandlePaymentLocksAcceptedMilestoneHold(t *testing.T) {
	paymentChecker := &fakePaymentChecker{
		payment: &lnbits.CheckPaymentResponse{Paid: false},
	}
	dealReader := &fakeDealReader{
		deal: &deals.Deal{
			ID:         "deal-123",
			Status:     deals.StatusAwaitingPayment,
			AmountSats: 5000,
		},
		milestone: &deals.Milestone{
			ID:           "ms-2",
			DealID:       "deal-123",
			Order:        2,
			AmountSats:   3000,
			PreimageHash: "ms2-hash",
			CheckingID:   "chk-ms-2",
			Status:       deals.MilestoneAwaitingPayment,
		},
	}
	checker := &fakeAcceptedHoldChecker{accepted: true}
	service := NewService(dealReader, paymentChecker)
	service.SetAcceptedHoldChecker(checker)

	if err := service.HandlePayment(context.Background(), &PaymentNotification{CheckingID: "chk-ms-2"}); err != nil {
		t.Fatalf("expected milestone webhook to succeed, got %v", err)
	}
	if checker.paymentHash != "ms2-hash" || checker.amountSats != 3000 {
		t.Fatalf("expected accepted hold check for milestone hash/amount, got %+v", checker)
	}
	if dealReader.updatedMilestoneID != "ms-2" || dealReader.updatedMilestoneStatus != deals.MilestoneInProgress {
		t.Fatalf("expected milestone ms-2 to move to in_progress, got id=%q status=%s", dealReader.updatedMilestoneID, dealReader.updatedMilestoneStatus)
	}
	if dealReader.updatedStatus != deals.StatusLocked {
		t.Fatalf("expected deal status synced to locked, got %s", dealReader.updatedStatus)
	}
}

func TestHandlePaymentRejectsUnacceptedMilestoneHold(t *testing.T) {
	paymentChecker := &fakePaymentChecker{
		payment: &lnbits.CheckPaymentResponse{Paid: true},
	}
	dealReader := &fakeDealReader{
		deal: &deals.Deal{
			ID:         "deal-123",
			Status:     deals.StatusAwaitingPayment,
			AmountSats: 5000,
		},
		milestone: &deals.Milestone{
			ID:           "ms-1",
			DealID:       "deal-123",
			Order:        1,
			AmountSats:   2000,
			PreimageHash: "ms1-hash",
			CheckingID:   "chk-ms-1",
			Status:       deals.MilestoneAwaitingPayment,
		},
	}
	service := NewService(dealReader, paymentChecker)
	service.SetAcceptedHoldChecker(&fakeAcceptedHoldChecker{accepted: false})

	err := service.HandlePayment(context.Background(), &PaymentNotification{CheckingID: "chk-ms-1"})
	if !errors.Is(err, ErrPaymentFailed) {
		t.Fatalf("expected ErrPaymentFailed for unaccepted milestone hold, got %v", err)
	}
	if dealReader.updatedMilestoneID != "" {
		t.Fatalf("expected milestone not updated, got %q", dealReader.updatedMilestoneID)
	}
}
