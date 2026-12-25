package router

import (
	"context"
	"net/http"
	"strings"

	"phytomni-server/common"
	"phytomni-server/common/i18n"
	"phytomni-server/http/handler/api_handler"
	"phytomni-server/middleware"
	"phytomni-server/service/api_service"

	"github.com/gin-gonic/gin"
)

func queryRateLimitLedgerMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if !c.IsAborted() || c.Writer.Status() != http.StatusTooManyRequests || c.GetBool("query_handler_entered") {
			return
		}
		webReqID := common.A2uiRequestID(c)
		if webReqID == "" && c.Request != nil {
			webReqID = strings.TrimSpace(c.GetHeader("X-Request-Id"))
		}
		clientTurnID := strings.TrimSpace(c.GetHeader("X-Phyto-Client-Turn-Id"))
		pipeline := api_service.ReliabilityPipelineV1
		if clientTurnID != "" && !strings.Contains(c.GetHeader("Accept"), "text/event-stream") {
			pipeline = api_service.ReliabilityPipelineV2
		}
		execID := ""
		if api_service.ValidateClientTurnID(clientTurnID) == nil {
			execID = clientTurnID
		}
		tool := c.Param("tool")
		mode := ""
		if tool != "" {
			mode = "instant"
		}
		reqCtx := context.Background()
		if c.Request != nil && c.Request.Context() != nil {
			reqCtx = c.Request.Context()
		}
		_ = api_service.RecordReliabilityEntryRejection(reqCtx, api_service.ReliabilityEntryRejectionInput{
			WebRequestID:      webReqID,
			ExecutionID:       execID,
			Pipeline:          pipeline,
			Mode:              mode,
			RequestedTool:     tool,
			EntryRejectReason: "rate_limited",
			ErrorCode:         "rate_limited",
		})
	}
}

func Api(r *gin.RouterGroup) {
	authHandler := api_handler.NewHandler()
	apiHandler := api_handler.NewHandler()

	// /api/v1/auth: public endpoints (no JWT). OPTIONS preflight handled globally by CORS middleware.
	apiAuthRouter := r.Group("api/v1/auth").Use(i18n.Localize(), middleware.GlobalMiddleware(), middleware.CORS(), middleware.OperationLog())
	{
		apiAuthRouter.POST("/sessions", middleware.PerIPRateLimit("login"), authHandler.Login)                // login (create session, per-IP rate limited)
		apiAuthRouter.POST("/registrations", middleware.PerIPRateLimit("register"), authHandler.UserRegister) // self-registration (per-IP rate limited)
		apiAuthRouter.GET("/capabilities", authHandler.AuthCapabilities)
	}

	// /api/v1/downloads keeps the disabled legacy email-link route visible. It
	// returns 410 without reading username/obs_path; email revival needs a separate plan.
	apiDownloadEmailRouter := r.Group("api/v1/downloads").Use(i18n.Localize(), middleware.GlobalMiddleware(), middleware.CORS(), middleware.OperationLog())
	{
		apiDownloadEmailRouter.GET("/obs-file", authHandler.GetDownloadObsFile) // legacy email route → 410 Gone
	}

	// /api/v1 authenticated group (JWT + forced-password-change gate): user and admin endpoints.
	// Middleware chain is identical to the old v1 group.
	apiV1Router := r.Group("api/v1").Use(i18n.Localize(), middleware.GlobalMiddleware(), middleware.AuthMiddleware(), middleware.LoginStatusMiddleware(), middleware.CORS(), middleware.OperationLog())
	{
		apiV1Router.GET("/bot/capabilities", apiHandler.BotCapabilities)             // Web-owned, authenticated Bot capability manifest
		apiV1Router.GET("/bot/interop/capabilities", apiHandler.InteropCapabilities) // opt-in, sanitized interop capability discovery
		// Upload control plane: metadata allocation and owner-scoped renewal.
		apiV1Router.POST("/files", apiHandler.CreateUpload)
		apiV1Router.POST("/files/:asset_id/capability", apiHandler.RenewUploadCapability)
		apiV1Router.POST("/users", apiHandler.Register)                              // admin registers a user or vip user
		apiV1Router.GET("/users", apiHandler.PermissionUserList)                     // admin user list
		apiV1Router.GET("/users/me", apiHandler.GetUserProfile)                      // get own profile (email from JWT, IDOR closed)
		apiV1Router.PUT("/users/me/password", apiHandler.ModifyPassword)             // change own password (locked-step with first_login_gate)
		apiV1Router.PUT("/users/:id/permissions", apiHandler.ModifyPermission)       // admin: modify user permission/password
		apiV1Router.POST("/users/:id/unlock", apiHandler.UnlockUser)                 // admin: manually unlock a user
		apiV1Router.GET("/users/me/tool-permissions", apiHandler.PermissionUserTool) // user tool-permission listing
		apiV1Router.POST("/user-feedback", apiHandler.UserFeedback)                  // submit user feedback

		apiV1Router.GET("/conversations", apiHandler.Conversations)            // conversation list (?favorite=true for favourites)
		apiV1Router.GET("/conversations/:id/messages", apiHandler.AnswerCheck) // all child messages for a conversation
		apiV1Router.GET("/conversations/:id/runs/:run_id/events", apiHandler.ConversationRunEvents)
		apiV1Router.GET("/conversations/:id/runs/:run_id/event-projection", apiHandler.ConversationRunEventProjection)
		apiV1Router.GET("/conversations/:id/runs/:run_id/events/stream", apiHandler.ConversationRunEventStream)
		apiV1Router.GET("/conversations/:id/runs/:run_id/events/:event_id", apiHandler.ConversationRunEvent)
		apiV1Router.GET("/conversations/:id/runs/:run_id/targets/:kind/:target_id", apiHandler.ConversationRunExecutionTarget)
		apiV1Router.GET("/executions/:execution_id/events", apiHandler.ExecutionEvents)
		apiV1Router.GET("/executions/:execution_id", apiHandler.ExecutionSnapshot)
		apiV1Router.GET("/executions/:execution_id/event-projection", apiHandler.ExecutionEventProjection)
		apiV1Router.GET("/executions/:execution_id/events/stream", apiHandler.ExecutionEventStream)
		apiV1Router.GET("/executions/:execution_id/events/:event_id", apiHandler.ExecutionEvent)
		apiV1Router.GET("/executions/:execution_id/operations/:operation_id", apiHandler.ExecutionOperation)
		apiV1Router.GET("/executions/:execution_id/targets/:kind/:target_id", apiHandler.ExecutionTarget)
		apiV1Router.GET("/executions/:execution_id/targets/:kind/:target_id/content", apiHandler.ExecutionTargetContent)
		apiV1Router.GET("/executions/:execution_id/claim-evidence/export", apiHandler.ExecutionClaimEvidenceExport)
		apiV1Router.POST("/executions/:execution_id/actions", apiHandler.ExecutionAction)
		apiV1Router.POST("/executions/:execution_id/cancel", apiHandler.ExecutionCancel)
		apiV1Router.POST("/executions/:execution_id/delivery/stop-late-delivery", apiHandler.ExecutionStopLateDelivery)
		apiV1Router.GET("/conversations/:id/messages/:message_id/artifacts/:artifact_id/download-url", apiHandler.ConversationArtifactDownloadURL) // click-time artifact signer
		apiV1Router.POST("/conversations/:id/messages/:message_id/artifacts/archive/retry", apiHandler.ConversationArtifactRetry)                  // owner-authorized archive retry
		apiV1Router.POST("/conversations/:id/messages", queryRateLimitLedgerMiddleware(), middleware.PerUserRateLimit("query"), apiHandler.Query)  // send message (id=0 for new conversation, relayed to Bot, per-user rate limited)
		apiV1Router.POST(
			"/agent-products/:tool/runs",
			queryRateLimitLedgerMiddleware(),
			middleware.PerUserRateLimit("query"),
			apiHandler.AgentProductRun,
		)
		apiV1Router.DELETE("/conversations/:id", apiHandler.QueryListDelete)         // soft-delete conversation
		apiV1Router.PATCH("/conversations/:id", apiHandler.QueryListRename)          // rename conversation
		apiV1Router.PUT("/conversations/:id/reaction", apiHandler.QueryReactionType) // like/dislike
		apiV1Router.PUT("/conversations/:id/favorite", apiHandler.QueryCollect)      // favourite/unfavourite

		apiV1Router.GET("/async-tasks", apiHandler.AsyncTaskList)                      // task list (owner-scoped)
		apiV1Router.GET("/async-tasks/:id", apiHandler.AsyncTaskInfo)                  // task status (owner-scoped)
		apiV1Router.GET("/async-tasks/:id/lifecycle", apiHandler.AgentTaskLifecycle)   // bounded lifecycle (owner-scoped)
		apiV1Router.GET("/async-tasks/:id/analyst-log", apiHandler.AnalystAgentGetLog) // analyst log

		apiV1Router.GET("/operation-logs", apiHandler.GetOperationLogs)                            // operation log query (admin-only)
		apiV1Router.GET("/admin/cron-entries", apiHandler.GetCronEntries)                          // cron schedule inspection (admin-only)
		apiV1Router.GET("/admin/executions/reliability-ledger", apiHandler.ReliabilityLedger)      // reliability ledger export (admin-only)
		apiV1Router.GET("/admin/executions/:execution_id", apiHandler.InspectExecutionV2)          // execution recovery inspection (admin-only)
		apiV1Router.POST("/admin/executions/:execution_id/actions", apiHandler.OperateExecutionV2) // revision-checked recovery action (admin-only)
		apiV1Router.GET("/admin/execution-runtime/metrics", apiHandler.ExecutionRuntimeMetricsV2)  // bounded worker lag/counters (admin-only)
		apiV1Router.GET("/genes", apiHandler.GeneList)                                             // gene test data list
		apiV1Router.GET("/genes/:id", apiHandler.GeneDetails)                                      // gene detail (resource id = file_name)
		apiV1Router.GET("/genes/:id/resources/:resource_id", apiHandler.GeneResource)              // current report-registered resource

		apiV1Router.GET("/downloads/analyst-agent/obs-file", apiHandler.DownloadAnalystAgentObsFile)     // AnalystAgent OBS file download link
		apiV1Router.GET("/downloads/analyst-agent/obs-images", apiHandler.DownloadAnalystAgentObsImages) // AnalystAgent OBS image download links
		apiV1Router.POST("/downloads/rendering-file", apiHandler.DownloadObsRenderingFile)               // file-format-conversion download
	}

	// A2UI action bodies must be bounded and validated before OperationLog reads
	// them. Keep the same localization, auth, first-login, and CORS gates as the
	// generic authenticated v1 group while inserting the body guard immediately
	// before audit logging.
	a2uiRouter := r.Group("api/v1").Use(
		i18n.Localize(),
		middleware.GlobalMiddleware(),
		middleware.AuthMiddleware(),
		middleware.LoginStatusMiddleware(),
		middleware.CORS(),
		middleware.A2uiJSONGuard(),
		middleware.OperationLog(),
	)
	a2uiRouter.POST("/conversations/:id/a2ui-actions", apiHandler.A2uiAction) // interactive agent-surface action uplink

	// /api/v1/auth lifecycle group: logout / logout-all. Carries AuthMiddleware (handler needs
	// ctx username/token) but NOT LoginStatusMiddleware — first-login users must still be able
	// to log out. This is a dedicated group distinct from both the public apiAuthRouter (no
	// AuthMiddleware) and apiV1Router (has the first-login gate).
	authLifecycleRouter := r.Group("api/v1/auth").Use(i18n.Localize(), middleware.GlobalMiddleware(), middleware.AuthMiddleware(), middleware.CORS(), middleware.OperationLog())
	{
		authLifecycleRouter.POST("/logout", apiHandler.Logout)        // revoke current token (single device)
		authLifecycleRouter.POST("/logout-all", apiHandler.LogoutAll) // logout all devices (per-user epoch bump)
	}

	// Browser-direct download surface: window.open / <img src> cannot carry an Authorization
	// header, so authentication is handled by the short-lived query token in the handler
	// (ParseDownloadToken). No AuthMiddleware; also no OperationLog to avoid recording the token.
	relayDownloadRouter := r.Group("api/v1/downloads").Use(i18n.Localize(), middleware.GlobalMiddleware(), middleware.CORS())
	{
		relayDownloadRouter.GET("/relay-file", apiHandler.RelayFileDownload) // token-authenticated OBS relay streaming download
	}

	// /api/v1/gene-images: public raster examples (mount or curated PNG relay).
	// Browser-direct <img src> cannot carry an Authorization header, so this
	// group carries no AuthMiddleware. The handler's traversal gate is the
	// authorization boundary (gene data is public).
	apiGeneImageRouter := r.Group("api/v1").Use(i18n.Localize(), middleware.GlobalMiddleware(), middleware.CORS())
	{
		apiGeneImageRouter.GET("/gene-images/:gene/:file", apiHandler.GeneImage) // public gene-example image
	}
}
