package routes

import (
	"encoding/json"
	"meerkat/api"
	"meerkat/carddav"
	"meerkat/config"
	"meerkat/controllers"
	"meerkat/metrics"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/services"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterRoutes(router *gin.Engine, cfg *config.Config, db *gorm.DB, oidcProvider *services.OIDCProvider) {
	// Prometheus metrics: off by default. With METRICS_ADDR set they are served on that
	// separate listener (see main.go) and not here.
	if cfg.MetricsEnabled && cfg.MetricsAddr == "" {
		router.GET("/metrics", gin.WrapH(metrics.Handler(metrics.Default, cfg.MetricsToken)))
	}

	// Health check endpoint (no versioning, standard practice)
	router.GET("/health", controllers.HealthCheck)

	// Calendar feed (ICS). Public on purpose: calendar apps cannot send cookies or
	// headers, so the unguessable token in the path is the only credential. Outside
	// /api/v1, whose path parameters are all row ids.
	router.GET(middleware.IcsFeedRoute, middleware.APIRateLimitMiddleware(), controllers.ServeIcsFeed)
	router.HEAD(middleware.IcsFeedRoute, middleware.APIRateLimitMiddleware(), controllers.ServeIcsFeed)

	// API v1 routes
	v1 := router.Group("/api/v1")
	v1.Use(middleware.NumericIDParamsMiddleware())
	{
		spec := api.NewSpec()

		// Which sign-in methods are offered is a huma operation (RegisterOperations),
		// public and without the sign-in rate limit: the login page asks on every load.
		open := v1.Group("/")

		// OIDC routes (login/callback only when OIDC is enabled)
		if cfg.OIDC.Enabled && oidcProvider != nil {
			v1.GET("/auth/oidc/login", middleware.AuthRateLimitMiddleware(), controllers.OIDCLoginHandler(oidcProvider, cfg))
			v1.GET("/auth/oidc/callback", middleware.AuthRateLimitMiddleware(), controllers.OIDCCallbackHandler(oidcProvider, cfg))
		}

		// Public routes (no authentication required, strict rate limiting)
		v1.POST("/register", middleware.AuthRateLimitMiddleware(), middleware.ValidateJSONMiddleware(&models.UserRegistrationInput{}), controllers.RegisterUser(cfg))
		v1.POST("/login", middleware.AuthRateLimitMiddleware(), func(c *gin.Context) {
			controllers.LoginUser(c, cfg)
		})
		v1.POST("/logout", func(c *gin.Context) {
			controllers.LogoutUser(c, cfg)
		})
		v1.POST("/check-password-strength", middleware.AuthRateLimitMiddleware(), controllers.CheckPasswordStrength)
		v1.POST("/password-reset/request", middleware.AuthRateLimitMiddleware(), middleware.ValidateJSONMiddleware(&models.PasswordResetRequestInput{}), func(c *gin.Context) {
			controllers.RequestPasswordReset(c, cfg)
		})
		v1.POST("/password-reset/confirm", middleware.AuthRateLimitMiddleware(), middleware.ValidateJSONMiddleware(&models.PasswordResetConfirmInput{}), controllers.ConfirmPasswordReset)

		// Public huma operations, rate limited like the other public routes
		public := v1.Group("/")
		public.Use(middleware.AuthRateLimitMiddleware())

		// Protected routes (authentication required, general rate limiting)
		protected := v1.Group("/")
		protected.Use(middleware.APIRateLimitMiddleware())
		protected.Use(middleware.AuthMiddleware(cfg))
		// After the sign-in check: only a signed-in request gets more time for an upload
		uploadDeadline := middleware.UploadDeadlineMiddleware(time.Duration(min(cfg.ReadTimeout, cfg.WriteTimeout)) * time.Second)
		protected.Use(uploadDeadline)
		{

			// Contacts with their pictures, relationships and employment history, and the
			// contact imports, are huma operations (RegisterOperations).

			// Image proxy route (for fetching images from external URLs)
			protected.GET("/proxy/image", middleware.ImageProxyRateLimitMiddleware(), controllers.ProxyImage)

			// MCP server for AI assistants. Off for a user until they turn it on in the
			// settings, and for API tokens only (controllers.MCPHandler). /mcp/full has
			// the tools of /mcp and those that change what is there.
			protected.Any("/mcp", controllers.MCPHandler(false))
			protected.Any("/mcp/full", controllers.MCPHandler(true))

			// Huma operations (see package api): notes, device authorization. The
			// administrators' ones get the same checks as the admin routes below, on a
			// group of its own so that their paths in the spec start at /admin.
			adminOps := v1.Group("/")
			adminOps.Use(middleware.APIRateLimitMiddleware(), middleware.AuthMiddleware(cfg), middleware.AdminMiddleware(), uploadDeadline)
			RegisterOperations(api.MountPublic(router, open, spec), api.MountPublic(router, public, spec), api.Mount(router, protected, spec), api.MountAdmin(router, adminOps, spec))
		}

		// Admin routes (admin authentication required)
		admin := v1.Group("/admin")
		admin.Use(middleware.APIRateLimitMiddleware())
		admin.Use(middleware.AuthMiddleware(cfg))
		admin.Use(middleware.AdminMiddleware())
		{
			admin.GET("/backups/:id/download", controllers.DownloadBackup)
		}
	}

	// CardDAV routes (optional, enabled via CARDDAV_ENABLED)
	if cfg.CardDAVEnabled {
		registerCardDAVRoutes(router, cfg, db)
	}
}

// registerCardDAVRoutes sets up CardDAV endpoints for contact synchronization
func registerCardDAVRoutes(router *gin.Engine, cfg *config.Config, db *gorm.DB) {
	// Well-known discovery endpoint (no auth required for discovery)
	// A client that is given only the host name asks here with PROPFIND
	// (Apple Contacts, iOS); Meerkat's own contact sync asks with GET.
	router.GET("/.well-known/carddav", carddav.WellKnownRedirect)
	router.Handle("PROPFIND", "/.well-known/carddav", carddav.WellKnownRedirect)

	handler := carddav.NewHandler(db, cfg.ProfilePhotoDir)
	ginHandler := handler.GinHandler()
	signedIn := []gin.HandlerFunc{
		func(c *gin.Context) {
			c.Set("db", db)
			c.Next()
		},
		middleware.CardDAVRateLimitMiddleware(),
		carddav.BasicAuthMiddleware(),
	}

	// The same client then looks for the account at "/". No page of the web app
	// is asked for with PROPFIND.
	router.Handle("PROPFIND", "/", append(signedIn[:len(signedIn):len(signedIn)], ginHandler)...)

	cardDAVGroup := router.Group("/carddav")
	cardDAVGroup.Use(signedIn...)
	{
		cardDAVGroup.Any("/*path", ginHandler)
		// WebDAV methods required for CardDAV
		cardDAVGroup.Handle("PROPFIND", "/*path", ginHandler)
		cardDAVGroup.Handle("REPORT", "/*path", ginHandler)
		cardDAVGroup.Handle("MKCOL", "/*path", ginHandler)
		cardDAVGroup.Handle("COPY", "/*path", ginHandler)
		cardDAVGroup.Handle("MOVE", "/*path", ginHandler)
	}
}

// RegisterOperations adds the huma operations: to open and public those that need no
// login (public counts each call as a sign-in attempt for the rate limit, open does not),
// to protected those of every signed-in user, to admin those of administrators.
// cmd/openapi calls it too, without a database: the handlers are only described,
// never run.
func RegisterOperations(open, public, protected, admin huma.API) {
	controllers.RegisterAuthConfigOperations(open)
	controllers.RegisterContactOperations(protected)
	controllers.RegisterRelationshipOperations(protected)
	controllers.RegisterEmploymentHistoryOperations(protected)
	controllers.RegisterLifeEventOperations(protected)
	controllers.RegisterImportOperations(protected)
	controllers.RegisterDataExportOperations(protected)
	controllers.RegisterNoteOperations(protected)
	controllers.RegisterReminderOperations(protected)
	controllers.RegisterActivityOperations(protected)
	controllers.RegisterGiftOperations(protected)
	controllers.RegisterCircleOperations(protected)
	controllers.RegisterItemImageOperations(protected)
	controllers.RegisterApiTokenOperations(protected)
	controllers.RegisterWebhookOperations(protected)
	controllers.RegisterUserSettingsOperations(protected)
	controllers.RegisterGraphOperations(protected)
	controllers.RegisterCalendarOperations(protected)
	controllers.RegisterCardDAVConnectionOperations(protected)
	controllers.RegisterTrashOperations(protected)
	controllers.RegisterIcsFeedOperations(protected)
	controllers.RegisterImmichOperations(protected)
	controllers.RegisterSearchOperations(protected)
	controllers.RegisterDeviceAuthOperations(public, protected)
	controllers.RegisterBackupOperations(admin)
	controllers.RegisterAdminUserOperations(admin)
}

// OpenAPISpec returns the OpenAPI document of every huma operation, as committed
// in docs/openapi.json.
func OpenAPISpec() ([]byte, error) {
	engine := gin.New()
	spec := api.NewSpec()
	group := engine.Group("/api/v1")
	RegisterOperations(api.MountPublic(engine, group, spec), api.MountPublic(engine, group, spec), api.Mount(engine, group, spec), api.MountAdmin(engine, group, spec))
	doc, err := json.MarshalIndent(spec, "", "  ") // sorted keys, so the output is stable
	if err != nil {
		return nil, err
	}
	return append(doc, '\n'), nil
}
