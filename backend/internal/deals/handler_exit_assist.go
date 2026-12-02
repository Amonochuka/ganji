package deals

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

// RequestAssist handles operator assistance requests from freelancers.
func (h *Handler) RequestAssist(c *gin.Context) {
	dealID := c.Param("dealID")
	var req struct {
		Reason string `json:"reason" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	freelancerID := c.GetString("userID")
	assist, err := h.service.RequestAssist(c.Request.Context(), dealID, freelancerID, req.Reason)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInput):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		case errors.Is(err, ErrDealNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		}
		return
	}

	c.JSON(http.StatusAccepted, gin.H{
		"message": "assistance request submitted. an operator will review and respond.",
		"assist":  assist,
	})
}

// ResolveAssist handles operator resolution of an assistance request.
func (h *Handler) ResolveAssist(c *gin.Context) {
	assistID := c.Param("assist_id")
	var req struct {
		Resolution string `json:"resolution" binding:"required,oneof=release refund"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "resolution is required and must be 'release' or 'refund'"})
		return
	}

	resolvedBy := c.GetString("email")
	if resolvedBy == "" {
		resolvedBy = c.GetString("userID")
	}
	if err := h.service.ResolveAssist(c.Request.Context(), assistID, req.Resolution, resolvedBy); err != nil {
		if errors.Is(err, ErrOperatorAssistNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "assistance request not found"})
			return
		}
		respondArbitrationError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "assistance request resolved"})
}

// ListAssists lists assistance requests for a deal or freelancer.
func (h *Handler) ListAssists(c *gin.Context) {
	dealID := c.Query("deal_id")
	freelancerID := c.Query("freelancer_id")

	assists, err := h.service.ListOperatorAssists(c.Request.Context(), dealID, freelancerID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list assists"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"assists": assists})
}
