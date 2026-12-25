package router

import (
	"strconv"
	"time"

	"github.com/lazu-ai/lazu/internal/controller"
	filecontroller "github.com/lazu-ai/lazu/internal/controller/files"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/middleware"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

func SetApiRouter(router *gin.Engine) {
	apiRouter := router.Group("/api")
	apiRouter.Use(gzip.Gzip(gzip.DefaultCompression))
	apiRouter.Use(middleware.APIRateLimit())
	{
		apiRouter.GET("/status", controller.GetStatus)
		apiRouter.GET("/status/test", middleware.RootAuth(), controller.TestStatus)
		apiRouter.GET("/notice", controller.GetNotice)
		apiRouter.GET("/user-agreement", controller.GetUserAgreement)
		apiRouter.GET("/privacy-policy", controller.GetPrivacyPolicy)
		apiRouter.GET("/home_page_content", controller.GetHomePageContent)
		apiRouter.GET("/public/status", controller.GetPublicStatus)
		apiRouter.GET("/public/changelog", controller.GetPublicChangelog)
		apiRouter.GET("/public/changelog.md", controller.GetPublicChangelogMarkdown)
		apiRouter.GET("/pricing", middleware.TryUserAuth(), controller.GetPricing)
		apiRouter.GET("/pricing/sell_prices", middleware.RootAuth(), controller.GetModelSellPrices)
		apiRouter.PUT("/pricing/sell_prices", middleware.RootAuth(), controller.UpsertModelSellPrice)
		// Removing a price is a real operation, not something to do with SQL:
		// the handler refuses while anything still serves the model.
		apiRouter.DELETE("/pricing/sell_prices", middleware.RootAuth(), controller.DeleteModelSellPrice)
		apiRouter.GET("/pricing/wallet_reconciliation", middleware.RootAuth(), controller.GetWalletLedgerReconciliationMismatches)
		apiRouter.GET("/models/catalog", middleware.TokenAuth(), middleware.RejectEphemeralCredentialOutsideRelay(), controller.ListModelCatalog)
		credentialRoute := apiRouter.Group("/credentials")
		credentialRoute.Use(middleware.EphemeralCredentialRateLimit(), middleware.TokenAuth(), middleware.RejectEphemeralCredentialOutsideRelay())
		{
			credentialRoute.POST("/ephemeral", controller.IssueEphemeralCredential)
		}
		apiRouter.GET("/v1/models/info", middleware.Deprecated(modelListDeprecatedSince, modelListSunset, "/models.json"), controller.GetPublicModelList)
		apiRouter.GET("/reset_password", middleware.MailSendRateLimit(), controller.SendPasswordResetEmail)
		apiRouter.POST("/user/reset/v2", middleware.LoginRateLimit(), controller.ResetPasswordV2)
		apiRouter.POST("/stripe/webhook", controller.StripeWebhook)
		apiRouter.POST("/telegram/webhook", controller.TelegramWebhook)
		// Mail links: one-click opt-out (GET confirms, POST applies) and the
		// usage digest's chart image. Both are signed, so no session is needed.
		apiRouter.GET("/mail/unsubscribe", middleware.LookupRateLimit(), controller.MailUnsubscribePage)
		apiRouter.POST("/mail/unsubscribe", middleware.LookupRateLimit(), controller.MailUnsubscribeApply)
		apiRouter.GET("/mail/chart/:file", controller.MailDigestChart)
		apiRouter.GET("/auth/oidc/status", controller.OIDCStatus)
		apiRouter.GET("/auth/oidc/login", middleware.LoginRateLimit(), controller.OIDCLogin)
		apiRouter.GET("/auth/oidc/callback", middleware.LoginRateLimit(), controller.OIDCCallback)
		apiRouter.GET("/auth/oidc/bootstrap", middleware.LoginRateLimit(), controller.OIDCBootstrap)
		// Renders the identity email templates with sample data so they can be
		// reviewed in a browser without sending mail.
		apiRouter.GET("/auth/email-preview/:template", middleware.RootAuth(), controller.PreviewAuthEmail)
		// One email code, both doors: it signs an existing account in and
		// creates one for an address we have never seen.
		apiRouter.POST("/auth/email/start", middleware.MailSendRateLimit(), controller.StartEmailAuth)
		apiRouter.POST("/auth/email/verify", middleware.LoginRateLimit(), controller.VerifyEmailAuth)
		apiRouter.GET("/auth/oauth/:provider/login", middleware.LoginRateLimit(), controller.SocialOAuthLogin)
		apiRouter.GET("/auth/oauth/:provider/callback", middleware.LoginRateLimit(), controller.SocialOAuthCallback)
		// Starring the published source from the site: one GitHub authorization,
		// then the server stars on the visitor's behalf and keeps no token.
		apiRouter.GET("/source/star", controller.SourceStarStatus)
		apiRouter.GET("/source/star/start", middleware.LoginRateLimit(), controller.SourceStarStart)
		apiRouter.GET("/source/star/callback", middleware.LoginRateLimit(), controller.SourceStarCallback)

		// Google One Tap: a server-issued nonce, then the ID token Google gave
		// the page for it. The nonce is asked for on page views, checks no
		// credential and creates nothing, so it stays on the anonymous API
		// floor instead of spending the sign-in budget a password needs.
		apiRouter.GET("/auth/google/one-tap", controller.GoogleOneTapNonce)
		apiRouter.POST("/auth/google/one-tap", middleware.LoginRateLimit(), controller.GoogleOneTapLogin)

		// A personal wallet remains available when shared projects are disabled.
		// The resolver and document handler enforce membership and payer access.
		apiRouter.GET("/project/:id/topups/:topup_id/document", middleware.UserAuth(), controller.GetProjectTopUpDocument)
		projectRoute := apiRouter.Group("/project/:id", middleware.UserAuth(), middleware.ProjectConsoleContext())
		projectRoute.GET("", controller.GetProject)
		projectRoute.PUT("", controller.UpdateProject)
		projectRoute.POST("/dissolve", controller.DissolveProject)
		projectRoute.POST("/leave", controller.LeaveProject)
		projectRoute.GET("/invites", controller.ListProjectInvites)
		projectRoute.POST("/invites", controller.CreateProjectInvite)
		projectRoute.POST("/invites/:iid/resend", controller.ResendProjectInvite)
		projectRoute.POST("/invites/:iid/revoke", controller.RevokeProjectInvite)
		apiRouter.GET("/invite/:token", middleware.LookupRateLimit(), controller.PreviewProjectInvite)
		apiRouter.POST("/invite/:token/accept", middleware.UserAuth(), middleware.AccountActionRateLimit(), controller.AcceptProjectInvite)
		apiRouter.GET("/user/self/stripe/portal", middleware.UserAuth(), controller.ProjectStripePortal)
		projectRoute.GET("/tokens", controller.ListProjectTokens)
		projectRoute.GET("/attention", controller.GetProjectAttention)
		projectRoute.GET("/wallet", controller.GetProjectWallet)
		projectRoute.GET("/topups", controller.ListProjectTopUps)
		projectRoute.GET("/topups/:topup_id", controller.GetProjectTopUp)
		projectRoute.POST("/topups/:topup_id/cancel", controller.CancelProjectTopUp)
		// Auto-reload is the owner's: settings, the Stripe card-save page and
		// its confirmation, and the off switch. The charge itself runs in the
		// worker, never on a request.
		projectRoute.GET("/auto-reload", controller.GetProjectAutoReload)
		projectRoute.PUT("/auto-reload", controller.UpdateProjectAutoReload)
		projectRoute.POST("/auto-reload/setup", middleware.AccountActionRateLimit(), controller.StartProjectAutoReloadSetup)
		projectRoute.POST("/auto-reload/confirm", middleware.AccountActionRateLimit(), controller.ConfirmProjectAutoReloadSetup)
		projectRoute.POST("/auto-reload/disable", controller.DisableProjectAutoReload)
		projectRoute.GET("/my-budget", controller.GetProjectMyBudget)
		projectRoute.GET("/members/:uid/budget-history", controller.GetProjectBudgetHistory)
		projectRoute.GET("/budget-requests", controller.ListProjectBudgetRequests)
		projectRoute.POST("/budget-requests", controller.CreateProjectBudgetRequest)
		projectRoute.POST("/budget-requests/:rid/approve", controller.ApproveProjectBudgetRequest)
		projectRoute.POST("/budget-requests/:rid/reject", controller.RejectProjectBudgetRequest)
		projectRoute.POST("/budget-requests/:rid/withdraw", controller.WithdrawProjectBudgetRequest)
		projectRoute.GET("/members", controller.ListProjectMembers)
		projectRoute.GET("/members/:uid", controller.GetProjectMember)
		projectRoute.PUT("/members/:uid/role", controller.UpdateProjectMemberRole)
		projectRoute.PUT("/members/:uid/status", controller.UpdateProjectMemberStatus)
		projectRoute.PUT("/members/:uid/budget", controller.UpdateProjectMemberBudget)
		projectRoute.DELETE("/members/:uid", controller.RemoveProjectMember)
		projectRoute.POST("/members/:uid/undo-remove", controller.UndoProjectMemberRemoval)

		userRoute := apiRouter.Group("/user")
		{
			userRoute.POST("/login", middleware.LoginRateLimit(), controller.Login)
			userRoute.GET("/logout", controller.Logout)

			selfRoute := userRoute.Group("/")
			selfRoute.Use(middleware.UserAuth())
			{
				selfRoute.GET("/self/onboarding", controller.GetSelfOnboarding)
				selfRoute.POST("/self/onboarding/dismiss", controller.DismissSelfOnboarding)
				selfRoute.GET("/self/identities", controller.GetSelfIdentities)
				selfRoute.GET("/self/username/check", middleware.UsernameCheckRateLimit(), controller.CheckSelfUsername)
				selfRoute.DELETE("/self/identities/:provider", controller.DeleteSelfIdentity)
				selfRoute.GET("/self", controller.GetSelf)
				selfRoute.GET("/models", middleware.Deprecated(modelListDeprecatedSince, modelListSunset, "/api/user/models/catalog"), controller.GetUserModels)
				selfRoute.GET("/models/catalog", controller.ListUserModelCatalog)
				selfRoute.GET("/models/fingerprints", controller.GetUserModelFingerprints)
				selfRoute.PUT("/self", controller.UpdateSelf)
				selfRoute.PUT("/self/language", controller.UpdateSelfLanguage)
				selfRoute.PUT("/self/timezone", controller.UpdateSelfTimezone)
				selfRoute.PUT("/self/mail-prefs", controller.UpdateSelfMailPrefs)
				selfRoute.GET("/self/digest-preview", controller.GetSelfDigestPreview)
				selfRoute.DELETE("/self", controller.DeleteSelf)
				selfRoute.GET("/token", controller.GenerateAccessToken)
				selfRoute.GET("/topup/info", controller.GetTopUpInfo)
				selfRoute.GET("/topup/self", controller.GetUserTopUps)
				selfRoute.GET("/payments/:topup_id", controller.GetOwnPaymentRecord)
				selfRoute.GET("/wallet/ledger", controller.GetUserWalletLedger)
				selfRoute.GET("/wallet/events", controller.GetUserWalletEvents)
				selfRoute.POST("/stripe/pay", middleware.AccountActionRateLimit(), controller.RequestStripePay)
				selfRoute.PUT("/setting", controller.UpdateUserSetting)
				selfRoute.GET("/telegram", controller.GetSelfTelegram)
				selfRoute.POST("/telegram/link", middleware.AccountActionRateLimit(), controller.CreateSelfTelegramLink)
				selfRoute.DELETE("/telegram", controller.DeleteSelfTelegram)
				selfRoute.POST("/email/bind/start", middleware.AccountActionRateLimit(), middleware.MailSendRateLimit(), controller.StartEmailBinding)
				selfRoute.POST("/email/bind", middleware.AccountActionRateLimit(), controller.EmailBind)
				selfRoute.POST("/support/report", middleware.AccountActionRateLimit(), controller.SubmitSupportReport)

			}

			adminRoute := userRoute.Group("/")
			adminRoute.Use(middleware.RootAuth())
			{
				adminRoute.GET("/", controller.GetAllUsers)
				adminRoute.GET("/topup", controller.GetAllTopUps)
				adminRoute.GET("/payment-disputes", controller.AdminListPaymentDisputes)
				adminRoute.POST("/payment-disputes/:topup_id/resolve", controller.AdminResolvePaymentDispute)
				adminRoute.POST("/payments/:topup_id/reconcile-documents", controller.AdminReconcilePaymentDocument)
				adminRoute.POST("/topup/complete", controller.AdminCompleteTopUp)
				adminRoute.GET("/search", controller.SearchUsers)
				adminRoute.GET("/summary", controller.GetUserSummary)
				adminRoute.GET("/lookup", controller.LookupCustomerAccount)
				adminRoute.GET("/:id", controller.GetUser)
				adminRoute.GET("/:id/summary", controller.GetUserAccountSummary)
				adminRoute.GET("/:id/ledger", controller.GetUserWalletLedgerEvents)
				adminRoute.GET("/:id/tokens", controller.GetUserTokens)
				adminRoute.GET("/:id/dashboard", controller.GetUserAccountDashboard)
				adminRoute.GET("/:id/rate_peak", controller.GetUserAccountRatePeak)
				adminRoute.GET("/:id/pending_topups", controller.GetUserPendingTopUps)
				adminRoute.POST("/", controller.CreateUser)
				adminRoute.POST("/manage", controller.ManageUser)
				adminRoute.POST("/:id/quota/adjust", controller.AdjustUserQuota)
				adminRoute.PUT("/", controller.UpdateUser)
				adminRoute.DELETE("/:id", controller.DeleteUser)

			}
		}
		accessAddressRoute := apiRouter.Group("/access-address")
		accessAddressRoute.Use(middleware.RootAuth())
		{
			accessAddressRoute.GET("/", controller.GetAccessAddresses)
			accessAddressRoute.PUT("/", controller.UpdateAccessAddresses)
			accessAddressRoute.PUT("/grant", controller.SetAccessAddressGrant)
		}
		optionRoute := apiRouter.Group("/option")
		optionRoute.Use(middleware.RootAuth())
		{
			optionRoute.GET("/", controller.GetOptions)
			optionRoute.PUT("/", controller.UpdateOption)
		}
		performanceRoute := apiRouter.Group("/performance")
		performanceRoute.Use(middleware.RootAuth())
		{
			performanceRoute.GET("/stats", controller.GetPerformanceStats)
		}
		announcementRoute := apiRouter.Group("/announcements")
		announcementRoute.Use(middleware.UserAuth())
		{
			announcementRoute.GET("", controller.ListAnnouncements)
			announcementRoute.GET("/unseen", controller.ListUnseenAnnouncements)
			announcementRoute.POST("/:id/dismiss", controller.DismissAnnouncement)
		}
		adminConfigRoute := apiRouter.Group("/admin")
		adminConfigRoute.Use(middleware.RootAuth())
		{
			adminConfigRoute.GET("/deployment-status", controller.GetDeploymentStatus)
			adminConfigRoute.POST("/email/test", controller.SendTestEmail)
			adminConfigRoute.POST("/telegram/test", controller.SendTelegramTest)
			adminConfigRoute.POST("/telegram/mute", controller.MuteTelegramOps)
			adminConfigRoute.GET("/announcements", controller.AdminListAnnouncements)
			adminConfigRoute.POST("/announcements", controller.AdminCreateAnnouncement)
			adminConfigRoute.PUT("/announcements/:id", controller.AdminUpdateAnnouncement)
			adminConfigRoute.POST("/announcements/:id/unpublish", controller.AdminUnpublishAnnouncement)
			adminConfigRoute.GET("/audit-logs", controller.AdminListAuditLogs)
			adminConfigRoute.GET("/audit-logs/export", controller.AdminExportAuditLogs)
		}
		// 运营 (root only).
		opsRoute := apiRouter.Group("/ops")
		opsRoute.Use(middleware.RootAuth())
		{
			opsRoute.GET("/gateway-performance", controller.AdminGatewayPerformance)
			opsRoute.GET("/mail/deliveries", controller.AdminListMailDeliveries)
			opsRoute.GET("/mail/deliveries/:id", controller.AdminGetMailDelivery)
			opsRoute.POST("/mail/deliveries/:id/resend", controller.AdminResendMailDelivery)
			opsRoute.POST("/mail/deliveries/:id/copy", controller.AdminCopyMailDelivery)
			opsRoute.POST("/mail/deliveries/:id/regenerate", controller.AdminRegenerateMailDelivery)
			opsRoute.GET("/mail/digest", controller.AdminGetDigestOverview)
			opsRoute.PUT("/mail/digest", controller.AdminSetDigest)
			opsRoute.GET("/mail/digest/preview", controller.AdminPreviewDigest)
			opsRoute.GET("/mail/digest/drafts", controller.AdminListDigestDrafts)
			opsRoute.POST("/mail/digest/drafts", controller.AdminGenerateDigestDrafts)
			opsRoute.POST("/mail/digest/copy", controller.AdminCopyDigest)
		}
		adminSpendBudgetRoute := apiRouter.Group("/admin/spend-budgets")
		adminSpendBudgetRoute.Use(middleware.RootAuth())
		{
			adminSpendBudgetRoute.GET("", controller.ListSpendBudgets)
			adminSpendBudgetRoute.POST("", controller.SaveSpendBudget)
			adminSpendBudgetRoute.GET("/alerts", controller.ListSpendBudgetAlerts)
			adminSpendBudgetRoute.PUT("/:id", controller.SaveSpendBudget)
			adminSpendBudgetRoute.DELETE("/:id", controller.DeleteSpendBudget)
		}
		adminHealthRoute := apiRouter.Group("/admin/health")
		adminHealthRoute.Use(middleware.RootAuth())
		{
			adminHealthRoute.GET("", controller.GetAdminHealth)
		}
		// Channel health is user-facing: a workspace member sees the lanes
		// their own models run on. The handler widens the projection for
		// admins rather than there being a second route, so both audiences
		// read the same aggregate.
		channelHealthRoute := apiRouter.Group("/channel_health")
		channelHealthRoute.Use(middleware.UserOrTokenAuth())
		{
			channelHealthRoute.GET("", controller.GetChannelHealth)
			// Supply decisions are operator-only: a member reading this page
			// sees lane status, never the pool behind it, let alone its shape.
			channelHealthRoute.PUT("/route_role", middleware.RootAuth(), controller.UpdateChannelHealthRouteRole)
			channelHealthRoute.POST("/route_retreat/clear", middleware.RootAuth(), controller.ClearChannelHealthRouteRetreat)
		}
		channelRoute := apiRouter.Group("/channel")
		channelRoute.Use(middleware.RootAuth())
		{
			channelRoute.GET("/models", controller.ChannelListModels)
			channelRoute.GET("/:id", controller.GetChannel)
			channelRoute.POST("/:id/key", middleware.SecretRevealRateLimit(), middleware.DisableCache(), controller.GetChannelKey)
			channelRoute.GET("/test", controller.TestAllChannels)
			channelRoute.GET("/test/:id", controller.TestChannel)
			channelRoute.POST("/:id/probe", controller.ProbeChannelForHealth)
			channelRoute.POST("/", controller.AddChannel)
			channelRoute.PUT("/", controller.UpdateChannel)
			channelRoute.PUT("/:id/status", controller.UpdateChannelStatusById)
			channelRoute.DELETE("/:id", controller.DeleteChannel)
			channelRoute.GET("/fetch_models/:id", controller.FetchUpstreamModels)
			channelRoute.POST("/fetch_models", controller.FetchModels)
		}
		tokenRoute := apiRouter.Group("/token")
		tokenRoute.Use(middleware.UserAuth())
		{
			tokenRoute.GET("/options", controller.GetTokenOptions)
			tokenRoute.GET("/", controller.GetAllTokens)
			tokenRoute.GET("/search", controller.SearchTokens)
			tokenRoute.POST("/inspect", controller.InspectTokenUsage)
			tokenRoute.GET("/:id", controller.GetToken)
			tokenRoute.POST("/:id/reveal", middleware.SecretRevealRateLimit(), controller.RevealTokenKey)
			tokenRoute.GET("/:id/secret", middleware.SecretRevealRateLimit(), controller.RevealTokenKey)
			tokenRoute.POST("/:id/rotate", middleware.SecretRevealRateLimit(), controller.RotateProjectToken)
			tokenRoute.POST("/", controller.AddToken)
			tokenRoute.PUT("/", controller.UpdateToken)
			tokenRoute.DELETE("/:id", controller.DeleteToken)
			tokenRoute.POST("/batch", controller.DeleteTokenBatch)
		}

		filesRoute := apiRouter.Group("/files")
		filesRoute.Use(middleware.UserAuth())
		{
			filesRoute.GET("", filecontroller.ConsoleList)
			filesRoute.POST("", filecontroller.ConsoleUpload)
			filesRoute.DELETE("/:id", filecontroller.ConsoleDelete)
			filesRoute.GET("/:id/content", filecontroller.ConsoleContent)
		}

		usageRoute := apiRouter.Group("/usage")
		{
			usageRoute.POST("/exports/estimate", middleware.UserAuth(), controller.EstimateUsageExport)
			usageRoute.POST("/exports", middleware.UserAuth(), controller.CreateUsageExport)
			usageRoute.GET("/exports", middleware.UserAuth(), controller.ListUsageExports)
			usageRoute.POST("/exports/:id/cancel", middleware.UserAuth(), controller.CancelUsageExport)
			usageRoute.POST("/exports/:id/retry", middleware.UserAuth(), controller.RetryUsageExport)
			usageRoute.POST("/exports/:id/rerun", middleware.UserAuth(), controller.RerunUsageExport)
			usageRoute.DELETE("/exports/:id", middleware.UserAuth(), controller.DeleteUsageExport)
			usageRoute.GET("/exports/:id/download", middleware.UserAuth(), controller.DownloadUsageExport)
			usageRoute.GET("/export-schedule", middleware.UserAuth(), controller.GetUsageExportSchedule)
			usageRoute.PUT("/export-schedule", middleware.UserAuth(), controller.PutUsageExportSchedule)
			usageRoute.GET("/summary", middleware.TokenAuth(), middleware.RejectEphemeralCredentialOutsideRelay(), controller.GetUsageSummary)
			usageRoute.GET("/requests/:request_id", middleware.TokenAuth(), middleware.RejectEphemeralCredentialOutsideRelay(), controller.GetUsageRequestDetail)
		}

		logRoute := apiRouter.Group("/log")
		logRoute.GET("/", middleware.RootAuth(), controller.GetAllLogs)
		logRoute.GET("/tasks", middleware.RootAuth(), controller.GetAllTasks)
		logRoute.GET("/capture/:request_id", middleware.RootAuth(), controller.AdminExchange)
		logRoute.POST("/capture/:request_id/export/:index", middleware.RootAuth(), controller.AdminExchange)
		logRoute.DELETE("/capture/:request_id", middleware.RootAuth(), controller.AdminExchange)
		logRoute.DELETE("/", middleware.RootAuth(), controller.DeleteHistoryLogs)
		logRoute.GET("/stat", middleware.RootAuth(), controller.GetLogsStat)
		logRoute.GET("/facets", middleware.RootAuth(), controller.GetLogFacets)
		logRoute.GET("/self/facets", middleware.UserAuth(), controller.GetSelfLogFacets)
		logRoute.GET("/self/stat", middleware.UserAuth(), controller.GetLogsSelfStat)
		logRoute.GET("/sessions", middleware.RootAuth(), controller.GetAllLogSessions)
		logRoute.GET("/sessions/facets", middleware.RootAuth(), controller.GetLogSessionFacets)
		logRoute.GET("/sessions/:session_id", middleware.RootAuth(), controller.GetAllLogSessionDetail)
		logRoute.GET("/search", middleware.RootAuth(), controller.SearchAllLogs)
		logRoute.GET("/self", middleware.UserAuth(), controller.GetUserLogs)
		logRoute.GET("/self/tasks", middleware.UserAuth(), controller.GetUserTasks)
		logRoute.GET("/self/sessions", middleware.UserAuth(), controller.GetUserLogSessions)
		logRoute.GET("/self/sessions/facets", middleware.UserAuth(), controller.GetSelfLogSessionFacets)
		logRoute.GET("/self/sessions/:session_id", middleware.UserAuth(), controller.GetUserLogSessionDetail)
		logRoute.GET("/self/search", middleware.UserAuth(), controller.SearchUserLogs)

		dataRoute := apiRouter.Group("/data")
		dataRoute.GET("/dashboard", middleware.UserAuth(), controller.GetUserDashboardUsage)
		dataRoute.GET("/overview", middleware.UserAuth(), controller.GetOverview)
		dataRoute.GET("/dashboard/self", middleware.UserAuth(), controller.GetSelfDashboardUsage)
		dataRoute.GET("/export", middleware.UserAuth(), controller.ExportUserUsage)

		groupRoute := apiRouter.Group("/group")
		groupRoute.Use(middleware.RootAuth())
		{
			groupRoute.GET("/", controller.GetGroups)
		}

		// 专属折扣: negotiated discounts off the official price that a set of
		// customers share (see model.PricePlan).
		pricePlanRoute := apiRouter.Group("/price-plans")
		pricePlanRoute.Use(middleware.RootAuth())
		{
			pricePlanRoute.GET("", controller.ListPricePlans)
			pricePlanRoute.POST("", controller.CreatePricePlan)
			pricePlanRoute.GET("/costs", controller.PricePlanCosts)
			pricePlanRoute.GET("/standard/:lane", controller.GetStandardPrices)
			pricePlanRoute.PUT("/standard/:lane", controller.SaveStandardPrices)
			pricePlanRoute.GET("/:id", controller.GetPricePlan)
			pricePlanRoute.PUT("/:id", controller.UpdatePricePlan)
			pricePlanRoute.DELETE("/:id", controller.DeletePricePlan)
			pricePlanRoute.POST("/:id/members", controller.AddPricePlanMember)
			pricePlanRoute.DELETE("/:id/members/:user", controller.RemovePricePlanMember)
		}

		prefillGroupRoute := apiRouter.Group("/prefill_group")
		prefillGroupRoute.Use(middleware.RootAuth())
		{
			prefillGroupRoute.GET("/", controller.GetPrefillGroups)
			prefillGroupRoute.POST("/", controller.CreatePrefillGroup)
			prefillGroupRoute.PUT("/", controller.UpdatePrefillGroup)
			prefillGroupRoute.DELETE("/:id", controller.DeletePrefillGroup)
		}

		vendorRoute := apiRouter.Group("/vendors")
		vendorRoute.Use(middleware.RootAuth())
		{
			vendorRoute.GET("/", controller.GetAllVendors)
			vendorRoute.POST("/", controller.CreateVendorMeta)
			vendorRoute.PUT("/", controller.UpdateVendorMeta)
		}

		modelsRoute := apiRouter.Group("/models")
		modelsRoute.Use(func(c *gin.Context) {
			if id := c.Param("id"); id != "" {
				if _, err := strconv.Atoi(id); err != nil {
					httperr.Abort(c, types.Err(types.ErrorCodeEndpointNotSupported, types.D{"path": c.Request.Method + " " + c.Request.URL.Path}))
					return
				}
			}
			c.Next()
		}, middleware.RootAuth())
		{
			modelsRoute.GET("/missing", controller.GetMissingModels)
			modelsRoute.GET("/", controller.GetAllModelsMeta)
			modelsRoute.GET("/search", controller.SearchModelsMeta)
			modelsRoute.GET("/:id", controller.GetModelMeta)
			modelsRoute.POST("/", controller.CreateModelMeta)
			modelsRoute.PUT("/", controller.UpdateModelMeta)
			modelsRoute.DELETE("/:id", controller.DeleteModelMeta)
		}

		// 模型运营 console. Joins the layers the two tabs need (模型 × 对外档位 ×
		// 来源池 on one side, the 来源 ledger on the other) so the page makes a
		// bounded number of requests instead of fanning out per row.
		modelOpsRoute := apiRouter.Group("/model_ops")
		modelOpsRoute.Use(middleware.RootAuth())
		{
			modelOpsRoute.GET("/fingerprints", controller.GetFingerprints)
			modelOpsRoute.GET("/fingerprints/detail", controller.GetFingerprintDetail)
			modelOpsRoute.POST("/fingerprints/run", controller.RunFingerprint)
			modelOpsRoute.GET("/sources", controller.GetModelOpsSources)
			modelOpsRoute.GET("/sources/count", controller.GetModelOpsSourceCount)
			modelOpsRoute.GET("/pools", controller.GetModelOpsPools)
			modelOpsRoute.GET("/spend", controller.GetModelOpsSpend)
			modelOpsRoute.PUT("/pool_weight", controller.UpdateModelOpsPoolWeight)
			modelOpsRoute.PUT("/pool_weight/batch", controller.BatchUpdateModelOpsPoolWeight)
			modelOpsRoute.PUT("/models/tier_config", controller.SaveModelOpsTierConfig)
			modelOpsRoute.PUT("/models/status", controller.BatchUpdateModelOpsStatus)
			modelOpsRoute.POST("/sources/:id/go_live", controller.GoLiveModelOpsSource)
			modelOpsRoute.GET("/sources/:id/observation", controller.GetModelOpsSourceObservation)
			modelOpsRoute.GET("/sources/:id/quota_monitor", controller.GetModelOpsSourceQuotaMonitor)
			modelOpsRoute.POST("/sources/test_quota_status", controller.TestModelOpsQuotaStatus)
			modelOpsRoute.POST("/sources/:id/remove_models", controller.RemoveModelOpsSourceModels)
			// 档位 are edited from 模型运营, alongside the prices they carry.
			modelOpsRoute.GET("/lanes", controller.GetChannelLanes)
			modelOpsRoute.POST("/lanes", middleware.RootAuth(), controller.SaveChannelLane)
			modelOpsRoute.PUT("/lanes/:slug", middleware.RootAuth(), controller.SaveChannelLane)
			modelOpsRoute.PUT("/lanes/:slug/enabled", middleware.RootAuth(), controller.SetChannelLaneEnabled)
			modelOpsRoute.DELETE("/lanes/:slug", middleware.RootAuth(), controller.DeleteChannelLane)
		}

		// 资料更新: model facts from models.dev, the review queue, and the
		// maker order every catalog reads.
		modelInfoRoute := apiRouter.Group("/model_info")
		modelInfoRoute.Use(middleware.RootAuth())
		{
			modelInfoRoute.GET("/reviews", controller.GetModelInfoReviews)
			modelInfoRoute.GET("/reviews/count", controller.GetModelInfoReviewCount)
			modelInfoRoute.POST("/reviews/first_run/accept", controller.AcceptAllModelInfoFirstRun)
			modelInfoRoute.POST("/reviews/:id/:action", controller.ResolveModelInfoReview)
			modelInfoRoute.POST("/sync", controller.RunModelInfoSyncNow)
			modelInfoRoute.GET("/lookup", controller.LookupModelInfo)
			modelInfoRoute.GET("/makers", controller.GetModelMakers)
			modelInfoRoute.PUT("/makers", controller.UpdateModelMakerOrder)
		}

		for _, register := range apiRoutes {
			register(apiRouter)
		}
	}
}

// Two model lists left over from older pages: the public model info list and
// the session's bare model names. Both answer until the sunset date; the
// changelog announces it.
var (
	modelListDeprecatedSince = time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	modelListSunset          = time.Date(2027, 3, 6, 0, 0, 0, 0, time.UTC)
)
