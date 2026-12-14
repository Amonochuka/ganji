package deals

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Amonochuka/ganji-backend/internal/lnbits"
)

func TestUpdatePayeeInvoiceReportsAmountMismatch(t *testing.T) {
	lnbitsServer := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/payments/decode" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"amount_msat":4000000,"payment_hash":"hash"}`))
	})
	defer lnbitsServer.Close()

	repo := newFakeDealRepo()
	escrowDeal(repo, "deal-1", "freelancer-1", "client@example.com")
	service := NewService(repo, lnbits.NewClient(lnbits.Config{URL: lnbitsServer.URL, APIKey: "test-key"}))
	router := newTestDealRouter(t, service, "freelancer-1", "freelancer@example.com")

	resp := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/deals/deal-1/payee-invoice", strings.NewReader(
		`{"payee_invoice":"lnbc-test","milestone_id":"deal-1-m1"}`,
	))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), "4000 sats does not match expected 5000 sats") {
		t.Fatalf("expected actionable amount validation detail, got %s", resp.Body.String())
	}
}
