package deals

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Amonochuka/ganji-backend/internal/auth"
)

func TestReconcileEndpointRejectsNonOperator(t *testing.T) {
	repo := newFakeDealRepo()
	deal := escrowDeal(repo, "deal-1", "freelancer-1", "client@example.com")
	ms := func() []Milestone {
		var out []Milestone
		for _, m := range repo.milestones {
			if m.DealID == deal.ID {
				out = append(out, *m)
			}
		}
		return out
	}()
	if len(ms) == 0 {
		t.Fatal("no milestones")
	}

	tokens := auth.NewTokenManager("access-secret", "refresh-secret")
	router := newArbitrationRouter(t, newTestService(repo), tokens)

	body := bytes.NewBufferString(`{"action":"confirm_payout","payout_checking_id":"oc9"}`)
	req := httptest.NewRequest(http.MethodPost, "/deals/deal-1/milestones/"+ms[0].ID+"/reconcile", body)
	req.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, false))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for a non-operator, got %d", resp.Code)
	}
}

func TestReconcileEndpointRejectsUnknownAction(t *testing.T) {
	repo := newFakeDealRepo()
	deal := escrowDeal(repo, "deal-1", "freelancer-1", "client@example.com")
	ms := func() []Milestone {
		var out []Milestone
		for _, m := range repo.milestones {
			if m.DealID == deal.ID {
				out = append(out, *m)
			}
		}
		return out
	}()
	if len(ms) == 0 {
		t.Fatal("no milestones")
	}

	tokens := auth.NewTokenManager("access-secret", "refresh-secret")
	router := newArbitrationRouter(t, newTestService(repo), tokens)

	body := bytes.NewBufferString(`{"action":"wave_magic_wand"}`)
	req := httptest.NewRequest(http.MethodPost, "/deals/deal-1/milestones/"+ms[0].ID+"/reconcile", body)
	req.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, true))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for an unknown action, got %d", resp.Code)
	}
}

func TestReconcileEndpointDoesNotExposeMilestoneSecrets(t *testing.T) {
	repo := newFakeDealRepo()
	escrowDeal(repo, "deal-1", "freelancer-1", "client@example.com")
	milestone := repo.milestones["deal-1-m1"]
	milestone.Status = MilestoneWorkSubmitted
	milestone.PayoutAttemptedAt = sql.NullTime{Time: time.Now(), Valid: true}
	milestone.PayoutPaymentHash = "internal-payment-hash"

	service := NewService(repo, newLNbitsClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"paid":true,"details":{"status":"SETTLED"}}`))
	}))
	tokens := auth.NewTokenManager("access-secret", "refresh-secret")
	router := newArbitrationRouter(t, service, tokens)

	body := bytes.NewBufferString(`{"action":"confirm_payout","payout_checking_id":"lnbits-checking-id"}`)
	req := httptest.NewRequest(http.MethodPost, "/deals/deal-1/milestones/deal-1-m1/reconcile", body)
	req.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, true))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.Code, resp.Body.String())
	}
	for _, field := range []string{`"payout_payment_hash"`, `"preimage"`, `"payee_invoice"`} {
		if strings.Contains(resp.Body.String(), field) {
			t.Errorf("reconcile response must not expose %s: %s", field, resp.Body.String())
		}
	}
}
