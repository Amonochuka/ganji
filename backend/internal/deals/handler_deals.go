package deals

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type updateDealStatusRequest struct {
	Status Status `json:"status" binding:"required"`
}

type milestoneInput struct {
	Title        string     `json:"title" binding:"required"`
	AmountSats   int64      `json:"amount_sats" binding:"required"`
	DeliveryDays int        `json:"delivery_days"`
	PayeeInvoice string     `json:"payee_invoice,omitempty"`
	WorkStartAt  *time.Time `json:"work_start_at,omitempty"`
	WorkDueAt    *time.Time `json:"work_due_at,omitempty"`
}

type generateInvoiceRequest struct {
	WalletURL     string `json:"wallet_url" binding:"required"`
	WalletKey     string `json:"wallet_key" binding:"required"`
	AmountSats    int64  `json:"amount_sats" binding:"required"`
	Memo          string `json:"memo,omitempty"`
	ExpirySeconds int64  `json:"expiry_seconds,omitempty"`
}

type createDealRequest struct {
	Title          string           `json:"title" binding:"required"`
	AmountSats     int64            `json:"amount_sats"`             // derived from milestones; ignored if milestones are provided
	SourcePlatform string           `json:"source_platform" binding:"required"`
	ClientEmail    string           `json:"client_email" binding:"required"`
	PayeeInvoice   string           `json:"payee_invoice" binding:"required"`
	Milestones     []milestoneInput `json:"milestones"` // sequential per-milestone escrow holds (M1 funded first); required
}

func (h *Handler) CreateDeal(c *gin.Context) {
	if c.GetBool("isOperator") {
		c.JSON(http.StatusForbidden, gin.H{"error": "operator accounts cannot create deals"})
		return
	}

	var req createDealRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request body",
		})
		return
	}

	userID := c.GetString("userID")

	deal := &Deal{
		FreelancerID:   userID,
		ClientEmail:    req.ClientEmail,
		Title:          req.Title,
		AmountSats:     req.AmountSats,
		SourcePlatform: req.SourcePlatform,
		PayeeInvoice:   req.PayeeInvoice,
	}

	var ms []MilestoneInput
	for _, mi := range req.Milestones {
		ms = append(ms, MilestoneInput{Title: mi.Title, AmountSats: mi.AmountSats, DeliveryDays: mi.DeliveryDays, PayeeInvoice: mi.PayeeInvoice, WorkStartAt: mi.WorkStartAt, WorkDueAt: mi.WorkDueAt})
	}

	if err := h.service.CreateDealWithMilestones(c.Request.Context(), deal, ms); err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		default:
			log.Printf("create deal failed (user=%s): %v", userID, err)
			c.JSON(http.StatusBadGateway, gin.H{"error": "Could not create the deal. Check backend logs for the underlying error before retrying."})
		}
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"deal": h.service.dealViewWithMilestones(c.Request.Context(), deal),
	})
}

func (h *Handler) GetDealByID(c *gin.Context) {
	userID := c.GetString("userID")
	email := c.GetString("email")
	dealID := c.Param("dealID")

	deal, err := h.service.GetDealByID(c.Request.Context(), dealID, userID, email, c.GetBool("isOperator"))
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrDealNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "internal server error",
			})
		}
		return
	}

	view := h.service.dealViewWithMilestones(c.Request.Context(), deal)
	if userID == deal.FreelancerID {
		view.PayeeInvoice = deal.PayeeInvoice
	}
	c.JSON(http.StatusOK, gin.H{
		"deal": view,
	})
}

func (h *Handler) ListDeals(c *gin.Context) {
	userID := c.GetString("userID")
	email := c.GetString("email")
	isOperator := c.GetBool("isOperator")

	var (
		deals []Deal
		err   error
	)
	if isOperator {
		deals, err = h.service.ListAllDeals(c.Request.Context())
	} else {
		deals, err = h.service.ListByUser(c.Request.Context(), userID, email)
	}
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "internal server error",
			})
		}
		return
	}

	// Include per-milestone truth in the list view (N per-deal lookups;
	// acceptable at freelancer-dashboard scale).
	views := make([]DealView, 0, len(deals))
	for i := range deals {
		views = append(views, h.service.dealViewWithMilestones(c.Request.Context(), &deals[i]))
	}
	c.JSON(http.StatusOK, gin.H{
		"deals": views,
	})
}

func (h *Handler) UpdateDealStatus(c *gin.Context) {
	userID := c.GetString("userID")
	dealID := c.Param("dealID")

	var req updateDealStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request body",
		})
		return
	}

	if err := h.service.UpdateStatus(c.Request.Context(), userID, dealID, req.Status); err != nil {
		switch {
		case errors.Is(err, ErrInvalidTransition),
			errors.Is(err, ErrInvalidInput):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrDealNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "internal server error",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "deal status updated",
	})
}

func (h *Handler) CheckPayment(c *gin.Context) {
	userID := c.GetString("userID")
	dealID := c.Param("dealID")

	deal, err := h.service.CheckPayment(c.Request.Context(), userID, dealID)
	if err != nil {
		switch {
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrDealNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrNoCheckingID):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "internal server error",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"deal": h.service.dealViewWithMilestones(c.Request.Context(), deal),
	})
}

type submitWorkRequest struct {
	MilestoneID string `json:"milestone_id"`
}

func (h *Handler) SubmitWork(c *gin.Context) {
	userID := c.GetString("userID")
	dealID := c.Param("dealID")

	var req submitWorkRequest
	_ = c.ShouldBindJSON(&req)

	deal, err := h.service.SubmitMilestoneWork(c.Request.Context(), userID, dealID, strings.TrimSpace(req.MilestoneID))
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput),
			errors.Is(err, ErrInvalidTransition):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrDealNotFound), errors.Is(err, ErrMilestoneNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "internal server error",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "work submitted",
		"deal":    h.service.dealViewWithMilestones(c.Request.Context(), deal),
	})
}

func (h *Handler) ApproveDeal(c *gin.Context) {
	email := c.GetString("email")
	dealID := c.Param("dealID")

	deal, err := h.service.ApproveDeal(c.Request.Context(), email, dealID)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput),
			errors.Is(err, ErrInvalidTransition):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrDealNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrPayoutFailed):
			c.JSON(http.StatusBadGateway, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrPayoutInFlight):
			c.JSON(http.StatusConflict, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "internal server error",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "deal approved and escrow released",
		"deal":    deal.View(),
	})
}

type disputeRequest struct {
	Reason string `json:"reason" binding:"required"`
}

func (h *Handler) DisputeDeal(c *gin.Context) {
	email := c.GetString("email")
	dealID := c.Param("dealID")

	var req disputeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "dispute reason is required",
		})
		return
	}

	deal, err := h.service.DisputeDeal(c.Request.Context(), email, dealID, req.Reason)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput),
			errors.Is(err, ErrInvalidTransition):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrDealNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "internal server error",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "dispute raised — funds frozen pending arbitration",
		"deal":    deal.View(),
	})
}

type payeeInvoiceRequest struct {
	PayeeInvoice string `json:"payee_invoice" binding:"required"`
	MilestoneID  string `json:"milestone_id,omitempty"`
}

func (h *Handler) UpdatePayeeInvoice(c *gin.Context) {
	userID := c.GetString("userID")
	dealID := c.Param("dealID")

	var req payeeInvoiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	deal, err := h.service.UpdateMilestonePayeeInvoice(c.Request.Context(), userID, dealID, req.MilestoneID, req.PayeeInvoice)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput),
			errors.Is(err, ErrInvalidTransition):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrDealNotFound), errors.Is(err, ErrMilestoneNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "internal server error",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "payee invoice updated",
		"deal":    h.service.dealViewWithMilestones(c.Request.Context(), deal),
	})
}

func (h *Handler) GenerateInvoice(c *gin.Context) {
	var req generateInvoiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	invoice, err := h.service.GenerateInvoiceWithExpiry(c.Request.Context(), req.WalletURL, req.WalletKey, req.AmountSats, req.Memo, req.ExpirySeconds)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrWalletInvoiceFailed):
			log.Printf("generate invoice failed: %v", err)
			c.JSON(http.StatusBadGateway, gin.H{"error": safeDealMessage(err)})
		default:
			log.Printf("generate invoice failed: %v", err)
			c.JSON(http.StatusBadGateway, gin.H{"error": "could not generate invoice with linked wallet"})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"invoice": gin.H{
			"bolt11":       invoice.PaymentRequest,
			"payment_hash": invoice.PaymentHash,
			"checking_id":  invoice.CheckingID,
		},
	})
}

func (h *Handler) RotateShareLink(c *gin.Context) {
	userID := c.GetString("userID")
	dealID := c.Param("dealID")

	deal, err := h.service.RotateShareLink(c.Request.Context(), userID, dealID)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput),
			errors.Is(err, ErrInvalidTransition):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrDealNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "internal server error",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "share link regenerated",
		"deal":    deal.View(),
	})
}

func (h *Handler) ExitDeal(c *gin.Context) {
	userID := c.GetString("userID")
	dealID := c.Param("dealID")

	// Check user has access to this deal
	email := c.GetString("email")
	deal, err := h.service.GetDealByID(c.Request.Context(), dealID, userID, email, c.GetBool("isOperator"))
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrDealNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		}
		return
	}

	// Symmetric exit: either participant (client or freelancer) may exit, per redesign.
	isClient := email != "" && strings.EqualFold(deal.ClientEmail, email)
	isFreelancer := userID != "" && deal.FreelancerID == userID
	if !isClient && !isFreelancer {
		c.JSON(http.StatusForbidden, gin.H{"error": "only deal participants can exit the deal"})
		return
	}

	if err := h.service.ExitDeal(c.Request.Context(), dealID); err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput), errors.Is(err, ErrInvalidTransition):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrDealNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrPayoutInFlight):
			c.JSON(http.StatusConflict, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "deal exited",
	})
}
