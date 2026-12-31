package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	"github.com/Wei-Shaw/sub2api/internal/sourcesbilling"
	"github.com/Wei-Shaw/sub2api/internal/sourcescredits"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinvoices"
	"github.com/Wei-Shaw/sub2api/internal/sourcesnotifications"
	"github.com/Wei-Shaw/sub2api/internal/sourcesrebates"
	"github.com/Wei-Shaw/sub2api/internal/sourcesstatus"
	"github.com/Wei-Shaw/sub2api/internal/sourcestickets"
)

// AdminHandlers contains all admin-related HTTP handlers
type AdminHandlers struct {
	Dashboard              *admin.DashboardHandler
	User                   *admin.UserHandler
	Group                  *admin.GroupHandler
	Account                *admin.AccountHandler
	Announcement           *admin.AnnouncementHandler
	DataManagement         *admin.DataManagementHandler
	Backup                 *admin.BackupHandler
	OAuth                  *admin.OAuthHandler
	OpenAIOAuth            *admin.OpenAIOAuthHandler
	GeminiOAuth            *admin.GeminiOAuthHandler
	AntigravityOAuth       *admin.AntigravityOAuthHandler
	GrokOAuth              *admin.GrokOAuthHandler
	CNProvider             *admin.CNProviderHandler
	Proxy                  *admin.ProxyHandler
	Redeem                 *admin.RedeemHandler
	Promo                  *admin.PromoHandler
	Setting                *admin.SettingHandler
	Ops                    *admin.OpsHandler
	System                 *admin.SystemHandler
	Subscription           *admin.SubscriptionHandler
	Usage                  *admin.UsageHandler
	UserAttribute          *admin.UserAttributeHandler
	ErrorPassthrough       *admin.ErrorPassthroughHandler
	TLSFingerprintProfile  *admin.TLSFingerprintProfileHandler
	Plugin                 *admin.PluginHandler
	APIKey                 *admin.AdminAPIKeyHandler
	ScheduledTest          *admin.ScheduledTestHandler
	Channel                *admin.ChannelHandler
	ChannelMonitor         *admin.ChannelMonitorHandler
	ChannelMonitorTemplate *admin.ChannelMonitorRequestTemplateHandler
	ContentModeration      *admin.ContentModerationHandler
	PromptAudit            *securityaudit.PromptAdminHandler
	Payment                *admin.PaymentHandler
	Affiliate              *admin.AffiliateHandler
	Compliance             *admin.ComplianceHandler
	AuditLog               *admin.AuditLogHandler
}

// Handlers contains all HTTP handlers
type Handlers struct {
	Teams             *SourcesTeamsHandler
	Billing           *sourcesbilling.Handler
	Diagnostics       *sourcesdiagnostics.Handler
	Inflight          *sourcesinflight.Store
	Rebates           *sourcesrebates.Handler
	OfficialStatus    *sourcesstatus.Handler
	Notifications     *sourcesnotifications.Handler
	Tickets           *sourcestickets.Handler
	Invoices          *sourcesinvoices.Handler
	InvoiceCredits    *sourcescredits.Handler
	Auth              *AuthHandler
	User              *UserHandler
	MCPOAuth          *MCPOAuthHandler
	APIKey            *APIKeyHandler
	Usage             *UsageHandler
	UpstreamRejection *UpstreamRejectionHandler
	Redeem            *RedeemHandler
	Subscription      *SubscriptionHandler
	Announcement      *AnnouncementHandler
	ChannelMonitor    *ChannelMonitorUserHandler
	ChannelMonitorV2  *ChannelMonitorV2Handler
	Admin             *AdminHandlers
	Gateway           *GatewayHandler
	OpenAIGateway     *OpenAIGatewayHandler
	Setting           *SettingHandler
	Totp              *TotpHandler
	Passkey           *PasskeyHandler
	Payment           *PaymentHandler
	PaymentWebhook    *PaymentWebhookHandler
	AvailableChannel  *AvailableChannelHandler
	ModelPlaza        *ModelPlazaHandler
	AsyncImage        *AsyncImageHandler
	BatchImage        *BatchImageHandler
}

// BuildInfo contains build-time information
type BuildInfo struct {
	Version   string
	BuildType string // "source" for manual builds, "release" for CI builds
}
