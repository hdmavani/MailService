package http

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/cftoken"
	"github.com/hdmavani/MailService/internal/config"
	"github.com/hdmavani/MailService/internal/contact"
	"github.com/hdmavani/MailService/internal/domain"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/filter"
	"github.com/hdmavani/MailService/internal/importer"
	"github.com/hdmavani/MailService/internal/inbound"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/mailstore"
	"github.com/hdmavani/MailService/internal/maintenance"
	"github.com/hdmavani/MailService/internal/mobileapp"
	"github.com/hdmavani/MailService/internal/parser"
	"github.com/hdmavani/MailService/internal/security"
	"github.com/hdmavani/MailService/internal/settings"
	"github.com/hdmavani/MailService/internal/signature"
	"github.com/hdmavani/MailService/internal/tag"
	"github.com/hdmavani/MailService/internal/templates"
	"github.com/hdmavani/MailService/internal/update"
	"github.com/hdmavani/MailService/internal/user"
	"github.com/hdmavani/MailService/internal/webhook"
	"github.com/hdmavani/MailService/pkg/logger"
)

// Server encapsulates the HTTP server and its dependencies
type Server struct {
	config        *config.Config
	logger        *logger.Logger
	emailRepo     *email.Repository
	userRepo      *user.Repository
	domainRepo    *domain.Repository
	settingsRepo  *settings.Repository
	mailboxRepo   *mailbox.Repository
	templateRepo  *templates.Repository
	tagRepo       *tag.Repository // each account's tags and the mail they are on
	contactRepo   *contact.Repository
	signatureRepo *signature.Repository
	filter        *filter.Filter // files arriving mail under Spam or Promotions
	tokenRepo     *apitoken.Repository
	cfTokens      *cftoken.Store // saved Cloudflare tokens, encrypted
	authService   *auth.Service
	mailStore     *mailstore.Store
	cfIPChecker   *security.CloudflareIPChecker
	hmacVerifier  *security.HMACVerifier
	web           http.Handler         // the dashboard; every path no route claims
	android       *mobileapp.Android   // the Android app offered for download, if built in
	maintenance   *maintenance.Service // backups and retention (SetMaintenance)
	webhooks      *webhook.Service     // endpoints told when mail arrives (SetWebhooks); nil: none
	updater       *update.Service      // the version and updates (SetUpdater); nil: "dev", no updates
	httpServer    *http.Server

	// Open dashboards told of new mail at once (GET /api/events)
	events *eventHub

	// Messages each agent token may send per window (see limitAgentSends)
	agentSends *security.AttemptLimiter

	// newResend makes the client an import reads Resend with; tests swap it
	newResend func(key string) *importer.Resend
}

// New creates a new HTTP server instance
func New(
	cfg *config.Config,
	log *logger.Logger,
	emailRepo *email.Repository,
	userRepo *user.Repository,
	domainRepo *domain.Repository,
	settingsRepo *settings.Repository,
	mailboxRepo *mailbox.Repository,
	templateRepo *templates.Repository,
	tagRepo *tag.Repository,
	contactRepo *contact.Repository,
	signatureRepo *signature.Repository,
	blocklist *filter.Blocklist,
	tokenRepo *apitoken.Repository,
	cfTokens *cftoken.Store,
	authService *auth.Service,
	mailStore *mailstore.Store,
	cfIPChecker *security.CloudflareIPChecker,
	hmacVerifier *security.HMACVerifier,
	web http.Handler,
) *Server {
	return &Server{
		config:        cfg,
		logger:        log,
		emailRepo:     emailRepo,
		userRepo:      userRepo,
		domainRepo:    domainRepo,
		settingsRepo:  settingsRepo,
		mailboxRepo:   mailboxRepo,
		templateRepo:  templateRepo,
		tagRepo:       tagRepo,
		contactRepo:   contactRepo,
		signatureRepo: signatureRepo,
		filter:        &filter.Filter{Blocks: blocklist},
		tokenRepo:     tokenRepo,
		cfTokens:      cfTokens,
		authService:   authService,
		mailStore:     mailStore,
		cfIPChecker:   cfIPChecker,
		hmacVerifier:  hmacVerifier,
		agentSends:    security.NewAttemptLimiter(maxAgentSends, agentSendWindow),
		web:           web,
		newResend:     importer.NewResend,
		events:        newEventHub(),
	}
}

// Routes builds the HTTP handler with all routes and middleware
func (s *Server) Routes() http.Handler {
	router := chi.NewRouter()

	// Global middleware. Addresses are resolved first, from trusted proxies
	// only, so everything after sees the same client address.
	router.Use(s.cfIPChecker.ResolveAddresses)
	router.Use(securityHeaders)
	router.Use(s.requestLogger)
	router.Use(s.panicRecovery)

	// The dashboard is served from this same origin, so there are no CORS
	// headers: browsers refuse cross-site calls to the API. Every path the
	// routes below don't claim belongs to the dashboard, except under /api,
	// where an unknown path stays a plain 404.
	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if s.web == nil || r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		s.web.ServeHTTP(w, r)
	})

	// Health check (no auth required)
	router.Get("/health", s.handleHealth)

	// Auth API
	authHandler := auth.NewHandler(s.authService, s.logger)
	router.Post("/api/login", authHandler.HandleLogin)
	router.Post("/api/logout", authHandler.HandleLogout)

	// The mobile apps this server offers, and the Android download (no auth:
	// the sign-in page links them)
	router.Get("/api/apps", s.handleListApps)
	// The service's name and sign-in picture (no auth: the sign-in page
	// shows them)
	router.Get("/api/branding", s.handleGetBranding)
	router.Get("/api/branding/background", s.handleGetBackground)
	router.Get(AndroidDownloadPath, s.handleDownloadAndroid)
	router.Head(AndroidDownloadPath, s.handleDownloadAndroid)

	// Inbound email API (Cloudflare IP validation required)
	router.Group(func(r chi.Router) {
		r.Use(s.cfIPChecker.Middleware)

		// Inbound email handler
		inboundHandler := inbound.NewHandler(
			s.config,
			s.logger,
			s.emailRepo,
			s.domainRepo,
			s.mailStore,
			parser.ParseHeaders,
			s.hmacVerifier,
			s.mailboxRepo.OwnerOf,
			s.classify,
		)
		inboundHandler.OnStored(s.mailStored)
		r.Post("/api/inbound/email", inboundHandler.Handle)
	})

	// Account API. Callers sign in with a dashboard session (JWT) or an
	// agent token. Users see the mail of their own addresses; admins see
	// every message. Agent tokens reach only the routes whose scope they
	// carry, with a plain user's rights (see auth.authenticateToken);
	// everything else is SessionOnly.
	router.Group(func(r chi.Router) {
		r.Use(s.authService.Middleware)

		// Reading mail
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireScope(apitoken.ScopeRead))
			r.Get("/api/me", s.handleGetMe)
			r.Get("/api/emails", s.handleListEmails)
			r.Get("/api/emails/unread-count", s.handleUnreadCount)
			// Inboxes the account reads (every address, for admins)
			r.Get("/api/inboxes", s.handleListInboxes)
			r.Get("/api/emails/{id}", s.handleGetEmail)
			r.Get("/api/emails/{id}/raw", s.handleGetRawEmail)
			// A message decoded for the mobile apps, and its attachments
			r.Get("/api/emails/{id}/content", s.handleGetEmailContent)
			r.Get("/api/emails/{id}/attachments/{index}", s.handleGetAttachment)
			r.Get("/api/emails/{id}/thread", s.handleGetThread)
			// Domains the account can use (all of them, for admins)
			r.Get("/api/domains", s.handleListDomains)
			// The account's own tags
			r.Get("/api/tags", s.handleListTags)
			// The account's address book, to find who to write to
			r.Get("/api/contacts", s.handleListContacts)
		})

		// Changing flags and folders
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireScope(apitoken.ScopeModify))
			r.Delete("/api/emails/{id}", s.handleDeleteEmail)
			r.Post("/api/emails/{id}/archive", s.handleArchiveEmail)
			r.Post("/api/emails/{id}/restore", s.handleRestoreEmail)
			// Filing: Spam, Promotions, or back to the inbox
			r.Post("/api/emails/{id}/spam", s.handleFileEmail(email.FlagSpam))
			r.Post("/api/emails/{id}/promotion", s.handleFileEmail(email.FlagPromotion))
			r.Post("/api/emails/{id}/inbox", s.handleFileEmail(""))
			r.Post("/api/emails/{id}/read", s.handleMarkRead)
			r.Delete("/api/emails/{id}/read", s.handleMarkUnread)
			// Favorites and tags, the account's own marks on a message
			r.Post("/api/emails/{id}/favorite", s.handleSetFavorite(true))
			r.Delete("/api/emails/{id}/favorite", s.handleSetFavorite(false))
			r.Post("/api/emails/{id}/tags/{tag}", s.handleTagEmail(true))
			r.Delete("/api/emails/{id}/tags/{tag}", s.handleTagEmail(false))
			// An agent may add a tag to file mail under; renaming and
			// deleting tags is for people (below)
			r.Post("/api/tags", s.handleCreateTag)
		})

		// Drafts and sending
		r.With(auth.RequireScope(apitoken.ScopeDraft)).Post("/api/emails/draft", s.handleSaveDraft)
		r.With(auth.RequireScope(apitoken.ScopeSend), s.limitAgentSends).Post("/api/emails/send", s.handleSendEmail)
		r.With(auth.RequireScope(apitoken.ScopeSend)).Post("/api/emails/{id}/cancel-send", s.handleCancelSend)

		// MCP endpoint for agent harnesses; each tool checks its own scope
		r.Post("/api/mcp", s.handleMCP)

		// People only: no agent token reaches these
		r.Group(func(r chi.Router) {
			r.Use(auth.SessionOnly)

			// New mail as it arrives, for open dashboards (Server-Sent Events)
			r.Get("/api/events", s.handleEvents)
			// The admins' announcement, shown above the mail
			r.Get("/api/banner", s.handleGetBanner)
			// Which version of MailService this server runs
			r.Get("/api/about", s.handleAbout)

			// Current account
			r.Patch("/api/me", s.handleUpdateMe)
			r.Post("/api/user/password", s.handleUpdatePassword)

			// Two-step sign-in with an authenticator app
			r.Get("/api/me/two-factor", s.handleTwoFactorStatus)
			r.Post("/api/me/two-factor/setup", s.handleTwoFactorSetup)
			r.Post("/api/me/two-factor/enable", s.handleTwoFactorEnable)
			r.Post("/api/me/two-factor/disable", s.handleTwoFactorDisable)
			r.Post("/api/me/two-factor/recovery-codes", s.handleTwoFactorRecoveryCodes)

			r.Delete("/api/emails/{id}/permanent", s.handleDeletePermanently)

			// Agent access tokens of the signed-in account
			r.Get("/api/tokens", s.handleListTokens)
			r.Post("/api/tokens", s.handleCreateToken)
			r.Delete("/api/tokens/{id}", s.handleRevokeToken)

			// Senders the account blocked; their mail is filed under Spam
			r.Get("/api/blocked-senders", s.handleListBlocked)
			r.Post("/api/blocked-senders", s.handleBlockSender)
			r.Delete("/api/blocked-senders/{id}", s.handleUnblockSender)
			r.Get("/api/rules", s.handleListRules)
			r.Post("/api/rules", s.handleCreateRule)
			r.Post("/api/rules/reorder", s.handleReorderRules)
			r.Put("/api/rules/{id}", s.handleUpdateRule)
			r.Delete("/api/rules/{id}", s.handleDeleteRule)
			r.Post("/api/rules/{id}/run", s.handleRunRule)
			// Endpoints told when mail arrives (internal/webhook)
			r.Get("/api/webhooks", s.handleListWebhooks)
			r.Post("/api/webhooks", s.handleCreateWebhook)
			r.Put("/api/webhooks/{id}", s.handleUpdateWebhook)
			r.Delete("/api/webhooks/{id}", s.handleDeleteWebhook)
			r.Post("/api/webhooks/{id}/test", s.handleTestWebhook)
			r.Get("/api/webhooks/{id}/deliveries", s.handleWebhookDeliveries)

			// Renaming, recoloring and deleting tags
			r.Put("/api/tags/{id}", s.handleUpdateTag)
			r.Delete("/api/tags/{id}", s.handleDeleteTag)

			// Saving, changing and deleting contacts
			r.Post("/api/contacts", s.handleCreateContact)
			r.Put("/api/contacts/{id}", s.handleUpdateContact)
			r.Delete("/api/contacts/{id}", s.handleDeleteContact)
			// The account's signatures, one per address it sends as
			r.Get("/api/signatures", s.handleListSignatures)
			r.Put("/api/signatures", s.handleSetSignature)

			// Message templates
			r.Get("/api/templates", s.handleListTemplates)
			r.Post("/api/templates", s.handleCreateTemplate)
			r.Put("/api/templates/{id}", s.handleUpdateTemplate)
			r.Delete("/api/templates/{id}", s.handleDeleteTemplate)

			// Operator API
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireAdmin)

				// Domain management
				r.Post("/api/domains", s.handleCreateDomain)
				r.Put("/api/domains/{id}", s.handleUpdateDomain)
				r.Delete("/api/domains/{id}", s.handleDeleteDomain)
				// Cloudflare setup, with a pasted token or a saved one
				r.Post("/api/domains/{id}/cloudflare", s.handleConnectCloudflare)
				r.Get("/api/domains/{id}/cloudflare/token", s.handleMatchCloudflareToken)
				r.Get("/api/cloudflare/tokens", s.handleListCloudflareTokens)
				r.Get("/api/cloudflare/tokens/{id}/zones", s.handleListCloudflareZones)
				r.Get("/api/cloudflare/tokens/{id}/zones/{zone}/email", s.handleInspectCloudflareZone)
				r.Post("/api/domains/cloudflare", s.handleAddCloudflareDomain)
				r.Post("/api/cloudflare/tokens", s.handleSaveCloudflareToken)
				r.Delete("/api/cloudflare/tokens/{id}", s.handleDeleteCloudflareToken)

				// Settings Management
				r.Get("/api/settings", s.handleGetSettings)
				r.Post("/api/settings", s.handleUpdateSettings)

				// Accounts
				r.Get("/api/admin/users", s.handleAdminListUsers)
				r.Post("/api/admin/users", s.handleAdminCreateUser)
				r.Patch("/api/admin/users/{id}", s.handleAdminUpdateUser)
				r.Post("/api/admin/users/{id}/password", s.handleAdminResetPassword)
				r.Delete("/api/admin/users/{id}/two-factor", s.handleAdminDisableTwoFactor)
				r.Delete("/api/admin/users/{id}", s.handleAdminDeleteUser)

				// Inboxes, held by an account or by no one (admins manage those)
				r.Post("/api/admin/inboxes", s.handleAdminCreateInbox)

				// Addresses a user reads and sends as
				r.Post("/api/admin/users/{id}/mailboxes", s.handleAdminAssignMailbox)
				r.Delete("/api/admin/mailboxes/{address}", s.handleAdminRemoveMailbox)

				// Importing mail from another provider
				r.Post("/api/admin/import/eml", s.handleImportEML)
				r.Get("/api/admin/import/resend/keys", s.handleResendKeys)
				r.Post("/api/admin/import/resend/list", s.handleResendList)
				r.Post("/api/admin/import/resend/email", s.handleResendImport)

				// Every account's agent tokens
				r.Get("/api/admin/tokens", s.handleAdminListTokens)
				r.Delete("/api/admin/tokens/{id}", s.handleAdminRevokeToken)

				// Backups and retention
				r.Get("/api/admin/backups", s.handleBackupStatus)
				r.Post("/api/admin/backups", s.handleBackupNow)
				r.Get("/api/admin/backups/archive", s.handleBackupArchive)
				r.Get("/api/admin/backups/{name}", s.handleBackupDownload)
				r.Put("/api/admin/retention", s.handleSetRetention)

				// The service's name, sign-in picture and announcement
				r.Put("/api/admin/branding", s.handleSetBranding)
				r.Put("/api/admin/branding/background", s.handleSetBackground)
				r.Delete("/api/admin/branding/background", s.handleDeleteBackground)

				// Counts for the statistics page
				r.Get("/api/admin/stats", s.handleAdminStats)

				// New releases, installed by the root updater (internal/update)
				r.Get("/api/admin/update", s.handleUpdateStatus)
				r.Post("/api/admin/update/check", s.handleUpdateCheck)
				r.Post("/api/admin/update/install", s.handleUpdateInstall)
				r.Put("/api/admin/update/auto", s.handleUpdateAuto)

				// The server-wide block list: matching arriving mail goes under Spam
				r.Get("/api/admin/blocklist", s.handleListServerBlocks)
				r.Post("/api/admin/blocklist", s.handleAddServerBlock)
				r.Delete("/api/admin/blocklist/{id}", s.handleRemoveServerBlock)
			})
		})
	})

	// MCP over Streamable HTTP has an optional GET stream this server doesn't offer
	router.Get("/api/mcp", mcpMethodNotAllowed)
	router.Delete("/api/mcp", mcpMethodNotAllowed)

	return router
}

// Start initializes routes and starts the HTTP server
func (s *Server) Start() error {
	// Create HTTP server
	addr := fmt.Sprintf("%s:%d", s.config.Server.Host, s.config.Server.Port)
	s.httpServer = &http.Server{
		Addr:         addr,
		Handler:      s.Routes(),
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	s.logger.Info("starting HTTP server", "addr", addr)

	// Start server (blocking)
	if err := s.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("server error: %w", err)
	}

	return nil
}

// Shutdown gracefully shuts down the HTTP server
func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.Info("shutting down HTTP server")
	// Event streams never go idle on their own; end them so Shutdown can
	s.events.close()
	return s.httpServer.Shutdown(ctx)
}

// handleHealth returns server health status
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"ok"}`))
}
