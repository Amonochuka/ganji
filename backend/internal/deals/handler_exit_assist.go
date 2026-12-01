package deals

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// HandlerExitAssist handles operator assistance requests from freelancers
func HandlerExitAssist(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			DealID    string `json:"deal_id" binding:"required"`
			Reason    string `json:"reason" binding:"required"`
		}

		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		freelancerID := c.MustGet("user_id").(string)

		err := h.service.RequestAssist(c.Request.Context(), req.DealID, freelancerID, req.Reason)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusAccepted, gin.H{"message": "assistance request submitted. an operator will review and respond."})
	}
}

// HandlerResolveAssist handles operator resolution of an assistance request
func HandlerResolveAssist(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		assistID := c.Param("assist_id")

		var req struct {
			Resolution string `json:"resolution" binding:"required,oneof=release refund"`
		}

		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "resolution is required and must be 'release' or 'refund'"})
			return
		}

		resolvedBy := c.MustGet("user_id").(string)

		err := h.service.ResolveAssist(c.Request.Context(), assistID, req.Resolution, resolvedBy)
		if err != nil {
			switch {
			case errors.Is(err, ErrInvalidInput):
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			case errors.Is(err, ErrOperatorAssistNotFound):
				c.JSON(http.StatusNotFound, gin.H{"error": "assistance request not found"})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			}
			return
		}

		c.JSON(http.StatusOK, gin.H{"message": "assistance request resolved"})
	}
}

// HandlerListAssists lists assistance requests for a deal or freelancer
func HandlerListAssists(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		dealID := c.Query("deal_id")
		freelancerID := c.Query("freelancer_id")

		assists, err := h.service.ListOperatorAssists(c.Request.Context(), dealID, freelancerID)

		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list assists"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"assists": assists})
	}
}
