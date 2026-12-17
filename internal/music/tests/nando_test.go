package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core"
	"github.com/feriosch/nando-server/internal/music"
	"github.com/feriosch/nando-server/internal/server"
	"github.com/feriosch/nando-server/internal/testconnector"
	"github.com/feriosch/nando-server/internal/testmongo"
	"github.com/feriosch/nando-server/internal/testpasskey"
	"github.com/feriosch/nando-server/internal/testtelegram"
	"github.com/feriosch/nando-server/internal/testtrigger"
)

const (
	webOrigin = "https://web.example.com"
	// ownerTelegramID is the Owner's Telegram user ID, the only sender kept.
	ownerTelegramID = 777001
	webhookSecret   = "webhook-secret"
	musicBotToken   = "444:music-bot"
)

// clock is the time Nando sees; tests set it by hand.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time  { return c.now }
func (c *clock) Set(t time.Time) { c.now = t }

// today is the time tests set Nando's clock to once the Owner is signed in:
// Thursday 3 December 2026, at noon in UTC, the Owner Time Zone until set.
var today = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

// nando is the whole HTTP API, Core and Music, over a fresh MongoDB, as main
// wires it.
type nando struct {
	t *testing.T
	// mongoURI and cfg are what it runs on, for another instance of it.
	mongoURI string
	cfg      music.Config
	music    *music.Module
	clock    *clock
	core     *core.Core
	handler  http.Handler
	telegram *testtelegram.Telegram
	// trigger is the fake API trigger of the Assistants' scheduled task,
	// which a Notification that asks for work fires to wake a run.
	trigger *testtrigger.Trigger
}

func newNando(t *testing.T) *nando {
	t.Helper()
	return newNandoWith(t, music.Config{})
}

// newNandoWith is newNando with the Module's cfg, such as a fake Spotify's.
func newNandoWith(t *testing.T, cfg music.Config) *nando {
	t.Helper()
	return newNandoOn(t, testmongo.URI(t), cfg)
}

// anotherInstance is another instance of n's server, over the same
// database, as when Cloud Run starts a new one: with its own clock, at n's
// time.
func (n *nando) anotherInstance() *nando {
	n.t.Helper()
	other := newNandoOn(n.t, n.mongoURI, n.cfg)
	other.clock.Set(n.clock.now)
	return other
}

// newNandoOn is newNandoWith over the MongoDB at mongoURI.
func newNandoOn(t *testing.T, mongoURI string, cfg music.Config) *nando {
	t.Helper()
	client, err := mongo.Connect(options.Client().ApplyURI(mongoURI))
	if err != nil {
		t.Fatalf("connect MongoDB: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	telegram := testtelegram.New(t)
	trigger := testtrigger.New(t)
	// Real time to start with: go-webauthn checks its ceremony timeouts against it.
	clk := &clock{now: time.Now()}
	c, err := core.New(context.Background(), client.Database("core"), core.Config{
		Now:                  clk.Now,
		Domain:               "example.com",
		Origins:              []string{webOrigin},
		VerifySchedulerToken: func(context.Context, string) error { return nil },
		Messenger: core.MessengerConfig{
			TelegramURL: telegram.URL, OwnerID: ownerTelegramID, WebhookSecret: webhookSecret,
			BotTokens:    map[string]string{"core": "111:core-bot", "music": musicBotToken},
			TriggerURL:   trigger.URL,
			TriggerToken: testtrigger.Token,
		},
	})
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	m, err := music.NewMusicModule(context.Background(), client.Database("music"), c.Service(), cfg)
	if err != nil {
		t.Fatalf("NewMusicModule: %v", err)
	}
	// Registered after MongoDB's disconnect, so it runs first: no Playlist
	// Sync outlives the test.
	t.Cleanup(func() { m.WaitForSyncs(context.Background()) })
	c.AddAssistant(m.Assistant())
	c.AddToolProvider(m.ToolProvider())
	c.AddTickJob(m.TickJob())
	c.AddNotificationProvider(m.NotificationProvider())
	return &nando{
		t:        t,
		mongoURI: mongoURI,
		cfg:      cfg,
		music:    m,
		clock:    clk,
		core:     c,
		handler: server.New(server.Config{
			AllowedOrigins: []string{webOrigin},
			Core:           c,
			Modules:        []server.Module{m},
		}),
		telegram: telegram,
		trigger:  trigger,
	}
}

// browser is Nando on the Owner's iPhone, with a Session and a Passkey.
type browser struct {
	nando   *nando
	session *http.Cookie
	passkey *testpasskey.Passkey
}

// signedInBrowser returns Nando with a browser on the Owner's iPhone that has
// enrolled a Passkey and has a Session, its clock set to today.
func signedInBrowser(t *testing.T) (*nando, *browser) {
	t.Helper()
	return signedInBrowserWith(t, music.Config{})
}

// signedInBrowserWith is signedInBrowser with the Module's cfg.
func signedInBrowserWith(t *testing.T, cfg music.Config) (*nando, *browser) {
	t.Helper()
	n := newNandoWith(t, cfg)
	phone := &browser{nando: n, passkey: testpasskey.New()}
	code, err := n.core.IssueEnrollmentCode(context.Background()).Get()
	if err != nil {
		t.Fatalf("IssueEnrollmentCode: %v", err)
	}
	rec := phone.must(http.MethodPost, "/auth/register/begin", map[string]string{"code": code}, http.StatusOK)
	phone.must(http.MethodPost, "/auth/register/finish", json.RawMessage(phone.passkey.Create(t, webOrigin, rec.Body.Bytes())), http.StatusNoContent)
	n.clock.Set(today)
	return n, phone
}

// tools is the MCP session of a Connector the Owner approves now, as the
// Music Assistant reaches Nando through one.
func (d *browser) tools() *mcp.ClientSession {
	d.nando.t.Helper()
	return testconnector.Connect(d.nando.t, d.nando.handler, d.passkey, webOrigin)
}

// must sends a request from the web app with this browser's Session cookie,
// body as JSON, and fails the test unless it is answered with status.
func (d *browser) must(method, path string, body any, status int) *httptest.ResponseRecorder {
	t := d.nando.t
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Origin", webOrigin)
	req.Header.Set("Content-Type", "application/json")
	if d.session != nil {
		req.AddCookie(d.session)
	}
	rec := httptest.NewRecorder()
	d.nando.handler.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.Name == "nando_session" {
			d.session = c
		}
	}
	if rec.Code != status {
		t.Fatalf("%s %s: status = %d, body %q; want %d", method, path, rec.Code, rec.Body, status)
	}
	return rec
}

// get GETs path from the web app, which must answer status, and decodes a
// 200's JSON into a T.
func get[T any](d *browser, path string, status int) T {
	d.nando.t.Helper()
	rec := d.must(http.MethodGet, path, nil, status)
	var v T
	if status == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			d.nando.t.Fatalf("GET %s: %v in %q", path, err, rec.Body)
		}
	}
	return v
}

// callTool calls the Tool name with args, which must succeed, and decodes its
// JSON answer into a T.
func callTool[T any](t *testing.T, session *mcp.ClientSession, name string, args map[string]any) T {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if result.IsError {
		t.Fatalf("%s failed: %+v", name, result.Content)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s answered %#v, want JSON text", name, result.Content[0])
	}
	var v T
	if err := json.Unmarshal([]byte(text.Text), &v); err != nil {
		t.Fatalf("%s: %v in %q", name, err, text.Text)
	}
	return v
}

// toolError calls the Tool name with args, which must fail, and returns why.
func toolError(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || !result.IsError || len(result.Content) == 0 {
		t.Fatalf("%s with %v: %v, %+v; want the Tool to fail", name, args, err, result)
	}
	return result.Content[0].(*mcp.TextContent).Text
}

// ownerSays posts the Owner's text message to assistant's bot webhook, as
// Telegram would, and fails unless it is answered 200.
func (n *nando) ownerSays(assistant string, updateID, messageID int64, text string) {
	n.t.Helper()
	body, err := json.Marshal(map[string]any{
		"update_id": updateID,
		"message": map[string]any{
			"message_id": messageID,
			"date":       today.Unix(),
			"chat":       map[string]any{"id": ownerTelegramID, "type": "private"},
			"from":       map[string]any{"id": ownerTelegramID, "first_name": "Owner"},
			"text":       text,
		},
	})
	if err != nil {
		n.t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/messenger/telegram/"+assistant, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Telegram-Bot-Api-Secret-Token", webhookSecret)
	rec := httptest.NewRecorder()
	n.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		n.t.Fatalf("POST /messenger/telegram/%s: status = %d, body %q", assistant, rec.Code, rec.Body)
	}
}

// WaitForSyncs waits for the Playlist Syncs running in the background.
func (n *nando) WaitForSyncs() {
	n.music.WaitForSyncs(context.Background())
}
