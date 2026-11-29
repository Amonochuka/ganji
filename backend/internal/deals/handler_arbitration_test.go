package deals

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Amonochuka/ganji-backend/internal/auth"
	"github.com/Amonochuka/ganji-backend/internal/lnbits"
	"github.com/Amonochuka/ganji-backend/internal/middleware"
)

// newArbitrationRouter mounts the operator-only arbitration routes behind the
// real auth + operator middleware, so these tests exercise the full gate:
// valid token -> is_operator claim -> OperatorRequired.
func newArbitrationRouter(t *testing.T, service *Service, tokens *auth.TokenManager) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()

	group := router.Group("/")
	group.Use(middleware.AuthRequired(tokens))
	group.Use(middleware.OperatorRequired())
	RegisterArbitrationRoutes(group, NewHandler(service))
	return router
}

func bearerToken(t *testing.T, tokens *auth.TokenManager, isOperator bool) string {
	t.Helper()
	token, err := tokens.GenerateAccessToken("operator-1", "arbiter@example.com", isOperator)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	return token
}

func TestListDisputesEndpointReturnsQueue(t *testing.T) {
	repo := newFakeDealRepo()
	disputedDeal(repo, "deal-1", "freelancer-1", "client@example.com")
	escrowDeal(repo, "deal-2", "freelancer-1", "client@example.com")

	tokens := auth.NewTokenManager("access-secret", "refresh-secret")
	router := newArbitrationRouter(t, newTestService(repo), tokens)

	req := httptest.NewRequest(http.MethodGet, "/disputes", nil)
	req.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, true))
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), `"id":"deal-1"`) {
		t.Errorf("expected the disputed deal in the queue, got %s", resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), `"milestones":[`) {
		t.Errorf("expected disputed deal milestones in queue response, got %s", resp.Body.String())
	}
	if strings.Contains(resp.Body.String(), `"id":"deal-2"`) {
		t.Error("non-disputed deals must not appear in the queue")
	}
}

func TestResolveDisputeEndpointReleases(t *testing.T) {
	repo := newFakeDealRepo()
	deal := disputedDeal(repo, "deal-1", "freelancer-1", "client@example.com")
	for _, m := range repo.milestones {
		if m.DealID == deal.ID {
			m.Status = MilestoneDisputed
		}
	}

	service := NewService(repo, newLNbitsClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"checking_id":"bb"}`))
	}))

	tokens := auth.NewTokenManager("access-secret", "refresh-secret")
	router := newArbitrationRouter(t, service, tokens)

	body := bytes.NewBufferString(`{"resolution":"release"}`)
	req := httptest.NewRequest(http.MethodPost, "/disputes/deal-1/resolve", body)
	req.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, true))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), `"status":"released"`) {
		t.Errorf("expected released deal in response, got %s", resp.Body.String())
	}
}

func TestResolveDisputeEndpointRejectsUnknownResolution(t *testing.T) {
	repo := newFakeDealRepo()
	disputedDeal(repo, "deal-1", "freelancer-1", "client@example.com")

	tokens := auth.NewTokenManager("access-secret", "refresh-secret")
	router := newArbitrationRouter(t, newTestService(repo), tokens)

	body := bytes.NewBufferString(`{"resolution":"shrug"}`)
	req := httptest.NewRequest(http.MethodPost, "/disputes/deal-1/resolve", body)
	req.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, true))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", resp.Code, resp.Body.String())
	}
}

func TestArbitrationRoutesRejectNonOperator(t *testing.T) {
	repo := newFakeDealRepo()
	disputedDeal(repo, "deal-1", "freelancer-1", "client@example.com")

	tokens := auth.NewTokenManager("access-secret", "refresh-secret")
	router := newArbitrationRouter(t, newTestService(repo), tokens)
	token := bearerToken(t, tokens, false)

	getReq := httptest.NewRequest(http.MethodGet, "/disputes", nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getResp := httptest.NewRecorder()
	router.ServeHTTP(getResp, getReq)
	if getResp.Code != http.StatusForbidden {
		t.Errorf("expected non-operator GET /disputes to get 403, got %d", getResp.Code)
	}

	body := bytes.NewBufferString(`{"resolution":"refund"}`)
	postReq := httptest.NewRequest(http.MethodPost, "/disputes/deal-1/resolve", body)
	postReq.Header.Set("Authorization", "Bearer "+token)
	postReq.Header.Set("Content-Type", "application/json")
	postResp := httptest.NewRecorder()
	router.ServeHTTP(postResp, postReq)
	if postResp.Code != http.StatusForbidden {
		t.Errorf("expected non-operator POST resolve to get 403, got %d", postResp.Code)
	}
}

func TestArbitrationRoutesRequireAuth(t *testing.T) {
	repo := newFakeDealRepo()
	disputedDeal(repo, "deal-1", "freelancer-1", "client@example.com")

	tokens := auth.NewTokenManager("access-secret", "refresh-secret")
	router := newArbitrationRouter(t, newTestService(repo), tokens)

	req := httptest.NewRequest(http.MethodGet, "/disputes", nil)
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without a token, got %d", resp.Code)
	}
}

// jsonRoundTrip is a tiny guard that the resolve request body decodes into the
// handler's request type — catches a renamed/removed JSON field.
func TestResolveDisputeRequestDecodes(t *testing.T) {
	var req resolveDisputeRequest
	if err := json.Unmarshal([]byte(`{"resolution":"refund"}`), &req); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if req.Resolution != DisputeResolutionRefund {
		t.Fatalf("expected refund, got %q", req.Resolution)
	}
}

func TestResolveMilestoneEndpointResolvesViaDealsRoute(t *testing.T) {
	repo := newFakeDealRepo()
	ln := newMilestoneLN(t)
	service, _ := newMilestoneService(t, repo, ln)
	deal := disputedDeal(repo, "deal-1", "freelancer-1", "client@example.com")
	for k := range repo.milestones {
		delete(repo.milestones, k)
	}
	repo.milestones["ms-2"] = escrowMilestone(deal.ID, "ms-2", 2, MilestoneDisputed)
	ln.holdStatusByID["chk-hold-ms-2"] = "SETTLED"

	tokens := auth.NewTokenManager("access-secret", "refresh-secret")
	router := newArbitrationRouter(t, service, tokens)

	body := bytes.NewBufferString(`{"resolution":"release"}`)
	req := httptest.NewRequest(http.MethodPost, "/deals/deal-1/milestones/ms-2/resolve", body)
	req.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, true))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.Code, resp.Body.String())
	}
	if repo.milestones["ms-2"].Status != MilestoneReleased {
		t.Fatalf("expected ms-2 released, got %s", repo.milestones["ms-2"].Status)
	}
	if repo.deals[deal.ID].ResolvedBy != "arbiter@example.com" {
		t.Fatalf("expected resolved_by recorded, got %q", repo.deals[deal.ID].ResolvedBy)
	}
}

func TestResolveMilestoneEndpointMapsPayoutInFlightAndFailed(t *testing.T) {
	tokens := auth.NewTokenManager("access-secret", "refresh-secret")

	t.Run("in-flight returns 409", func(t *testing.T) {
		repo := newFakeDealRepo()
		ln := newMilestoneLN(t)
		service, _ := newMilestoneService(t, repo, ln)
		deal := disputedDeal(repo, "deal-1", "freelancer-1", "client@example.com")
		for k := range repo.milestones {
			delete(repo.milestones, k)
		}
		m := escrowMilestone(deal.ID, "ms-1", 1, MilestoneDisputed)
		m.PayoutCheckingID = "out-pending"
		repo.milestones["ms-1"] = m
		ln.payoutStatusByID["out-pending"] = "PENDING"

		router := newArbitrationRouter(t, service, tokens)
		req := httptest.NewRequest(http.MethodPost, "/deals/deal-1/milestones/ms-1/resolve", bytes.NewBufferString(`{"resolution":"release"}`))
		req.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, true))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)

		if resp.Code != http.StatusConflict {
			t.Fatalf("expected 409 Conflict on ErrPayoutInFlight, got %d: %s", resp.Code, resp.Body.String())
		}
	})

	t.Run("payout refused returns 502", func(t *testing.T) {
		repo := newFakeDealRepo()
		ln := newMilestoneLN(t)
		ln.payErr = lnbits.ErrPayoutRefused
		service, _ := newMilestoneService(t, repo, ln)
		deal := disputedDeal(repo, "deal-1", "freelancer-1", "client@example.com")
		for k := range repo.milestones {
			delete(repo.milestones, k)
		}
		repo.milestones["ms-1"] = escrowMilestone(deal.ID, "ms-1", 1, MilestoneDisputed)
		ln.holdStatusByID["chk-hold-ms-1"] = "SETTLED"

		router := newArbitrationRouter(t, service, tokens)
		req := httptest.NewRequest(http.MethodPost, "/deals/deal-1/milestones/ms-1/resolve", bytes.NewBufferString(`{"resolution":"release"}`))
		req.Header.Set("Authorization", "Bearer "+bearerToken(t, tokens, true))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)

		if resp.Code != http.StatusBadGateway {
			t.Fatalf("expected 502 Bad Gateway on ErrPayoutFailed, got %d: %s", resp.Code, resp.Body.String())
		}
	})
}
