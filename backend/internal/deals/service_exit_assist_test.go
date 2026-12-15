package deals

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Amonochuka/ganji-backend/internal/auth"
	"github.com/Amonochuka/ganji-backend/internal/lnbits"
)

func TestResolveAssistRefundUsesPreimageHashAndUpdatesState(t *testing.T) {
	repo := newFakeDealRepo()
	deal := &Deal{
		ID:           "deal-1",
		FreelancerID: "freelancer-1",
		ClientEmail:  "client@example.com",
		AmountSats:   1000,
		Status:       StatusWorkSubmitted,
	}
	repo.deals[deal.ID] = deal
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	repo.assists["assist-1"] = &OperatorAssist{
		ID:           "assist-1",
		DealID:       deal.ID,
		FreelancerID: deal.FreelancerID,
		Reason:       "client unresponsive",
		Status:       AssistStatusPending,
		CreatedAt:    time.Now().UTC(),
	}

	ln := newMilestoneLN(t)
	var cancelPaymentHash string
	inner := ln.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/payments/cancel" {
			var body lnbits.CancelHoldRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode cancel body: %v", err)
			}
			cancelPaymentHash = body.PaymentHash
			atomic.AddInt32(&ln.cancelCount, 1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"checking_id":"chk-cancel","payment_hash":"` + body.PaymentHash + `"}`))
			return
		}
		inner.ServeHTTP(w, r)
	}))
	defer server.Close()

	service := NewService(repo, lnbits.NewClient(lnbits.Config{URL: server.URL, APIKey: "invoice-key", AdminKey: "admin-key"}))
	if err := service.ResolveAssist(context.Background(), "assist-1", "refund", "operator-1"); err != nil {
		t.Fatalf("expected ResolveAssist refund to succeed, got %v", err)
	}

	if cancelPaymentHash != "hash-ms-1" {
		t.Fatalf("expected CancelHold to receive PreimageHash %q, got %q", "hash-ms-1", cancelPaymentHash)
	}
	if repo.milestones["ms-1"].Status != MilestoneRefunded {
		t.Fatalf("expected milestone refunded, got %s", repo.milestones["ms-1"].Status)
	}
	if repo.deals[deal.ID].Status != StatusRefunded {
		t.Fatalf("expected deal refunded, got %s", repo.deals[deal.ID].Status)
	}
	if repo.deals[deal.ID].ResolvedBy != "operator-1" {
		t.Fatalf("expected deal resolved_by recorded, got %q", repo.deals[deal.ID].ResolvedBy)
	}
	assist, err := repo.GetOperatorAssist(context.Background(), "assist-1")
	if err != nil {
		t.Fatalf("get assist: %v", err)
	}
	if assist.Status != AssistStatusResolved {
		t.Fatalf("expected assist resolved, got %s", assist.Status)
	}
	if assist.ResolvedBy != "operator-1" {
		t.Fatalf("expected assist resolved_by %q, got %q", "operator-1", assist.ResolvedBy)
	}
	if assist.ResolvedAt == nil {
		t.Fatal("expected assist resolved_at to be set")
	}
}

func TestResolveAssistRefundLeavesAssistPendingWhenCancelFails(t *testing.T) {
	repo := newFakeDealRepo()
	deal := &Deal{
		ID:           "deal-1",
		FreelancerID: "freelancer-1",
		ClientEmail:  "client@example.com",
		AmountSats:   1000,
		Status:       StatusDisputed,
	}
	repo.deals[deal.ID] = deal
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneDisputed)
	repo.assists["assist-1"] = &OperatorAssist{
		ID:           "assist-1",
		DealID:       deal.ID,
		FreelancerID: deal.FreelancerID,
		Reason:       "cancel fail test",
		Status:       AssistStatusPending,
		CreatedAt:    time.Now().UTC(),
	}

	ln := newMilestoneLN(t)
	ln.cancelErr = errors.New("cannot cancel")
	ln.holdStatusByID["chk-hold-ms-1"] = "HOLD"
	service, _ := newMilestoneService(t, repo, ln)

	err := service.ResolveAssist(context.Background(), "assist-1", "refund", "operator-1")
	if err == nil {
		t.Fatal("expected ResolveAssist refund to return error when CancelHold fails")
	}
	if repo.milestones["ms-1"].Status != MilestoneDisputed {
		t.Fatalf("expected milestone to stay disputed, got %s", repo.milestones["ms-1"].Status)
	}
	if repo.deals[deal.ID].Status != StatusDisputed {
		t.Fatalf("expected deal to stay disputed, got %s", repo.deals[deal.ID].Status)
	}
	assist, _ := repo.GetOperatorAssist(context.Background(), "assist-1")
	if assist.Status != AssistStatusPending {
		t.Fatalf("expected assist to remain pending on failure, got %s", assist.Status)
	}
	if assist.ResolvedBy != "" || assist.ResolvedAt != nil {
		t.Fatalf("expected assist resolution audit fields unset on failure, got by=%q at=%v", assist.ResolvedBy, assist.ResolvedAt)
	}
}

func TestResolveAssistReleaseSkipsPendingAndSelectsHeldMilestone(t *testing.T) {
	repo := newFakeDealRepo()
	deal := &Deal{
		ID:           "deal-1",
		FreelancerID: "freelancer-1",
		ClientEmail:  "client@example.com",
		AmountSats:   2000,
		Status:       StatusWorkSubmitted,
	}
	repo.deals[deal.ID] = deal
	// M1 is pending with no hold (e.g. unordered/unfunded); M2 is work_submitted with hold.
	repo.milestones["ms-1"] = &Milestone{
		ID:         "ms-1",
		DealID:     deal.ID,
		Title:      "M1",
		AmountSats: 1000,
		Order:      1,
		Status:     MilestonePending,
	}
	repo.milestones["ms-2"] = escrowMilestone(deal.ID, "ms-2", 2, MilestoneWorkSubmitted)
	repo.assists["assist-1"] = &OperatorAssist{
		ID:           "assist-1",
		DealID:       deal.ID,
		FreelancerID: deal.FreelancerID,
		Reason:       "client approved verbally",
		Status:       AssistStatusPending,
		CreatedAt:    time.Now().UTC(),
	}

	ln := newMilestoneLN(t)
	ln.holdStatusByID["chk-hold-ms-2"] = "SETTLED"
	service, _ := newMilestoneService(t, repo, ln)

	if err := service.ResolveAssist(context.Background(), "assist-1", "release", "operator-2"); err != nil {
		t.Fatalf("expected ResolveAssist release to select ms-2 and succeed, got %v", err)
	}
	if repo.milestones["ms-1"].Status != MilestonePending {
		t.Fatalf("expected pending ms-1 untouched, got %s", repo.milestones["ms-1"].Status)
	}
	if repo.milestones["ms-2"].Status != MilestoneReleased {
		t.Fatalf("expected ms-2 released, got %s", repo.milestones["ms-2"].Status)
	}
	if repo.deals[deal.ID].Status != StatusAwaitingPayment {
		t.Fatalf("expected deal status awaiting_payment with pending M1 remaining, got %s", repo.deals[deal.ID].Status)
	}
	assist, _ := repo.GetOperatorAssist(context.Background(), "assist-1")
	if assist.Status != AssistStatusResolved || assist.ResolvedBy != "operator-2" {
		t.Fatalf("expected assist resolved by operator-2, got status=%s by=%q", assist.Status, assist.ResolvedBy)
	}
}

func TestResolveAssistReleaseRejectsWhenOnlyPendingOrAwaitingMilestonesExist(t *testing.T) {
	repo := newFakeDealRepo()
	deal := &Deal{
		ID:           "deal-1",
		FreelancerID: "freelancer-1",
		ClientEmail:  "client@example.com",
		AmountSats:   1000,
		Status:       StatusAwaitingPayment,
	}
	repo.deals[deal.ID] = deal
	repo.milestones["ms-1"] = &Milestone{
		ID:           "ms-1",
		DealID:       deal.ID,
		Title:        "M1",
		AmountSats:   1000,
		Order:        1,
		Status:       MilestoneAwaitingPayment,
		PreimageHash: "hash-ms-1",
		CheckingID:   "chk-hold-ms-1",
	}
	repo.assists["assist-1"] = &OperatorAssist{
		ID:           "assist-1",
		DealID:       deal.ID,
		FreelancerID: deal.FreelancerID,
		Reason:       "release unpaid?",
		Status:       AssistStatusPending,
		CreatedAt:    time.Now().UTC(),
	}

	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)

	err := service.ResolveAssist(context.Background(), "assist-1", "release", "operator-1")
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when no funded milestone exists, got %v", err)
	}
	assist, _ := repo.GetOperatorAssist(context.Background(), "assist-1")
	if assist.Status != AssistStatusPending {
		t.Fatalf("expected assist to remain pending, got %s", assist.Status)
	}
}

func TestResolveAssistRequiresResolvedBy(t *testing.T) {
	repo := newFakeDealRepo()
	service := newTestService(repo)
	err := service.ResolveAssist(context.Background(), "assist-1", "refund", "   ")
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for blank resolvedBy, got %v", err)
	}
}

func TestResolveAssistEndpointPersistsOperatorAndMapsErrors(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := &Deal{
		ID:           "deal-1",
		FreelancerID: "freelancer-1",
		ClientEmail:  "client@example.com",
		AmountSats:   1000,
		Status:       StatusWorkSubmitted,
	}
	repo.deals[deal.ID] = deal
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	repo.assists["assist-1"] = &OperatorAssist{
		ID:           "assist-1",
		DealID:       deal.ID,
		FreelancerID: deal.FreelancerID,
		Reason:       "stuck client",
		Status:       AssistStatusPending,
		CreatedAt:    time.Now().UTC(),
	}

	tokens := auth.NewTokenManager("access-secret", "refresh-secret")
	router := newArbitrationRouter(t, service, tokens)

	req := httptest.NewRequest(http.MethodPost, "/assists/assist-1/resolve", bytes.NewBufferString(`{"resolution":"refund"}`))
	req.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, true))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.Code, resp.Body.String())
	}
	assist, _ := repo.GetOperatorAssist(context.Background(), "assist-1")
	if assist.ResolvedBy != "arbiter@example.com" {
		t.Fatalf("expected arbiter@example.com persisted in resolved_by, got %q", assist.ResolvedBy)
	}

	missingReq := httptest.NewRequest(http.MethodPost, "/assists/does-not-exist/resolve", bytes.NewBufferString(`{"resolution":"refund"}`))
	missingReq.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, true))
	missingReq.Header.Set("Content-Type", "application/json")
	missingResp := httptest.NewRecorder()
	router.ServeHTTP(missingResp, missingReq)
	if missingResp.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing assist, got %d: %s", missingResp.Code, missingResp.Body.String())
	}
}

type fakeAssistNotifier struct {
	assistCalls int
	lastReason  string
	lastDealID  string
}

func (f *fakeAssistNotifier) PaymentLocked(context.Context, *Deal)            {}
func (f *fakeAssistNotifier) DealDisputed(context.Context, *Deal)             {}
func (f *fakeAssistNotifier) DealReleased(context.Context, *Deal)             {}
func (f *fakeAssistNotifier) DealRefunded(context.Context, *Deal)             {}
func (f *fakeAssistNotifier) DealExited(context.Context, *Deal)               {}
func (f *fakeAssistNotifier) MilestoneMoved(context.Context, *Deal, int, int) {}
func (f *fakeAssistNotifier) AssistRequested(_ context.Context, deal *Deal, reason string) {
	f.assistCalls++
	f.lastDealID = deal.ID
	f.lastReason = reason
}

func TestRequestAssistNotifiesDeduplicatesAndAllowsLockedDeals(t *testing.T) {
	repo := newFakeDealRepo()
	deal := &Deal{
		ID:           "deal-1",
		FreelancerID: "freelancer-1",
		ClientEmail:  "client@example.com",
		AmountSats:   1000,
		Status:       StatusLocked,
	}
	repo.deals[deal.ID] = deal
	notifier := &fakeAssistNotifier{}
	service := NewService(repo, nil, WithNotifier(notifier))

	assist, err := service.RequestAssist(context.Background(), deal.ID, "freelancer-1", "  client unresponsive  ")
	if err != nil {
		t.Fatalf("expected RequestAssist on locked deal to succeed, got %v", err)
	}
	if assist.Status != AssistStatusPending || assist.Reason != "client unresponsive" {
		t.Fatalf("unexpected assist: %+v", assist)
	}
	if notifier.assistCalls != 1 || notifier.lastDealID != deal.ID || notifier.lastReason != "client unresponsive" {
		t.Fatalf("expected AssistRequested notification, got %+v", notifier)
	}

	if _, err := service.RequestAssist(context.Background(), deal.ID, "freelancer-1", "duplicate request"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for duplicate pending assist, got %v", err)
	}

	deal.Status = StatusReleased
	if _, err := service.RequestAssist(context.Background(), deal.ID, "freelancer-1", "after release"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput on released deal, got %v", err)
	}
}
