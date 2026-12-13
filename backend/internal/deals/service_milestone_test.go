package deals

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Amonochuka/ganji-backend/internal/lnbits"
)

// milestoneLnbitsServer builds an httptest LNbits server for milestone
// tests. Handlers are keyed by path; `status` per checking_id is logged
// via `checkStatus` map, payout counting via counters.
type milestoneLN struct {
	t                    *testing.T
	settleCount          int32
	payCount             int32
	cancelCount          int32
	createHoldCount      int32
	lastHoldExpiry       int64
	holdExpiries         []int64
	createHoldErr        error
	payoutStatusByID     map[string]string // payout checking_id -> status
	holdStatusByID       map[string]string // hold checking_id -> status (default HOLD)
	settleAlreadySettled bool              // settle calls always return already-settled error
	payErr               error             // forced PayInvoice error (e.g. refused vs ambiguous)
	cancelErr            error             // forced CancelHold error
	decodeAmountMsat     int64             // default decoded payee amount; 0 means infer from string
	decodeDate           int64
	decodeTimestamp      int64
	decodeExpiry         int64
}

func newMilestoneLN(t *testing.T) *milestoneLN {
	return &milestoneLN{
		t:                t,
		payoutStatusByID: map[string]string{},
		holdStatusByID:   map[string]string{},
	}
}

func (m *milestoneLN) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payments", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		out, _ := body["out"].(bool)
		if !out {
			if m.createHoldErr != nil {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"ok":false,"error_message":"` + m.createHoldErr.Error() + `"}`))
				return
			}
			atomic.AddInt32(&m.createHoldCount, 1)
			w.Header().Set("Content-Type", "application/json")
			expiry := int64(0)
			if v, ok := body["expiry"].(float64); ok {
				expiry = int64(v)
			}
			m.lastHoldExpiry = expiry
			m.holdExpiries = append(m.holdExpiries, expiry)
			_, _ = w.Write(fmt.Appendf(nil, `{"checking_id":"chk-hold-%d","payment_hash":"%s","payment_request":"lnbc-hold","expiry":%d}`, atomic.LoadInt32(&m.createHoldCount), body["payment_hash"].(string), expiry))
			return
		}
		atomic.AddInt32(&m.payCount, 1)
		if m.payErr != nil {
			if errors.Is(m.payErr, lnbits.ErrPayoutRefused) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"ok":false,"error_message":"invoice expired"}`))
			} else {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"ok":false,"error_message":"internal"}`))
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		id := "chk-pay-" + fmt.Sprint(atomic.LoadInt32(&m.payCount))
		if _, ok := m.payoutStatusByID[id]; !ok {
			m.payoutStatusByID[id] = "SETTLED"
		}
		_, _ = w.Write([]byte(`{"checking_id":"` + id + `","payment_request":"lnbc-pay"}`))
	})
	mux.HandleFunc("/api/v1/payments/decode", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bolt11, _ := body["data"].(string)
		amount := m.decodeAmountMsat
		if amount == 0 {
			switch {
			case strings.Contains(bolt11, "5000"):
				amount = 5000000
			case strings.Contains(bolt11, "10000"):
				amount = 10000000
			case strings.Contains(bolt11, "3000"):
				amount = 3000000
			case strings.Contains(bolt11, "2000"):
				amount = 2000000
			case strings.Contains(bolt11, "1000"):
				amount = 1000000
			case strings.Contains(bolt11, "777"):
				amount = 777000
			case strings.Contains(bolt11, "500"):
				amount = 500000
			case strings.Contains(bolt11, "100"):
				amount = 100000
			default:
				amount = 1000
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fmt.Appendf(nil, `{"amount_msat":%d,"payment_hash":"dec","date":%d,"timestamp":%d,"expiry":%d}`, amount, m.decodeDate, m.decodeTimestamp, m.decodeExpiry))
	})
	mux.HandleFunc("/api/v1/payments/settle", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&m.settleCount, 1)
		if m.settleAlreadySettled {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"error_message":"payment already settled"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"checking_id":"chk-settle","payment_hash":"hash"}`))
	})
	mux.HandleFunc("/api/v1/payments/cancel", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&m.cancelCount, 1)
		if m.cancelErr != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"error_message":"cannot cancel"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"checking_id":"chk-cancel","payment_hash":"hash"}`))
	})
	mux.HandleFunc("/api/v1/payments/", func(w http.ResponseWriter, r *http.Request) {
		// /api/v1/payments/{checking_id}
		id := r.URL.Path[len("/api/v1/payments/"):]
		status, ok := m.payoutStatusByID[id]
		if !ok {
			if hs, ok := m.holdStatusByID[id]; ok {
				status = hs
			} else {
				status = "HOLD"
			}
		}
		paid := status != "UNPAID"
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"checking_id":"` + id + `","paid":` + fmt.Sprint(paid) + `,"payment_hash":"hash","details":{"status":"` + status + `"}}`))
	})
	return mux
}

func newMilestoneService(t *testing.T, repo *fakeDealRepo, ln *milestoneLN) (*Service, *httptest.Server) {
	server := httptest.NewServer(ln.handler())
	t.Cleanup(server.Close)
	client := lnbits.NewClient(lnbits.Config{URL: server.URL, APIKey: "invoice-key", AdminKey: "admin-key"})
	return NewService(repo, client), server
}

// escrowMilestone builds a funded submitted milestone for release tests.
func escrowMilestone(dealID, id string, order int, status MilestoneStatus) *Milestone {
	return &Milestone{
		ID:           id,
		DealID:       dealID,
		Title:        fmt.Sprintf("M%d", order),
		AmountSats:   1000,
		Order:        order,
		Status:       status,
		Preimage:     "aa11bb22cc33dd44ee55ff66aa11bb22cc33dd44ee55ff66aa11bb22cc33dd44",
		PreimageHash: "hash-" + id,
		PayeeInvoice: "lnbc1000payee",
		Invoice:      "lnbc-hold",
		CheckingID:   "chk-hold-" + id,
	}
}

func milestoneTestDeal(repo *fakeDealRepo, dealID string) *Deal {
	deal := escrowDeal(repo, dealID, "freelancer-1", "client@example.com")
	deal.Status = StatusWorkSubmitted
	deal.PayeeInvoice = "lnbc1000payee"
	for _, m := range repo.milestones {
		if m.DealID == dealID {
			m.Status = MilestoneWorkSubmitted
		}
	}
	return deal
}

func TestCreateDealWithMilestonesFundsM1Only(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)

	deal := &Deal{
		ID:             "deal-m1",
		FreelancerID:   "freelancer-1",
		ClientEmail:    "client@example.com",
		Title:          "Build a site",
		SourcePlatform: "telegram",
		PayeeInvoice:   "lnbc5000payee",
	}
	repo.deals[deal.ID] = deal
	ms := []MilestoneInput{{Title: "Design", AmountSats: 2000, PayeeInvoice: "lnbc2000payee"}, {Title: "Build", AmountSats: 3000, PayeeInvoice: "lnbc3000payee"}}
	ms[0].DeliveryDays = 5
	ms[1].DeliveryDays = 12
	if err := service.CreateDealWithMilestones(context.Background(), deal, ms); err != nil {
		t.Fatalf("CreateDealWithMilestones: %v", err)
	}
	if deal.AmountSats != 5000 {
		t.Fatalf("expected deal amount derived as 5000, got %d", deal.AmountSats)
	}
	view := service.dealViewWithMilestones(context.Background(), deal)
	if view.Invoice == "" || view.CheckingID == "" || view.PreimageHash == "" {
		t.Fatalf("expected view Invoice/CheckingID/PreimageHash mirrored from M1, got %+v", view)
	}
	if deal.PayeeInvoice != "lnbc2000payee" {
		t.Fatalf("expected deal payee invoice mirrored from M1, got %q", deal.PayeeInvoice)
	}
	mls, err := repo.GetMilestonesByDeal(context.Background(), deal.ID)
	if err != nil || len(mls) != 2 {
		t.Fatalf("expected 2 milestones, got %d err=%v", len(mls), err)
	}
	if mls[0].Order != 1 || mls[0].Status != MilestoneAwaitingPayment || mls[0].CheckingID == "" {
		t.Fatalf("M1 must be funded awaiting_payment, got %+v", mls[0])
	}
	if mls[0].DeliveryDays != 5 || mls[1].DeliveryDays != 12 {
		t.Fatalf("expected per-milestone delivery estimates to persist, got %d and %d", mls[0].DeliveryDays, mls[1].DeliveryDays)
	}
	if mls[1].Status != MilestonePending || mls[1].CheckingID != "" {
		t.Fatalf("M2 must remain unfunded pending, got %+v", mls[1])
	}
	if mls[0].PayeeInvoice != "lnbc2000payee" || mls[1].PayeeInvoice != "lnbc3000payee" {
		t.Fatalf("expected per-milestone payee invoices, got %q and %q", mls[0].PayeeInvoice, mls[1].PayeeInvoice)
	}
	if atomic.LoadInt32(&ln.createHoldCount) != 1 {
		t.Fatalf("expected exactly 1 hold invoice (M1), got %d", atomic.LoadInt32(&ln.createHoldCount))
	}
	if mls[0].ReviewDays != defaultMilestoneReviewDays {
		t.Fatalf("expected M1 review days to default to %d, got %d", defaultMilestoneReviewDays, mls[0].ReviewDays)
	}
	wantExpiry := int64(5+defaultMilestoneReviewDays+1) * 86400
	if ln.lastHoldExpiry != wantExpiry {
		t.Fatalf("expected M1 hold expiry delivery_days + review + allowance (%d), got %d", wantExpiry, ln.lastHoldExpiry)
	}
}

func TestCreateDealWithMilestonesRequiresOnlyM1PayeeInvoiceUpfront(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)

	badDeal := &Deal{
		FreelancerID:   "freelancer-1",
		ClientEmail:    "client@example.com",
		Title:          "Build a site",
		SourcePlatform: "telegram",
		PayeeInvoice:   "lnbc5000payee",
	}
	ms := []MilestoneInput{{Title: "Design", AmountSats: 2000}, {Title: "Build", AmountSats: 3000}}

	err := service.CreateDealWithMilestones(context.Background(), badDeal, ms)
	if !errors.Is(err, ErrInvalidInput) || !strings.Contains(err.Error(), "does not match expected 2000 sats") {
		t.Fatalf("expected M1 amount mismatch error, got %v", err)
	}
	if atomic.LoadInt32(&ln.createHoldCount) != 0 {
		t.Fatalf("expected no hold invoice before invoice validation, got %d", atomic.LoadInt32(&ln.createHoldCount))
	}

	deal := &Deal{
		FreelancerID:   "freelancer-1",
		ClientEmail:    "client@example.com",
		Title:          "Build a site",
		SourcePlatform: "telegram",
		PayeeInvoice:   "lnbc2000payee",
	}
	if err := service.CreateDealWithMilestones(context.Background(), deal, ms); err != nil {
		t.Fatalf("expected deal creation with M1-only payee invoice to succeed, got %v", err)
	}
	mls, err := repo.GetMilestonesByDeal(context.Background(), deal.ID)
	if err != nil || len(mls) != 2 {
		t.Fatalf("expected 2 milestones, got %d err=%v", len(mls), err)
	}
	if mls[0].PayeeInvoice != "lnbc2000payee" {
		t.Fatalf("expected M1 payee invoice set, got %q", mls[0].PayeeInvoice)
	}
	if mls[1].PayeeInvoice != "" {
		t.Fatalf("expected M2 payee invoice empty at deal creation, got %q", mls[1].PayeeInvoice)
	}
}

func TestLaterMilestoneRequiresOwnPayeeInvoiceBeforeSubmitAndRelease(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m1 := escrowMilestone(deal.ID, "ms-1", 1, MilestoneReleased)
	m2 := escrowMilestone(deal.ID, "ms-2", 2, MilestoneInProgress)
	m2.AmountSats = 1000
	m2.PayeeInvoice = ""
	repo.milestones[m1.ID] = m1
	repo.milestones[m2.ID] = m2
	m2ID := m2.ID
	repo.artifacts[deal.ID] = []Artifact{{ID: "art-2", DealID: deal.ID, MilestoneID: &m2ID, Kind: ArtifactSourceCode}}

	if _, err := service.SubmitMilestoneWork(context.Background(), "freelancer-1", deal.ID, m2.ID); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected missing M2 payout invoice error on submit, got %v", err)
	}
	if _, err := service.UpdateMilestonePayeeInvoice(context.Background(), "freelancer-1", deal.ID, m2.ID, "lnbc1000payee"); err != nil {
		t.Fatalf("UpdateMilestonePayeeInvoice: %v", err)
	}
	if repo.milestones[m2.ID].PayeeInvoice != "lnbc1000payee" {
		t.Fatalf("expected M2 payee invoice updated, got %q", repo.milestones[m2.ID].PayeeInvoice)
	}
	if _, err := service.SubmitMilestoneWork(context.Background(), "freelancer-1", deal.ID, m2.ID); err != nil {
		t.Fatalf("expected M2 submit to succeed after setting payout invoice, got %v", err)
	}
}

func TestFundMilestoneUsesPerMilestoneExpiry(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)

	deal := &Deal{ID: "deal-exp", FreelancerID: "f1", ClientEmail: "c@example.com", Title: "Job", SourcePlatform: "x", PayeeInvoice: "lnbc1000payee"}
	repo.deals[deal.ID] = deal
	if err := service.CreateDealWithMilestones(context.Background(), deal, []MilestoneInput{{Title: "M1", AmountSats: 1000, DeliveryDays: 3}, {Title: "M2", AmountSats: 1000, DeliveryDays: 50}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	mls, _ := repo.GetMilestonesByDeal(context.Background(), deal.ID)
	if err := service.FundMilestone(context.Background(), deal, &mls[1]); err != nil {
		t.Fatalf("fund M2: %v", err)
	}
	wantExpiry := int64(50+defaultMilestoneReviewDays+1) * 86400
	if len(ln.holdExpiries) < 2 || ln.holdExpiries[1] != wantExpiry {
		t.Fatalf("expected M2 hold expiry %d (50 days + review + allowance), got %v", wantExpiry, ln.holdExpiries)
	}
}

func TestWorkDatesDriveMilestoneScheduleAndHoldExpiry(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)

	start := time.Now().UTC().AddDate(0, 0, 1).Truncate(24 * time.Hour)
	due := start.AddDate(0, 0, 4).Add(23*time.Hour + 59*time.Minute + 59*time.Second)
	deal := &Deal{ID: "deal-dates", FreelancerID: "f1", ClientEmail: "c@example.com", Title: "Job", SourcePlatform: "x", PayeeInvoice: "lnbc1000payee"}
	repo.deals[deal.ID] = deal
	in := MilestoneInput{Title: "M1", AmountSats: 1000, DeliveryDays: 999, WorkStartAt: &start, WorkDueAt: &due}
	before := time.Now().UTC()
	if err := service.CreateDealWithMilestones(context.Background(), deal, []MilestoneInput{in}); err != nil {
		t.Fatalf("create: %v", err)
	}
	mls, _ := repo.GetMilestonesByDeal(context.Background(), deal.ID)
	if !mls[0].WorkStartAt.Valid || !mls[0].WorkDueAt.Valid {
		t.Fatalf("expected work dates to persist, got %+v", mls[0])
	}
	if mls[0].DeliveryDays != 5 {
		t.Fatalf("expected 5 delivery days from work dates, got %d", mls[0].DeliveryDays)
	}
	// Hold expiry must be due date + review window + one-day allowance, not
	// the due date itself, so the client still has time to review.
	want := int64(due.Add((defaultMilestoneReviewDays + 1) * 24 * time.Hour).Sub(before).Seconds())
	if ln.lastHoldExpiry < want-10 || ln.lastHoldExpiry > want+10 {
		t.Fatalf("expected hold expiry near due date + review + allowance (%d), got %d", want, ln.lastHoldExpiry)
	}
}

func TestMilestoneHoldExpiryPrefersExplicitDueDate(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	due := now.Add(72 * time.Hour)
	m := Milestone{DeliveryDays: 999, WorkDueAt: sql.NullTime{Time: due, Valid: true}}
	got, err := milestoneHoldExpirySeconds(&m, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("milestoneHoldExpirySeconds: %v", err)
	}
	want := int64(due.Add((defaultMilestoneReviewDays + 1) * 24 * time.Hour).Sub(now.Add(time.Hour)) / time.Second)
	if got != want {
		t.Fatalf("expected expiry until explicit due date + review + allowance (%d), got %d", want, got)
	}
}

func TestMilestoneHoldExpiryHonorsExplicitReviewWindow(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	due := now.Add(72 * time.Hour)
	m := Milestone{
		DeliveryDays: 999,
		ReviewDays:   8,
		WorkDueAt:    sql.NullTime{Time: due, Valid: true},
	}
	got, err := milestoneHoldExpirySeconds(&m, now)
	if err != nil {
		t.Fatalf("milestoneHoldExpirySeconds: %v", err)
	}
	// due (72h) + review (8d) + allowance (1d)
	want := int64((72*time.Hour + 9*24*time.Hour) / time.Second)
	if got != want {
		t.Fatalf("expected expiry due + 8 review days + 1 allowance day (%d), got %d", want, got)
	}
}

func TestCreateDealWithMilestonesDoesNotPersistOnHoldFailure(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	ln.createHoldErr = errors.New("lnbits down")
	service, _ := newMilestoneService(t, repo, ln)

	deal := &Deal{
		FreelancerID:   "freelancer-1",
		ClientEmail:    "client@example.com",
		Title:          "Build a site",
		SourcePlatform: "telegram",
		PayeeInvoice:   "lnbc5000payee",
	}
	ms := []MilestoneInput{{Title: "Design", AmountSats: 2000}, {Title: "Build", AmountSats: 3000}}

	if err := service.CreateDealWithMilestones(context.Background(), deal, ms); err == nil {
		t.Fatal("expected create deal to fail when the first milestone hold invoice creation fails")
	}
	if len(repo.deals) != 0 {
		t.Fatalf("expected no stored deal after funding failure, got %d", len(repo.deals))
	}
	if len(repo.milestones) != 0 {
		t.Fatalf("expected no stored milestones after funding failure, got %d", len(repo.milestones))
	}
}

func TestCreateDealWithMilestonesCancelsFirstHoldOnDBFailure(t *testing.T) {
	repo := newFakeDealRepo()
	repo.createErr = errors.New("db down")
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)

	deal := &Deal{
		FreelancerID:   "freelancer-1",
		ClientEmail:    "client@example.com",
		Title:          "Build a site",
		SourcePlatform: "telegram",
		PayeeInvoice:   "lnbc5000payee",
	}
	ms := []MilestoneInput{{Title: "Design", AmountSats: 2000, PayeeInvoice: "lnbc2000payee"}, {Title: "Build", AmountSats: 3000, PayeeInvoice: "lnbc3000payee"}}

	if err := service.CreateDealWithMilestones(context.Background(), deal, ms); err == nil {
		t.Fatal("expected create deal to fail when the DB insert fails after the first hold is created")
	}
	if len(repo.deals) != 0 {
		t.Fatalf("expected no stored deal after db failure, got %d", len(repo.deals))
	}
	if len(repo.milestones) != 0 {
		t.Fatalf("expected no stored milestones after db failure, got %d", len(repo.milestones))
	}
	if atomic.LoadInt32(&ln.cancelCount) != 1 {
		t.Fatalf("expected first hold to be cancelled on db failure, got %d cancel calls", atomic.LoadInt32(&ln.cancelCount))
	}
}

func TestCreateMilestoneValidation(t *testing.T) {
	repo := newFakeDealRepo()
	milestoneTestDeal(repo, "deal-v")
	service := newTestService(repo)
	if _, err := service.CreateMilestone(context.Background(), "deal-v", "", 1000, 1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input for empty title, got %v", err)
	}
	if _, err := service.CreateMilestone(context.Background(), "deal-v", "X", 0, 1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input for zero amount, got %v", err)
	}
	if _, err := service.CreateMilestone(context.Background(), "deal-v", "X", 1000, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input for order 0, got %v", err)
	}
	if _, err := service.CreateMilestone(context.Background(), "deal-v", "X", 1000, 1, 3651); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input for delivery estimate above 3650 days, got %v", err)
	}
	m, err := service.CreateMilestone(context.Background(), "deal-v", "Legal", 1000, 1)
	if err != nil || m.Status != MilestonePending || m.DeliveryDays != 7 {
		t.Fatalf("expected pending milestone, got %+v err=%v", m, err)
	}
	if repo.deals["deal-v"].AmountSats != 6000 {
		t.Fatalf("expected deal amount synced to 6000 after adding milestone, got %d", repo.deals["deal-v"].AmountSats)
	}
	repo.deals["deal-v"].Status = StatusReleased
	if _, err := service.CreateMilestone(context.Background(), "deal-v", "Late", 500, 2); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition adding milestone to released deal, got %v", err)
	}
}

func TestMilestoneViewCalculatesDueDateFromFunding(t *testing.T) {
	fundedAt := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	view := milestoneViewFrom(Milestone{
		DeliveryDays: 7,
		FundedAt:     sql.NullTime{Time: fundedAt, Valid: true},
	})
	if view.DueAt == nil || *view.DueAt != "2026-11-29T10:00:00Z" {
		t.Fatalf("expected due date seven days after funding, got %v", view.DueAt)
	}
}

// --- ReleaseMilestone ---

func TestReleaseMilestoneHappyPathSettlesAndPays(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	repo.milestones[m.ID] = m
	ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

	rm, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if err != nil {
		t.Fatalf("ReleaseMilestone: %v", err)
	}
	if rm.Status != MilestoneReleased {
		t.Fatalf("expected released, got %s", rm.Status)
	}
	if atomic.LoadInt32(&ln.payCount) != 1 || atomic.LoadInt32(&ln.settleCount) != 1 {
		t.Fatalf("expected 1 settle + 1 payout, got settle=%d pay=%d", atomic.LoadInt32(&ln.settleCount), atomic.LoadInt32(&ln.payCount))
	}
	if rm.PayoutCheckingID == "" {
		t.Fatal("expected payout checking id recorded")
	}
	if rm.PayoutPaymentHash != "dec" || repo.milestones[m.ID].PayoutPaymentHash != "dec" {
		t.Fatalf("expected decoded payout payment hash to be persisted, got result=%q stored=%q", rm.PayoutPaymentHash, repo.milestones[m.ID].PayoutPaymentHash)
	}
}

func TestReleaseMilestoneDoubleCallIsIdempotent(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

	first, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if err != nil {
		t.Fatalf("first release: %v", err)
	}
	second, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if err != nil {
		t.Fatalf("second release must be idempotent, got %v", err)
	}
	if second.Status != MilestoneReleased || first.PayoutCheckingID != second.PayoutCheckingID {
		t.Fatalf("expected same released milestone, got %+v vs %+v", first, second)
	}
	if atomic.LoadInt32(&ln.payCount) != 1 {
		t.Fatalf("expected exactly 1 payout, got %d", atomic.LoadInt32(&ln.payCount))
	}
}

func TestReleaseMilestoneConfirmedPayoutDoesNotRepay(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	repo.milestones[m.ID] = m
	ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"
	// Simulate a previous attempt that already paid:
	first, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if err != nil {
		t.Fatalf("first release: %v", err)
	}
	// The recorded payout now reports confirmed paid; a retry must not re-pay.
	// ReleaseMilestone short-circuits on released, so rewind the status to
	// work_submitted while keeping payout tracking to hit the confirmed path.
	stored := repo.milestones["ms-1"]
	stored.Status = MilestoneWorkSubmitted
	stored.PayoutCheckingID = first.PayoutCheckingID
	ln.payoutStatusByID[first.PayoutCheckingID] = "COMPLETE"
	payBefore := atomic.LoadInt32(&ln.payCount)
	_, err = service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if err != nil {
		t.Fatalf("confirmed retry must release without error, got %v", err)
	}
	if atomic.LoadInt32(&ln.payCount) != payBefore {
		t.Fatal("confirmed payout must not re-pay")
	}
}

func TestReleaseMilestoneFailedPayoutSettledHoldRetries(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	m0 := repo.milestones["ms-1"]
	m0.PayoutCheckingID = "chk-old-failed"
	m0.PayoutAttemptedAt.Valid = true
	m0.PayoutAttemptedAt.Time = m0.CreatedAt
	ln.payoutStatusByID["chk-old-failed"] = "FAILED"
	ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

	rm, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if err != nil {
		t.Fatalf("settled-hold failed-payout retry must succeed, got %v", err)
	}
	if rm.Status != MilestoneReleased || rm.PayoutCheckingID != "chk-pay-1" {
		t.Fatalf("expected released with fresh payout id, got %+v", rm)
	}
	if atomic.LoadInt32(&ln.payCount) != 1 {
		t.Fatalf("expected 1 fresh payout, got %d", atomic.LoadInt32(&ln.payCount))
	}
}

func TestReleaseMilestoneFailedPayoutUnsettledHoldFails(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	m0 := repo.milestones["ms-1"]
	m0.PayoutCheckingID = "chk-old-failed"
	m0.PayoutAttemptedAt.Valid = true
	m0.PayoutAttemptedAt.Time = m0.CreatedAt
	ln.payoutStatusByID["chk-old-failed"] = "FAILED"
	ln.holdStatusByID["chk-hold-ms-1"] = "ACCEPTED"

	_, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if !errors.Is(err, ErrPayoutFailed) {
		t.Fatalf("expected ErrPayoutFailed, got %v", err)
	}
	if repo.milestones["ms-1"].Status == MilestoneReleased {
		t.Fatal("failed payout must never mark released")
	}
	if atomic.LoadInt32(&ln.payCount) != 0 {
		t.Fatal("must not send fresh payout when hold not settled")
	}
}

func TestReleaseMilestoneFailsWhenFreshPayoutFails(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"
	ln.payoutStatusByID["chk-pay-1"] = "FAILED"

	_, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if !errors.Is(err, ErrPayoutFailed) {
		t.Fatalf("expected ErrPayoutFailed, got %v", err)
	}
	if repo.milestones["ms-1"].Status == MilestoneReleased {
		t.Fatal("a failed payout must never mark the milestone released")
	}
	if !repo.milestones["ms-1"].PayoutAttemptedAt.Valid {
		t.Fatal("failed payout on settled hold must keep attempt marker for reconciliation")
	}
}

func TestReleaseMilestoneAmbiguousPayoutBlocks(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	m0 := repo.milestones["ms-1"]
	m0.PayoutCheckingID = "chk-ambiguous"
	m0.PayoutAttemptedAt.Valid = true
	m0.PayoutAttemptedAt.Time = m0.CreatedAt
	ln.payoutStatusByID["chk-ambiguous"] = "PENDING"
	_, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if !errors.Is(err, ErrPayoutInFlight) {
		t.Fatalf("expected ErrPayoutInFlight, got %v", err)
	}
	if atomic.LoadInt32(&ln.payCount) != 0 {
		t.Fatal("ambiguous payout must never auto-resend")
	}
}

func TestReleaseMilestoneCrashWindowBlocks(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	repo.milestones["ms-1"].PayoutAttemptedAt.Valid = true // attempt recorded, no ID — crash window
	ln.holdStatusByID["chk-hold-ms-1"] = "ACCEPTED"
	_, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if !errors.Is(err, ErrPayoutInFlight) {
		t.Fatalf("expected ErrPayoutInFlight on crash window, got %v", err)
	}
}

func TestReleaseMilestoneCrashWindowSettledHoldRetriesPayout(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	repo.milestones["ms-1"].PayoutAttemptedAt.Valid = true
	ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

	rm, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if err != nil {
		t.Fatalf("settled crash-window retry must pay out, got %v", err)
	}
	if rm.Status != MilestoneReleased || rm.PayoutCheckingID != "chk-pay-1" {
		t.Fatalf("expected released with payout, got %+v", rm)
	}
	if atomic.LoadInt32(&ln.payCount) != 1 {
		t.Fatalf("expected 1 payout, got %d", atomic.LoadInt32(&ln.payCount))
	}
}

func TestReleaseMilestoneRefusedPayoutAfterSettledHoldKeepsTracking(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	ln.payErr = lnbits.ErrPayoutRefused
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"
	_, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if !errors.Is(err, ErrPayoutFailed) {
		t.Fatalf("expected ErrPayoutFailed, got %v", err)
	}
	if !repo.milestones["ms-1"].PayoutAttemptedAt.Valid {
		t.Fatal("refused payout after settled hold must keep attempt marker")
	}
	if repo.milestones["ms-1"].Status == MilestoneReleased {
		t.Fatal("refused payout must never mark released")
	}
}

func TestReleaseMilestoneNoEscrowFailsFundFirst(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	m.Preimage = ""
	m.PreimageHash = ""
	m.CheckingID = ""
	m.PayeeInvoice = ""
	repo.milestones[m.ID] = m
	_, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if err == nil || !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected fund-it-first invalid input, got %v", err)
	}
	if repo.milestones["ms-1"].Status == MilestoneReleased {
		t.Fatal("no-escrow milestone must never be marked released")
	}
	if atomic.LoadInt32(&ln.payCount) != 0 || atomic.LoadInt32(&ln.settleCount) != 0 {
		t.Fatal("no-escrow release must not move money")
	}
}

func TestReleaseMilestoneAlreadySettledCountsAsSuccess(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	ln.settleAlreadySettled = true
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"
	rm, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if err != nil {
		t.Fatalf("already-settled must count as success, got %v", err)
	}
	if rm.Status != MilestoneReleased {
		t.Fatalf("expected released, got %s", rm.Status)
	}
}

func TestReleaseMilestoneDisputedDuringReleaseAborts(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"
	// Another actor disputes during Phase 2 (simulated via the fake's
	// race hook firing on Phase 3 re-lock).
	repo.milestoneRaceMoveTo = MilestoneDisputed
	_, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected invalid transition when disputed mid-release, got %v", err)
	}
	// Network legs did run (money may have moved), but the milestone must
	// not be recorded as released by this attempt.
	if repo.milestones["ms-1"].Status == MilestoneReleased {
		t.Fatal("disputed-during-release must not record released")
	}
}

func TestReleaseMilestoneInvalidStatusRefused(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestonePending)
	_, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
	if !errors.Is(err, ErrInvalidTransition) && err == nil {
		t.Fatalf("expected invalid transition from pending, got %v", err)
	}
	if err == nil {
		t.Fatal("pending milestone must not be releasable")
	}
}

// --- ResolveMilestone ---

func TestResolveMilestoneReleaseDoesNotFundNextMilestone(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneDisputed)
	repo.milestones["ms-2"] = escrowMilestone(deal.ID, "ms-2", 2, MilestonePending)
	repo.milestones["ms-2"].CheckingID = ""
	repo.milestones["ms-2"].PreimageHash = ""
	repo.milestones["ms-2"].Preimage = ""
	repo.milestones["ms-2"].Invoice = ""
	ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

	rm, err := service.ResolveMilestone(context.Background(), "op@example.com", deal.ID, "ms-1", DisputeResolutionRelease)
	if err != nil {
		t.Fatalf("resolve release: %v", err)
	}
	if rm.Status != MilestoneReleased {
		t.Fatalf("expected released, got %s", rm.Status)
	}
	m2 := repo.milestones["ms-2"]
	if m2.CheckingID != "" || m2.Status != MilestonePending {
		t.Fatalf("next milestone must remain pending until explicitly funded, got %+v", m2)
	}
}

func TestResolveMilestoneRefundIsIdempotentWhenHoldGone(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	ln.cancelErr = errors.New("cancel refused")
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneDisputed)
	// Hold already gone on the network: cancel refuses but status proves it.
	ln.holdStatusByID["chk-hold-ms-1"] = "CANCELLED"

	rm, err := service.ResolveMilestone(context.Background(), "op@example.com", deal.ID, "ms-1", DisputeResolutionRefund)
	if err != nil {
		t.Fatalf("refund of already-gone hold must count as success, got %v", err)
	}
	if rm.Status != MilestoneRefunded {
		t.Fatalf("expected refunded, got %s", rm.Status)
	}
}

func TestResolveMilestoneRefundStaysDisputedWhenHoldStillHeld(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	ln.cancelErr = errors.New("cancel refused")
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneDisputed)
	ln.holdStatusByID["chk-hold-ms-1"] = "HOLD" // still committed
	_, err := service.ResolveMilestone(context.Background(), "op@example.com", deal.ID, "ms-1", DisputeResolutionRefund)
	if err == nil {
		t.Fatal("expected error when hold is still held")
	}
	if repo.milestones["ms-1"].Status != MilestoneDisputed {
		t.Fatalf("still-held refund must keep disputed, got %s", repo.milestones["ms-1"].Status)
	}
}

func TestResolveMilestoneWithoutEscrowFailsFundFirst(t *testing.T) {
	repo := newFakeDealRepo()
	service := newTestService(repo)
	deal := milestoneTestDeal(repo, "deal-1")
	m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneDisputed)
	m.PreimageHash = ""
	m.CheckingID = ""
	repo.milestones[m.ID] = m
	_, err := service.ResolveMilestone(context.Background(), "op@example.com", deal.ID, "ms-1", DisputeResolutionRelease)
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected fund-first invalid input, got %v", err)
	}
}

// --- Exit money rules ---

func TestExitPreSubmissionRefundsAndPostSubmissionDisputes(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneInProgress)
	repo.milestones["ms-2"] = escrowMilestone(deal.ID, "ms-2", 2, MilestoneWorkSubmitted)
	ln.holdStatusByID["chk-hold-ms-1"] = "HOLD"

	if err := service.ExitDeal(context.Background(), deal.ID); err != nil {
		t.Fatalf("ExitDeal: %v", err)
	}
	if got := repo.milestones["ms-1"].Status; got != MilestoneRefunded {
		t.Fatalf("pre-submission milestone must be refunded, got %s", got)
	}
	if got := repo.milestones["ms-2"].Status; got != MilestoneDisputed {
		t.Fatalf("post-submission milestone must be disputed (hold stays), got %s", got)
	}
	if atomic.LoadInt32(&ln.payCount) != 0 {
		t.Fatal("exit must never pay the freelancer")
	}
	if repo.deals[deal.ID].Status != StatusDisputed || repo.deals[deal.ID].DisputeReason == "" {
		t.Fatalf("expected deal disputed with reason, got status=%s reason=%q", repo.deals[deal.ID].Status, repo.deals[deal.ID].DisputeReason)
	}
}

func TestExitDealReturnsErrorWhenAllMilestonesTerminal(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.Status = StatusReleased
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneReleased)
	repo.milestones["ms-2"] = escrowMilestone(deal.ID, "ms-2", 2, MilestoneRefunded)

	err := service.ExitDeal(context.Background(), deal.ID)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition on terminal deal exit, got %v", err)
	}
}

func TestExitDealReturnsErrorWhenAllNonTerminalDisputed(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.Status = StatusDisputed
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneReleased)
	repo.milestones["ms-2"] = escrowMilestone(deal.ID, "ms-2", 2, MilestoneDisputed)

	err := service.ExitDeal(context.Background(), deal.ID)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition when all non-terminal milestones are disputed, got %v", err)
	}
}

func TestExitDealBlockedWhenPostSubmissionPayoutInProgress(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	m.PayoutAttemptedAt = sql.NullTime{Time: time.Now(), Valid: true}
	repo.milestones["ms-1"] = m

	err := service.ExitDeal(context.Background(), deal.ID)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition when payout attempted on submitted milestone, got %v", err)
	}
	if repo.milestones["ms-1"].Status != MilestoneWorkSubmitted {
		t.Fatalf("milestone must stay work_submitted, got %s", repo.milestones["ms-1"].Status)
	}
}

// --- Public reject / accept-next / share-token auth ---

func TestPublicRejectMovesToDisputedWithoutRefund(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.ShareToken = "good-token"
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)

	if _, err := service.PublicRejectMilestone(context.Background(), "good-token", "ms-1", "bad work"); err != nil {
		t.Fatalf("PublicRejectMilestone: %v", err)
	}
	if got := repo.milestones["ms-1"].Status; got != MilestoneDisputed {
		t.Fatalf("rejected milestone must be disputed (hold stays), got %s", got)
	}
	if atomic.LoadInt32(&ln.cancelCount) != 0 || atomic.LoadInt32(&ln.payCount) != 0 {
		t.Fatal("reject must not move money")
	}
}

func TestPublicRejectMilestoneBlockedWhenPayoutAttemptedOrInFlight(t *testing.T) {
	for _, tc := range []struct {
		name             string
		payoutCheckingID string
	}{
		{name: "payout attempted", payoutCheckingID: ""},
		{name: "payout checking recorded", payoutCheckingID: "out-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeDealRepo()
			ln := newMilestoneLN(t)
			service, _ := newMilestoneService(t, repo, ln)
			deal := milestoneTestDeal(repo, "deal-1")
			deal.ShareToken = "good-token"
			m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
			m.PayoutAttemptedAt = sql.NullTime{Time: time.Now(), Valid: true}
			m.PayoutCheckingID = tc.payoutCheckingID
			repo.milestones["ms-1"] = m

			_, err := service.PublicRejectMilestone(context.Background(), "good-token", "ms-1", "too late")
			if !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf("expected ErrInvalidTransition, got %v", err)
			}
			if got := repo.milestones["ms-1"].Status; got != MilestoneWorkSubmitted {
				t.Fatalf("milestone status must stay work_submitted, got %s", got)
			}
		})
	}
}

func TestPublicRejectMilestoneSyncsDriftedDealStatusAndReason(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.ShareToken = "good-token"
	// Simulate drifted deal status (e.g. out-of-order funding or concurrent update)
	deal.Status = StatusAwaitingPayment
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)

	// Force UpdateDisputeIfCurrent to reject if it were still called with stale deal.Status.
	repo.raceMoveTo = StatusLocked

	pub, err := service.PublicRejectMilestone(context.Background(), "good-token", "ms-1", "missing tests")
	if err != nil {
		t.Fatalf("PublicRejectMilestone: %v", err)
	}
	if pub.Status != StatusDisputed {
		t.Fatalf("expected public status disputed, got %s", pub.Status)
	}
	if repo.deals[deal.ID].Status != StatusDisputed {
		t.Fatalf("expected deal row status synced to disputed, got %s", repo.deals[deal.ID].Status)
	}
	if repo.deals[deal.ID].DisputeReason != "missing tests" {
		t.Fatalf("expected dispute_reason recorded, got %q", repo.deals[deal.ID].DisputeReason)
	}
	if !repo.deals[deal.ID].DisputedAt.Valid {
		t.Fatal("expected disputed_at set")
	}
}

func TestPublicAcceptNextDisputedBlocked(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.ShareToken = "good-token"
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneDisputed)

	_, err := service.PublicAcceptNextMilestone(context.Background(), "good-token", "ms-1")
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected invalid transition for disputed accept-next, got %v", err)
	}
}

func TestPublicAcceptNextInProgressBlocked(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.ShareToken = "good-token"
	for id := range repo.milestones {
		delete(repo.milestones, id)
	}
	m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneInProgress)
	repo.milestones[m.ID] = m

	_, err := service.PublicAcceptNextMilestone(context.Background(), "good-token", m.ID)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected invalid transition for in-progress accept-next, got %v", err)
	}
	if atomic.LoadInt32(&ln.settleCount) != 0 || atomic.LoadInt32(&ln.payCount) != 0 {
		t.Fatal("premature accept-next must not move money")
	}
}

func TestPublicAcceptNextMilestoneReleasesSoloWithoutFundingNext(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.ShareToken = "good-token"
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m1 := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	m2 := escrowMilestone(deal.ID, "ms-2", 2, MilestonePending)
	m2.CheckingID = ""
	m2.Invoice = ""
	m2.Preimage = ""
	m2.PreimageHash = ""
	repo.milestones[m1.ID] = m1
	repo.milestones[m2.ID] = m2

	pub, err := service.PublicAcceptNextMilestone(context.Background(), "good-token", "ms-1")
	if err != nil {
		t.Fatalf("PublicAcceptNextMilestone: %v", err)
	}
	if repo.milestones["ms-1"].Status != MilestoneReleased {
		t.Fatalf("expected ms-1 released, got %s", repo.milestones["ms-1"].Status)
	}
	if repo.milestones["ms-2"].Status != MilestonePending || repo.milestones["ms-2"].CheckingID != "" {
		t.Fatalf("expected ms-2 to remain pending without hold, got %+v", repo.milestones["ms-2"])
	}
	if atomic.LoadInt32(&ln.createHoldCount) != 0 {
		t.Fatalf("expected 0 new hold invoices when approving ms-1, got %d", atomic.LoadInt32(&ln.createHoldCount))
	}
	if pub.Invoice != "" {
		t.Fatalf("expected no stale invoice on public deal while ms-2 is pending, got %q", pub.Invoice)
	}
}

func TestPublicAcceptNextAllowsIndependentMilestoneApproval(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.ShareToken = "good-token"
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m1 := escrowMilestone(deal.ID, "ms-1", 1, MilestonePending)
	m1.CheckingID = ""
	m1.Invoice = ""
	m1.Preimage = ""
	m1.PreimageHash = ""
	m2 := escrowMilestone(deal.ID, "ms-2", 2, MilestoneWorkSubmitted)
	repo.milestones[m1.ID] = m1
	repo.milestones[m2.ID] = m2

	if _, err := service.PublicAcceptNextMilestone(context.Background(), "good-token", "ms-2"); err != nil {
		t.Fatalf("independent approval of ms-2 failed: %v", err)
	}
	if repo.milestones["ms-2"].Status != MilestoneReleased {
		t.Fatalf("expected ms-2 released, got %s", repo.milestones["ms-2"].Status)
	}
	if repo.milestones["ms-1"].Status != MilestonePending {
		t.Fatalf("expected ms-1 untouched pending, got %s", repo.milestones["ms-1"].Status)
	}
	if atomic.LoadInt32(&ln.settleCount) != 1 || atomic.LoadInt32(&ln.payCount) != 1 {
		t.Fatalf("expected exactly one settle+pay for ms-2, got settle=%d pay=%d", atomic.LoadInt32(&ln.settleCount), atomic.LoadInt32(&ln.payCount))
	}
}

func TestPrepareMilestoneFundingPreparesSoloMilestone(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.ShareToken = "good-token"
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m1 := escrowMilestone(deal.ID, "ms-1", 1, MilestoneReleased)
	m2 := escrowMilestone(deal.ID, "ms-2", 2, MilestonePending)
	m2.CheckingID = ""
	m2.Invoice = ""
	m2.Preimage = ""
	m2.PreimageHash = ""
	repo.milestones[m1.ID] = m1
	repo.milestones[m2.ID] = m2

	pub, err := service.PrepareMilestoneFunding(context.Background(), "good-token", "ms-2")
	if err != nil {
		t.Fatalf("PrepareMilestoneFunding: %v", err)
	}
	if repo.milestones["ms-2"].Status != MilestoneAwaitingPayment || repo.milestones["ms-2"].Invoice == "" {
		t.Fatalf("expected ms-2 awaiting_payment with invoice, got %+v", repo.milestones["ms-2"])
	}
	if pub.Invoice != repo.milestones["ms-2"].Invoice {
		t.Fatalf("expected public deal invoice %q, got %q", repo.milestones["ms-2"].Invoice, pub.Invoice)
	}
}

func TestPrepareMilestoneFundingRejectsOutOfOrder(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.ShareToken = "good-token"
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m1 := escrowMilestone(deal.ID, "ms-1", 1, MilestonePending)
	m2 := escrowMilestone(deal.ID, "ms-2", 2, MilestonePending)
	repo.milestones[m1.ID] = m1
	repo.milestones[m2.ID] = m2

	// Preparing ms-2 while ms-1 is still pending must be rejected.
	_, err := service.PrepareMilestoneFunding(context.Background(), "good-token", "ms-2")
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition when preparing out of order, got %v", err)
	}

	// Once ms-1 is terminal (released), preparing ms-2 succeeds.
	m1.Status = MilestoneReleased
	pub, err := service.PrepareMilestoneFunding(context.Background(), "good-token", "ms-2")
	if err != nil {
		t.Fatalf("unexpected error preparing ms-2 after ms-1 released: %v", err)
	}
	if repo.milestones["ms-2"].Status != MilestoneAwaitingPayment {
		t.Fatalf("expected ms-2 awaiting_payment, got %s", repo.milestones["ms-2"].Status)
	}
	if pub.Invoice == "" {
		t.Fatalf("expected invoice in public deal")
	}
}

func TestFundDealRejectsOutOfOrderMilestone(t *testing.T) {
	allowLocalWalletURLsForTest(t)
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	service.acceptedHolds = &fakeAcceptedHoldChecker{accepted: true}
	deal := milestoneTestDeal(repo, "deal-1")
	deal.ShareToken = "good-token"
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m1 := escrowMilestone(deal.ID, "ms-1", 1, MilestonePending)
	m2 := escrowMilestone(deal.ID, "ms-2", 2, MilestonePending)
	repo.milestones[m1.ID] = m1
	repo.milestones[m2.ID] = m2

	wallet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"checking_id":"wallet-chk"}`))
	}))
	defer wallet.Close()

	// Funding ms-2 directly while ms-1 is pending must fail.
	_, err := service.FundDeal(context.Background(), "good-token", "ms-2", wallet.URL, "admin-key")
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition funding out-of-order, got %v", err)
	}

	// Funding without milestoneID when ms-1 is in_progress must not fund ms-2.
	m1.Status = MilestoneInProgress
	_, err = service.FundDeal(context.Background(), "good-token", "", wallet.URL, "admin-key")
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition auto-funding ms-2 when ms-1 in_progress, got %v", err)
	}
}

func TestRefreshMilestonePaymentDoesNotOverwriteDispute(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	service.acceptedHolds = &fakeAcceptedHoldChecker{accepted: true}
	deal := milestoneTestDeal(repo, "deal-1")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m1 := escrowMilestone(deal.ID, "ms-1", 1, MilestoneAwaitingPayment)
	repo.milestones[m1.ID] = m1

	// Simulate concurrent dispute during hold check via fake repo hook.
	repo.milestoneRaceMoveTo = MilestoneDisputed

	err := service.refreshMilestonePayment(context.Background(), m1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The milestone must remain disputed, not overwritten to in_progress.
	if repo.milestones["ms-1"].Status != MilestoneDisputed {
		t.Fatalf("expected milestone to stay disputed, got %s", repo.milestones["ms-1"].Status)
	}
}

func TestIndependentMilestoneSubmitWork(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m1 := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	m2 := escrowMilestone(deal.ID, "ms-2", 2, MilestoneInProgress)
	repo.milestones[m1.ID] = m1
	repo.milestones[m2.ID] = m2
	m2ID := "ms-2"
	repo.artifacts[deal.ID] = []Artifact{{ID: "art-2", DealID: deal.ID, MilestoneID: &m2ID, Kind: ArtifactSourceCode}}

	if _, err := service.SubmitMilestoneWork(context.Background(), "freelancer-1", deal.ID, "ms-2"); err != nil {
		t.Fatalf("SubmitMilestoneWork(ms-2): %v", err)
	}
	if repo.milestones["ms-2"].Status != MilestoneWorkSubmitted {
		t.Fatalf("expected ms-2 work_submitted, got %s", repo.milestones["ms-2"].Status)
	}
}

func TestShareTokenOnlyAuth(t *testing.T) {
	repo := newFakeDealRepo()
	service := newTestService(repo)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.ShareToken = "good-token"
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)

	if _, err := service.PublicRejectMilestone(context.Background(), "", "ms-1", "x"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty token must be invalid input, got %v", err)
	}
	if _, err := service.PublicRejectMilestone(context.Background(), "wrong", "ms-1", "x"); !errors.Is(err, ErrDealNotFound) {
		t.Fatalf("wrong token must be deal not found, got %v", err)
	}
}

func TestPayeeInvoiceExpiryValidation(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	now := time.Now().UTC().Unix()

	tests := []struct {
		name        string
		date        int64
		timestamp   int64
		expiry      int64
		wantInvalid bool
	}{
		{name: "valid", date: now - 60, expiry: 3600},
		{name: "expired", date: now - 7200, expiry: 3600, wantInvalid: true},
		{name: "timestamp fallback", timestamp: now - 60, expiry: 3600},
		{name: "unverifiable expiry", expiry: 3600, wantInvalid: true},
		{name: "no expiry data", date: now - 7200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ln.decodeDate = tt.date
			ln.decodeTimestamp = tt.timestamp
			ln.decodeExpiry = tt.expiry
			err := service.validatePayeeInvoiceAmount(context.Background(), "lnbc1000payee", 1000)
			if tt.wantInvalid {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf("expected invalid input, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected invoice to be accepted, got %v", err)
			}
		})
	}
}

// --- UpdateMilestoneStatus validation ---

func TestUpdateMilestoneStatusCannotBypassMoneyMoves(t *testing.T) {
	repo := newFakeDealRepo()
	service := newTestService(repo)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)

	var now = repo.milestones["ms-1"].CreatedAt
	_ = now
	if err := service.UpdateMilestoneStatus(context.Background(), deal.ID, "ms-1", MilestoneReleased, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("direct released via PATCH must be blocked, got %v", err)
	}
	if err := service.UpdateMilestoneStatus(context.Background(), deal.ID, "ms-1", MilestoneRefunded, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("direct refunded via PATCH must be blocked, got %v", err)
	}
	// Cross-deal milestone ids must not be reachable through another deal route.
	if err := service.UpdateMilestoneStatus(context.Background(), "deal-2", "ms-1", MilestoneCompleted, nil); !errors.Is(err, ErrMilestoneNotFound) {
		t.Fatalf("cross-deal milestone id must be rejected, got %v", err)
	}
	// Legal non-money transition still allowed: work_submitted -> completed.
	if err := service.UpdateMilestoneStatus(context.Background(), deal.ID, "ms-1", MilestoneCompleted, nil); err != nil {
		t.Fatalf("work_submitted -> completed must be allowed, got %v", err)
	}
	// Illegal jump: completed -> in_progress is not in ValidMilestoneTransitions.
	if err := service.UpdateMilestoneStatus(context.Background(), deal.ID, "ms-1", MilestoneInProgress, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("illegal transition must be rejected, got %v", err)
	}
	// Canonical funding/submission transitions cannot be triggered via generic PATCH.
	repo.milestones["ms-unpaid"] = &Milestone{ID: "ms-unpaid", DealID: deal.ID, Order: 2, AmountSats: 500, Status: MilestoneAwaitingPayment}
	for _, blocked := range []MilestoneStatus{MilestoneFunded, MilestoneInProgress, MilestoneExited, MilestoneRefunded} {
		if err := service.UpdateMilestoneStatus(context.Background(), deal.ID, "ms-unpaid", blocked, nil); !errors.Is(err, ErrInvalidTransition) {
			t.Fatalf("expected PATCH %s to be blocked, got %v", blocked, err)
		}
	}
	repo.milestones["ms-open"] = &Milestone{ID: "ms-open", DealID: deal.ID, Order: 3, AmountSats: 500, Status: MilestoneInProgress}
	if err := service.UpdateMilestoneStatus(context.Background(), deal.ID, "ms-open", MilestoneWorkSubmitted, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected PATCH work_submitted without SubmitMilestoneWork to be blocked, got %v", err)
	}
}

func TestSubmitWorkMilestoneModeRequiresArtifact(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneInProgress)
	// No artifacts on the active milestone -> must fail with invalid input.
	_, err := service.SubmitMilestoneWork(context.Background(), "freelancer-1", deal.ID, "")
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input for submit without artifact, got %v", err)
	}
	// An artifact from a previous milestone must not satisfy this one.
	staleMilestoneID := "ms-old"
	repo.artifacts[deal.ID] = []Artifact{{ID: "stale-artifact", DealID: deal.ID, MilestoneID: &staleMilestoneID, Kind: ArtifactSourceCode}}
	if _, err := service.SubmitMilestoneWork(context.Background(), "freelancer-1", deal.ID, ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected stale artifact to be rejected, got %v", err)
	}
	// Add evidence for the active milestone -> submit succeeds and the milestone moves to submitted.
	activeMilestoneID := "ms-1"
	repo.artifacts[deal.ID] = append(repo.artifacts[deal.ID], Artifact{ID: "artifact-1", DealID: deal.ID, MilestoneID: &activeMilestoneID, Kind: ArtifactSourceCode})
	got, err := service.SubmitMilestoneWork(context.Background(), "freelancer-1", deal.ID, "")
	if err != nil {
		t.Fatalf("SubmitWork with artifact: %v", err)
	}
	if got.Status != StatusWorkSubmitted {
		t.Fatalf("expected work_submitted, got %s", got.Status)
	}
	if repo.milestones["ms-1"].Status != MilestoneWorkSubmitted {
		t.Fatalf("expected milestone work_submitted, got %s", repo.milestones["ms-1"].Status)
	}
}

func TestActiveMilestoneIsFirstNonTerminal(t *testing.T) {
	m1 := *escrowMilestone("deal-1", "ms-1", 1, MilestoneReleased)
	m2 := *escrowMilestone("deal-1", "ms-2", 2, MilestoneInProgress)
	m3 := *escrowMilestone("deal-1", "ms-3", 3, MilestonePending)
	if got := ActiveMilestone([]Milestone{m1, m2, m3}); got == nil || got.ID != "ms-2" {
		t.Fatalf("expected active ms-2, got %+v", got)
	}
	if got := ActiveMilestone([]Milestone{m1}); got != nil {
		t.Fatalf("expected nil active for all-terminal, got %+v", got)
	}
}

func TestDealViewIncludesMilestonesWithActiveMirror(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneReleased)
	repo.milestones["ms-2"] = escrowMilestone(deal.ID, "ms-2", 2, MilestoneInProgress)
	repo.milestones["ms-2"].Invoice = "lnbc-active"
	repo.milestones["ms-2"].CheckingID = "chk-active"
	repo.milestones["ms-2"].PreimageHash = "hash-active"
	full := *repo.milestones["ms-1"]
	view := service.dealViewWithMilestones(context.Background(), deal)
	if len(view.Milestones) < 2 {
		t.Fatalf("expected at least 2 milestone views, got %d", len(view.Milestones))
	}
	if view.Invoice != "lnbc-active" || view.CheckingID != "chk-active" || view.PreimageHash != "hash-active" {
		t.Fatalf("expected active invoice/checking/preimage_hash mirrored, got invoice=%q checking=%q hash=%q", view.Invoice, view.CheckingID, view.PreimageHash)
	}
	if view.Status != StatusLocked {
		t.Fatalf("expected mirrored locked, got %s", view.Status)
	}
	// MilestoneView must never carry preimage/payee secrets.
	_ = full
	legacyDeal := &Deal{ID: "deal-legacy", FreelancerID: "freelancer-1", ClientEmail: "client@example.com", Status: StatusAwaitingPayment}
	repo.deals[legacyDeal.ID] = legacyDeal
	legacy := service.dealViewWithMilestones(context.Background(), legacyDeal)
	if len(legacy.Milestones) != 0 {
		t.Fatalf("legacy deal must have empty milestones, got %+v", legacy.Milestones)
	}
}

// --- transitions unit ---

func TestValidMilestoneTransitionsTable(t *testing.T) {
	cases := []struct {
		from, to MilestoneStatus
		want     bool
	}{
		{MilestonePending, MilestoneAwaitingPayment, true},
		{MilestoneAwaitingPayment, MilestoneReleased, false},
		{MilestoneFunded, MilestoneInProgress, true},
		{MilestoneInProgress, MilestoneReleased, false},
		{MilestoneWorkSubmitted, MilestoneReleased, true},
		{MilestoneWorkSubmitted, MilestoneDisputed, true},
		{MilestoneCompleted, MilestoneReleased, true},
		{MilestoneDisputed, MilestoneReleased, true},
		{MilestoneDisputed, MilestoneRefunded, true},
		{MilestoneRejected, MilestoneReleased, true}, // operator-release-only
		{MilestoneRejected, MilestoneDisputed, true},
		{MilestoneReleased, MilestoneRefunded, false},
		{MilestoneExited, MilestoneReleased, false},
		{MilestoneRefunded, MilestoneReleased, false},
	}
	for _, c := range cases {
		if got := CanMilestoneTransition(c.from, c.to); got != c.want {
			t.Fatalf("CanMilestoneTransition(%s -> %s) = %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestDisputeDealInMilestoneModeSetsActiveMilestoneDisputed(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.Status = StatusWorkSubmitted
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneReleased)
	repo.milestones["ms-2"] = escrowMilestone(deal.ID, "ms-2", 2, MilestoneWorkSubmitted)
	m3 := escrowMilestone(deal.ID, "ms-3", 3, MilestonePending)
	m3.PreimageHash = ""
	m3.Preimage = ""
	m3.Invoice = ""
	m3.CheckingID = ""
	repo.milestones["ms-3"] = m3

	updated, err := service.DisputeDeal(context.Background(), "client@example.com", deal.ID, "milestone 2 incomplete")
	if err != nil {
		t.Fatalf("DisputeDeal: %v", err)
	}
	if updated.Status != StatusDisputed {
		t.Fatalf("expected deal status disputed, got %s", updated.Status)
	}
	if got := repo.milestones["ms-1"].Status; got != MilestoneReleased {
		t.Fatalf("released milestone ms-1 must stay released, got %s", got)
	}
	if got := repo.milestones["ms-2"].Status; got != MilestoneDisputed {
		t.Fatalf("active funded milestone ms-2 must be disputed, got %s", got)
	}
	if got := repo.milestones["ms-3"].Status; got != MilestonePending {
		t.Fatalf("unfunded milestone ms-3 must remain pending, got %s", got)
	}

	// Operator should now be able to resolve ms-2 directly via ResolveMilestone.
	ln.holdStatusByID["chk-hold-ms-2"] = "CANCELLED"
	ln.cancelErr = errors.New("already cancelled")
	resolved, err := service.ResolveMilestone(context.Background(), "op@example.com", deal.ID, "ms-2", DisputeResolutionRefund)
	if err != nil {
		t.Fatalf("ResolveMilestone refund after DisputeDeal failed: %v", err)
	}
	if resolved.Status != MilestoneRefunded {
		t.Fatalf("expected ms-2 refunded, got %s", resolved.Status)
	}
}

func TestDisputeDealBlockedWhenMilestonePayoutInProgress(t *testing.T) {
	repo := newFakeDealRepo()
	service := newTestService(repo)
	deal := milestoneTestDeal(repo, "deal-1")
	deal.Status = StatusWorkSubmitted
	for _, m := range repo.milestones {
		if m.DealID == deal.ID {
			m.PayoutAttemptedAt = sql.NullTime{Time: time.Now(), Valid: true}
		}
	}

	_, err := service.DisputeDeal(context.Background(), "client@example.com", deal.ID, "too late")
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition when payout already attempted, got %v", err)
	}
	if repo.deals[deal.ID].Status != StatusWorkSubmitted {
		t.Fatalf("deal status must remain work_submitted, got %s", repo.deals[deal.ID].Status)
	}
}

func TestReleaseMilestoneDoesNotSettleHoldWhenPayeeInvoiceInvalid(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	// Set an undecodable / invalid payee invoice.
	m.PayeeInvoice = "invalid-invoice"
	repo.milestones[m.ID] = m

	_, err := service.ReleaseMilestone(context.Background(), deal, m.ID)
	if !errors.Is(err, ErrPayoutFailed) {
		t.Fatalf("expected ErrPayoutFailed, got %v", err)
	}
	// Critical: SettleHold must NOT have been called.
	if atomic.LoadInt32(&ln.settleCount) != 0 {
		t.Fatalf("escrow hold must not be settled when payee invoice is invalid, got settleCount=%d", atomic.LoadInt32(&ln.settleCount))
	}
	// Payout attempt tracking should be cleared because hold was never settled.
	if repo.milestones[m.ID].PayoutAttemptedAt.Valid {
		t.Fatalf("payout attempt tracking should be cleared when hold was not settled")
	}
}

type fakeOutgoingTracker struct {
	state       string
	stateByHash map[string]string
	err         error
	calls       int
	lastHash    string
}

func (f *fakeOutgoingTracker) TrackOutgoingPayment(_ context.Context, paymentHash string) (string, error) {
	f.calls++
	f.lastHash = paymentHash
	if f.err != nil {
		return "", f.err
	}
	if f.stateByHash != nil {
		if st, ok := f.stateByHash[paymentHash]; ok {
			return st, nil
		}
	}
	return f.state, nil
}

func TestReleaseMilestoneDeterministicNodeTrackingPreventsDoublePay(t *testing.T) {
	const hash = "1111111111111111111111111111111111111111111111111111111111111111"

	t.Run("timeout on PayInvoice resolves via node SUCCEEDED without re-pay", func(t *testing.T) {
		repo := newFakeDealRepo()
		ln := newMilestoneLN(t)
		ln.payErr = errors.New("timeout")
		server := httptest.NewServer(ln.handler())
		t.Cleanup(server.Close)
		tracker := &fakeOutgoingTracker{state: "SUCCEEDED"}
		client := lnbits.NewClient(lnbits.Config{URL: server.URL, APIKey: "invoice-key", AdminKey: "admin-key"})
		service := NewService(repo, client, WithOutgoingPaymentTracker(tracker))

		deal := milestoneTestDeal(repo, "deal-1")
		repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
		ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

		rm, err := service.ReleaseMilestone(context.Background(), deal, "ms-1")
		if err != nil {
			t.Fatalf("expected ReleaseMilestone to recover via node SUCCEEDED, got %v", err)
		}
		if rm.Status != MilestoneReleased || rm.PayoutCheckingID != "dec" {
			t.Fatalf("expected released with decoded payment hash recorded, got %+v", rm)
		}
		if tracker.calls != 1 || tracker.lastHash != "dec" {
			t.Fatalf("expected tracker queried with decoded payment hash, got %+v", tracker)
		}
	})

	t.Run("crash window with settled hold and node SUCCEEDED does not re-pay", func(t *testing.T) {
		repo := newFakeDealRepo()
		ln := newMilestoneLN(t)
		server := httptest.NewServer(ln.handler())
		t.Cleanup(server.Close)
		tracker := &fakeOutgoingTracker{state: "SUCCEEDED"}
		client := lnbits.NewClient(lnbits.Config{URL: server.URL, APIKey: "invoice-key", AdminKey: "admin-key"})
		service := NewService(repo, client, WithOutgoingPaymentTracker(tracker))

		deal := milestoneTestDeal(repo, "deal-1")
		m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
		m.PayoutAttemptedAt = sql.NullTime{Time: time.Now(), Valid: true}
		m.PayoutPaymentHash = hash
		repo.milestones[m.ID] = m
		ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

		rm, err := service.ReleaseMilestone(context.Background(), deal, m.ID)
		if err != nil {
			t.Fatalf("expected release to finalize via node SUCCEEDED, got %v", err)
		}
		if rm.Status != MilestoneReleased {
			t.Fatalf("expected released, got %s", rm.Status)
		}
		if atomic.LoadInt32(&ln.payCount) != 0 {
			t.Fatalf("must not re-pay when node already reports SUCCEEDED, got payCount=%d", atomic.LoadInt32(&ln.payCount))
		}
	})

	t.Run("crash window with node IN_FLIGHT blocks retry and blocks reset", func(t *testing.T) {
		repo := newFakeDealRepo()
		ln := newMilestoneLN(t)
		server := httptest.NewServer(ln.handler())
		t.Cleanup(server.Close)
		tracker := &fakeOutgoingTracker{state: "IN_FLIGHT"}
		client := lnbits.NewClient(lnbits.Config{URL: server.URL, APIKey: "invoice-key", AdminKey: "admin-key"})
		service := NewService(repo, client, WithOutgoingPaymentTracker(tracker))

		deal := milestoneTestDeal(repo, "deal-1")
		m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
		m.PayoutAttemptedAt = sql.NullTime{Time: time.Now(), Valid: true}
		m.PayoutPaymentHash = hash
		repo.milestones[m.ID] = m
		ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

		if _, err := service.ReleaseMilestone(context.Background(), deal, m.ID); !errors.Is(err, ErrPayoutInFlight) {
			t.Fatalf("expected ErrPayoutInFlight when node reports IN_FLIGHT, got %v", err)
		}
		if atomic.LoadInt32(&ln.payCount) != 0 {
			t.Fatalf("must not re-pay while IN_FLIGHT, got payCount=%d", atomic.LoadInt32(&ln.payCount))
		}
		if _, err := service.PublicResetPayout(context.Background(), deal.ShareToken, m.ID); !errors.Is(err, ErrPayoutInFlight) {
			t.Fatalf("expected PublicResetPayout blocked while IN_FLIGHT, got %v", err)
		}
		if _, err := service.ReconcileMilestonePayout(context.Background(), "arbiter@example.com", deal.ID, m.ID, ReconcileResetPayout, ""); !errors.Is(err, ErrPayoutInFlight) {
			t.Fatalf("expected ReconcileResetPayout blocked while IN_FLIGHT, got %v", err)
		}
	})

	t.Run("crash window with node FAILED retries safely and confirm_payout uses stored hash", func(t *testing.T) {
		repo := newFakeDealRepo()
		ln := newMilestoneLN(t)
		server := httptest.NewServer(ln.handler())
		t.Cleanup(server.Close)
		tracker := &fakeOutgoingTracker{
			stateByHash: map[string]string{
				hash:  "FAILED",
				"dec": "SUCCEEDED",
			},
		}
		client := lnbits.NewClient(lnbits.Config{URL: server.URL, APIKey: "invoice-key", AdminKey: "admin-key"})
		service := NewService(repo, client, WithOutgoingPaymentTracker(tracker))

		deal := milestoneTestDeal(repo, "deal-1")
		m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
		m.PayoutAttemptedAt = sql.NullTime{Time: time.Now(), Valid: true}
		m.PayoutPaymentHash = hash
		repo.milestones[m.ID] = m
		ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

		// Confirm payout fails when tracker says FAILED; then ReleaseMilestone retries cleanly.
		if _, err := service.ReconcileMilestonePayout(context.Background(), "arbiter@example.com", deal.ID, m.ID, ReconcileConfirmPayout, ""); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput confirming FAILED payout, got %v", err)
		}
		rm, err := service.ReleaseMilestone(context.Background(), deal, m.ID)
		if err != nil {
			t.Fatalf("expected ReleaseMilestone to retry after FAILED and succeed, got %v", err)
		}
		if rm.Status != MilestoneReleased || rm.PayoutCheckingID != "chk-pay-1" {
			t.Fatalf("expected released with chk-pay-1, got %+v", rm)
		}
		if atomic.LoadInt32(&ln.payCount) != 1 {
			t.Fatalf("expected 1 retry PayInvoice call, got %d", atomic.LoadInt32(&ln.payCount))
		}
	})

	t.Run("reconcile confirm_payout succeeds using stored PayoutPaymentHash", func(t *testing.T) {
		repo := newFakeDealRepo()
		ln := newMilestoneLN(t)
		server := httptest.NewServer(ln.handler())
		t.Cleanup(server.Close)
		tracker := &fakeOutgoingTracker{state: "SUCCEEDED"}
		client := lnbits.NewClient(lnbits.Config{URL: server.URL, APIKey: "invoice-key", AdminKey: "admin-key"})
		service := NewService(repo, client, WithOutgoingPaymentTracker(tracker))

		deal := milestoneTestDeal(repo, "deal-1")
		m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
		m.PayoutAttemptedAt = sql.NullTime{Time: time.Now(), Valid: true}
		m.PayoutPaymentHash = hash
		repo.milestones[m.ID] = m
		ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

		rm, err := service.ReconcileMilestonePayout(context.Background(), "arbiter@example.com", deal.ID, m.ID, ReconcileConfirmPayout, "")
		if err != nil {
			t.Fatalf("expected confirm_payout via stored hash to succeed, got %v", err)
		}
		if rm.Status != MilestoneReleased || rm.PayoutCheckingID != hash {
			t.Fatalf("expected released with hash recorded, got %+v", rm)
		}
	})
}

func TestReconcileMilestonePayoutConfirmsAtomically(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := milestoneTestDeal(repo, "deal-1")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	m.PayoutAttemptedAt = sql.NullTime{Time: time.Now(), Valid: true}
	repo.milestones[m.ID] = m

	// Configure mock LNbits so checking the hold reports SETTLED and payout reports SETTLED.
	ln.holdStatusByID[m.CheckingID] = "SETTLED"
	ln.payoutStatusByID["payout-chk-999"] = "SETTLED"

	reconciled, err := service.ReconcileMilestonePayout(context.Background(), "op@example.com", deal.ID, m.ID, ReconcileConfirmPayout, "payout-chk-999")
	if err != nil {
		t.Fatalf("ReconcileMilestonePayout confirm failed: %v", err)
	}
	if reconciled.Status != MilestoneReleased {
		t.Fatalf("expected milestone released, got %s", reconciled.Status)
	}
	if reconciled.PayoutCheckingID != "payout-chk-999" {
		t.Fatalf("expected payout checking ID recorded, got %q", reconciled.PayoutCheckingID)
	}
	if repo.milestones[m.ID].Status != MilestoneReleased || repo.milestones[m.ID].PayoutCheckingID != "payout-chk-999" {
		t.Fatalf("repo state must reflect released and payout checking id")
	}
}

func TestMilestoneHandlerMapsInvalidTransitionAndReturnsMilestone(t *testing.T) {
	repo := newFakeDealRepo()
	service := newTestService(repo)
	deal := milestoneTestDeal(repo, "deal-1")
	repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneWorkSubmitted)
	router := newTestDealRouter(t, service, "freelancer-1", "f@example.com")

	badReq := httptest.NewRequest(http.MethodPatch, "/deals/deal-1/milestones/ms-1", strings.NewReader(`{"status":"released"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badResp := httptest.NewRecorder()
	router.ServeHTTP(badResp, badReq)
	if badResp.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid milestone transition, got %d: %s", badResp.Code, badResp.Body.String())
	}

	okReq := httptest.NewRequest(http.MethodPatch, "/deals/deal-1/milestones/ms-1", strings.NewReader(`{"status":"completed"}`))
	okReq.Header.Set("Content-Type", "application/json")
	okResp := httptest.NewRecorder()
	router.ServeHTTP(okResp, okReq)
	if okResp.Code != http.StatusOK {
		t.Fatalf("expected 200 on completed transition, got %d: %s", okResp.Code, okResp.Body.String())
	}
	if !strings.Contains(okResp.Body.String(), `"milestone"`) {
		t.Fatalf("expected milestone payload in response, got %s", okResp.Body.String())
	}

	deal.Status = StatusReleased
	createReq := httptest.NewRequest(http.MethodPost, "/deals/deal-1/milestones", strings.NewReader(`{"title":"Extra","amount_sats":500,"order":2}`))
	createReq.Header.Set("Content-Type", "application/json")
	createResp := httptest.NewRecorder()
	router.ServeHTTP(createResp, createReq)
	if createResp.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 adding milestone to released deal, got %d: %s", createResp.Code, createResp.Body.String())
	}
}
