// Package core is the shared foundation every Module relies on.
package core

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"google.golang.org/api/idtoken"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/repository"
	"github.com/feriosch/nando-server/internal/core/service"
	"github.com/feriosch/nando-server/internal/core/utils"
)

type Config struct {
	// Domain is the parent domain, such as "nanders.app": also the Passkeys'
	// relying-party ID and the Session cookie's domain.
	Domain string
	// Origins are the web app origins Passkeys are used from.
	Origins []string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// VerifySchedulerToken returns an error unless token is the scheduler's.
	// In production it is VerifyGoogleSchedulerToken.
	VerifySchedulerToken func(ctx context.Context, token string) error
	Messenger            MessengerConfig
}

type MessengerConfig = service.MessengerConfig

// VerifyGoogleSchedulerToken accepts only a Google-signed token issued to
// serviceAccount for audience.
func VerifyGoogleSchedulerToken(audience, serviceAccount string) func(ctx context.Context, token string) error {
	return func(ctx context.Context, token string) error {
		payload, err := idtoken.Validate(ctx, token, audience)
		if err != nil {
			return err
		}
		email, _ := payload.Claims["email"].(string)
		verified, _ := payload.Claims["email_verified"].(bool)
		if email != serviceAccount || !verified {
			return fmt.Errorf("token is for %q, not the scheduler's service account", email)
		}
		return nil
	}
}

// Core Add methods, OpenToSyncKeys and RegisterWebhooks are for startup only, before serving.
type Core struct {
	identity      *service.IdentityService
	sessions      *service.SessionsService
	passkeys      *service.PasskeysService
	settings      *service.SettingsService
	notifications *service.NotificationsService
	mcp           *service.MCPService
	connectors    *service.ConnectorsService
	oauth         *service.OAuthService
	messenger     *service.MessengerService
	gmailFilings  *service.GmailFilingsService
	syncKeys      *service.SyncKeysService
	coreService   coreService
}

// New returns Core over db, Core's own database.
func New(ctx context.Context, db *mongo.Database, cfg Config) (*Core, error) {
	db = utils.WithOptions(db)
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	enrollmentCodes := repository.NewEnrollmentCodes(ctx, db)
	if enrollmentCodes.IsError() {
		return nil, enrollmentCodes.Error()
	}
	ceremonies := repository.NewCeremonies(ctx, db)
	if ceremonies.IsError() {
		return nil, ceremonies.Error()
	}
	sessionsRepo := repository.NewSessions(ctx, db)
	if sessionsRepo.IsError() {
		return nil, sessionsRepo.Error()
	}
	sentNotifications := repository.NewSentNotifications(ctx, db)
	if sentNotifications.IsError() {
		return nil, sentNotifications.Error()
	}
	oauthClients := repository.NewOAuthClients(ctx, db)
	if oauthClients.IsError() {
		return nil, oauthClients.Error()
	}
	authorizationRequests := repository.NewAuthorizationRequests(ctx, db)
	if authorizationRequests.IsError() {
		return nil, authorizationRequests.Error()
	}
	authorizationCodes := repository.NewAuthorizationCodes(ctx, db)
	if authorizationCodes.IsError() {
		return nil, authorizationCodes.Error()
	}
	connectors := repository.NewConnectors(ctx, db)
	if connectors.IsError() {
		return nil, connectors.Error()
	}
	talks := repository.NewTalks(ctx, db)
	if talks.IsError() {
		return nil, talks.Error()
	}
	gmailFilings := repository.NewGmailFilings(ctx, db)
	if gmailFilings.IsError() {
		return nil, gmailFilings.Error()
	}
	syncKeys := repository.NewSyncKeys(ctx, db)
	if syncKeys.IsError() {
		return nil, syncKeys.Error()
	}
	passkeys := repository.NewPasskeys(db)

	apiURL, webURL := "https://api."+cfg.Domain, "https://web."+cfg.Domain
	mcp := service.NewMCP(connectors.MustGet(), apiURL, now)
	c := &Core{
		sessions:   service.NewSessions(sessionsRepo.MustGet(), cfg.Domain, now),
		passkeys:   service.NewPasskeys(passkeys),
		settings:   service.NewSettings(repository.NewSettings(db), now),
		mcp:        mcp,
		connectors: service.NewConnectors(connectors.MustGet(), oauthClients.MustGet(), now),
		syncKeys:   service.NewSyncKeys(syncKeys.MustGet(), now),
		messenger: service.NewMessenger(talks.MustGet(), func(assistant string) utils.FireRecord {
			return repository.NewMessengerFires(db, assistant)
		}, cfg.Messenger, apiURL, now),
		oauth: service.NewOAuth(oauthClients.MustGet(), authorizationRequests.MustGet(), connectors.MustGet(),
			authorizationCodes.MustGet(), apiURL, webURL, mcp.ToolsDescriptions, now),
	}
	c.gmailFilings = service.NewGmailFilings(gmailFilings.MustGet(), c.settings, now)
	// Only Assistants use these Tools, and they need a bot.
	if len(cfg.Messenger.BotTokens) > 0 {
		mcp.AddToolProvider(c.messenger)
		mcp.AddToolProvider(c.gmailFilings)
	}
	c.coreService = coreService{settings: c.settings, messenger: c.messenger, now: now}
	var err error
	c.identity, err = service.NewIdentity(enrollmentCodes.MustGet(), ceremonies.MustGet(), passkeys, c.sessions, c.oauth, c.syncKeys, cfg.Domain, cfg.Origins, now)
	if err != nil {
		return nil, err
	}
	c.notifications, err = service.NewNotifications(sentNotifications.MustGet(), c.settings, cfg.VerifySchedulerToken, now)
	if err != nil {
		return nil, err
	}
	c.notifications.AddTickJob(c.messenger)
	c.notifications.AddTickJob(c.gmailFilings)
	c.notifications.SetMessenger(c.messenger)
	return c, nil
}

// IssueEnrollmentCode returns a code that works once, within 15 minutes.
func (c *Core) IssueEnrollmentCode(ctx context.Context) mo.Result[string] {
	return c.identity.IssueEnrollmentCode(ctx)
}

// Routes adds Core's routes to mux. Those under /api/ must be served behind
// RequireSession.
func (c *Core) Routes(mux *http.ServeMux) {
	c.identity.Routes(mux)
	c.sessions.Routes(mux)
	c.passkeys.Routes(mux)
	c.settings.Routes(mux)
	c.notifications.Routes(mux)
	c.mcp.Routes(mux)
	c.connectors.Routes(mux)
	c.oauth.Routes(mux)
	c.messenger.Routes(mux)
	c.syncKeys.Routes(mux)
}

func (c *Core) Service() model.CoreService {
	return c.coreService
}

// coreService is the model.CoreService that Modules' services call.
type coreService struct {
	settings  *service.SettingsService
	messenger *service.MessengerService
	now       func() time.Time
}

func (s coreService) Now() time.Time {
	return s.now()
}

func (s coreService) OwnerTimeZone(ctx context.Context) (*time.Location, error) {
	return s.settings.OwnerTimeZone(ctx).Get()
}

func (s coreService) Today(ctx context.Context) (model.Day, error) {
	return s.settings.Today(ctx).Get()
}

func (s coreService) MessengerFile(ctx context.Context, assistant, id string) ([]byte, error) {
	return s.messenger.Download(ctx, assistant, id).Get()
}

func (s coreService) ReadFile(ctx context.Context, data []byte, pages, lines string) (any, error) {
	return s.messenger.ReadFile(ctx, data, pages, lines).Get()
}

func (s coreService) HeightCm(ctx context.Context) (int, error) {
	settings, err := s.settings.Settings(ctx).Get()
	return settings.HeightCm, err
}

func (c *Core) AddNotificationProvider(p model.NotificationProvider) {
	c.notifications.AddNotificationProvider(p)
}

// AddTickJob runs j at every tick, after the due Notifications are sent.
func (c *Core) AddTickJob(j model.TickJob) {
	c.notifications.AddTickJob(j)
}

// AddToolProvider panics if p doesn't describe its Tools, or if one of them
// can't be served.
func (c *Core) AddToolProvider(p model.ToolProvider) {
	c.mcp.AddToolProvider(p)
}

// AddAssistant is for Modules: Core adds the Core Assistant itself.
func (c *Core) AddAssistant(a model.Assistant) {
	c.messenger.AddAssistant(a)
}

// RegisterWebhooks must run after every Module has added its Assistant.
func (c *Core) RegisterWebhooks(ctx context.Context) error {
	return c.messenger.RegisterWebhooks(ctx)
}

// Talk returns an empty Talk if assistant has none.
func (c *Core) Talk(ctx context.Context, assistant string) (model.Talk, error) {
	return c.messenger.Talk(ctx, assistant).Get()
}

// RequireSession also lets a Sync Key through, on routes opened to them.
func (c *Core) RequireSession(next http.Handler) http.Handler {
	return c.syncKeys.Guard(c.sessions.RequireSession(next), next)
}

// OpenToSyncKeys takes route as "METHOD /path", with no wildcards (ADR 0015).
func (c *Core) OpenToSyncKeys(route string) {
	c.syncKeys.Open(route)
}
