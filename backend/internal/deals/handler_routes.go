package deals

import "github.com/gin-gonic/gin"

func RegisterRoutes(router gin.IRouter, h *Handler) {
	group := router.Group("/deals")

	group.POST("", h.CreateDeal)
	group.GET("", h.ListDeals)
	group.GET("/:dealID", h.GetDealByID)
	group.GET("/:dealID/payment", h.CheckPayment)
	group.PATCH("/:dealID/status", h.UpdateDealStatus)
	group.POST("/:dealID/submit", h.SubmitWork)
	group.POST("/:dealID/dispute", h.DisputeDeal)
	group.PATCH("/:dealID/payee-invoice", h.UpdatePayeeInvoice)
	group.POST("/:dealID/share-link", h.RotateShareLink)
	group.POST("/:dealID/milestones", h.CreateMilestone)
	group.GET("/:dealID/milestones", h.ListMilestones)
	group.PATCH("/:dealID/milestones/:milestoneID", h.UpdateMilestone)
	group.POST("/:dealID/exit", h.ExitDeal)
	group.POST("/:dealID/assist", h.RequestAssist)
	group.POST("/wallet/invoice", h.GenerateInvoice)
}

// RegisterPublicRoutes mounts share-token routes that do not require a bearer
// token. Callers are responsible for mounting these under /public with the
// public rate limiter.
func RegisterPublicRoutes(router gin.IRouter, h *Handler) {
	group := router.Group("/deals/:shareToken")
	group.GET("", h.GetPublicDeal)
	group.GET("/milestones", h.PublicListMilestones)
	group.POST("/fund", h.FundDeal)
	group.POST("/milestones/:milestoneID/prepare", h.PublicPrepareMilestone)
}

// RegisterPublicClientRoutes mounts share-token routes that require
// authentication. Callers must attach middleware.AuthRequired; handlers still
// verify that the authenticated email matches the deal client.
func RegisterPublicClientRoutes(router gin.IRouter, h *Handler) {
	group := router.Group("/deals/:shareToken")
	group.GET("/authorization", h.PublicDealAuthorization)
	group.POST("/payout/reset", h.PublicResetPayout)
	group.POST("/milestones/:milestoneID/accept-next", h.PublicAcceptNextMilestone)
	group.POST("/milestones/:milestoneID/reject", h.PublicRejectMilestone)
	group.POST("/exit", h.PublicExitDeal)
}
