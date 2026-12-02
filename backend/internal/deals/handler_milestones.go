package deals

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type createMilestoneRequest struct {
	Title        string `json:"title" binding:"required"`
	AmountSats   int64  `json:"amount_sats" binding:"required"`
	Order        int    `json:"order" binding:"required,min=1"`
	DeliveryDays int    `json:"delivery_days"`
}

func (h *Handler) CreateMilestone(c *gin.Context) {
	userID := c.GetString("userID")
	dealID := c.Param("dealID")

	var req createMilestoneRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	deal, err := h.service.GetDealByID(c.Request.Context(), dealID, userID, c.GetString("email"), c.GetBool("isOperator"))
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

	if deal.FreelancerID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "only the freelancer can create milestones"})
		return
	}

	milestone, err := h.service.CreateMilestone(c.Request.Context(), dealID, req.Title, req.AmountSats, req.Order, req.DeliveryDays)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput), errors.Is(err, ErrInvalidTransition):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		}
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message":   "milestone created",
		"milestone": milestoneViewFrom(*milestone),
	})
}

type milestoneStatusUpdateRequest struct {
	Status      string `json:"status" binding:"required"`
	CompletedAt string `json:"completed_at,omitempty"` // ISO 8601 or empty
}

func (h *Handler) ListMilestones(c *gin.Context) {
	userID := c.GetString("userID")
	dealID := c.Param("dealID")

	// Check user has access to this deal
	email := c.GetString("email")
	isOperator := c.GetBool("isOperator")
	deal, err := h.service.GetDealByID(c.Request.Context(), dealID, userID, email, isOperator)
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

	// Only freelancer, client, or operator can list milestones
	isFreelancer := deal.FreelancerID == userID
	isClient := email != "" && strings.EqualFold(deal.ClientEmail, email)

	if !isFreelancer && !isClient && !isOperator {
		c.JSON(http.StatusForbidden, gin.H{"error": "access denied"})
		return
	}

	milestones, err := h.service.GetMilestonesByDeal(c.Request.Context(), dealID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	views := make([]MilestoneView, 0, len(milestones))
	for i := range milestones {
		completedAtStr := ""
		if milestones[i].CompletedAt.Valid {
			completedAtStr = milestones[i].CompletedAt.Time.Format(time.RFC3339)
		}
		view := milestoneViewFrom(milestones[i])
		view.CompletedAt = &completedAtStr
		views = append(views, view)
	}

	c.JSON(http.StatusOK, gin.H{
		"milestones": views,
	})
}

func (h *Handler) UpdateMilestone(c *gin.Context) {
	userID := c.GetString("userID")
	dealID := c.Param("dealID")
	milestoneID := c.Param("milestoneID")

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

	// Only freelancer can update milestones
	if deal.FreelancerID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "only the freelancer can update milestones"})
		return
	}

	var req milestoneStatusUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	var completedAt *time.Time
	if req.CompletedAt != "" {
		t, err := time.Parse(time.RFC3339, req.CompletedAt)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid completed_at format"})
			return
		}
		completedAt = &t
	}

	if err := h.service.UpdateMilestoneStatus(c.Request.Context(), dealID, milestoneID, MilestoneStatus(req.Status), completedAt); err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput), errors.Is(err, ErrInvalidTransition):
			c.JSON(http.StatusBadRequest, gin.H{"error": safeDealMessage(err)})
		case errors.Is(err, ErrMilestoneNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": safeDealMessage(err)})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		}
		return
	}

	resp := gin.H{"message": "milestone updated"}
	if updated, err := h.service.GetMilestoneByID(c.Request.Context(), milestoneID); err == nil && updated != nil {
		resp["milestone"] = milestoneViewFrom(*updated)
	}
	c.JSON(http.StatusOK, resp)
}
