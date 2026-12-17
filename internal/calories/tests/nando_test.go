package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/calories"
	"github.com/feriosch/nando-server/internal/core"
	"github.com/feriosch/nando-server/internal/server"
	"github.com/feriosch/nando-server/internal/testmongo"
	"github.com/feriosch/nando-server/internal/testpasskey"
	"github.com/feriosch/nando-server/internal/testtelegram"
)

const webOrigin = "https://web.example.com"

// clock is the time Nando sees; tests set it by hand.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time  { return c.now }
func (c *clock) Set(t time.Time) { c.now = t }

// nando is the whole HTTP API, Core and Calories, over a fresh MongoDB, as
// main wires it.
type nando struct {
	t *testing.T
	// client reaches Core's and Calories' databases, to start Nando again.
	client  *mongo.Client
	core    *core.Core
	handler http.Handler
	clock   *clock
	// telegram is the Messenger's fake Telegram, where Notifications go (#128).
	telegram *testtelegram.Telegram
}

func newNando(t *testing.T) *nando {
	t.Helper()
	// Real time to start with: go-webauthn checks its ceremony timeouts against it.
	return startNando(t, newMongo(t), &clock{now: time.Now()})
}

// newMongo connects to a fresh, empty MongoDB.
func newMongo(t *testing.T) *mongo.Client {
	t.Helper()
	client, err := mongo.Connect(options.Client().ApplyURI(testmongo.URI(t)))
	if err != nil {
		t.Fatalf("connect MongoDB: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	return client
}

// restart starts Nando again over the same databases and clock, as a new
// deploy does, and moves d over to it.
func (d *browser) restart() *nando {
	d.nando.t.Helper()
	d.nando = startNando(d.nando.t, d.nando.client, d.nando.clock)
	return d.nando
}

// startNando starts Nando over client's databases, as main wires it, with clk
// as its clock.
func startNando(t *testing.T, client *mongo.Client, clk *clock) *nando {
	t.Helper()
	telegram := testtelegram.New(t)
	c, err := core.New(context.Background(), client.Database("core"), core.Config{
		Domain:               "example.com",
		Origins:              []string{webOrigin},
		Now:                  clk.Now,
		VerifySchedulerToken: func(context.Context, string) error { return nil },
		Messenger: core.MessengerConfig{
			TelegramURL: telegram.URL, OwnerID: 777001, WebhookSecret: "webhook-secret",
			BotTokens: map[string]string{"core": "111:core-bot", "calories": "222:calories-bot"},
		},
	})
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	cal, err := calories.NewCaloriesModule(context.Background(), client.Database("calories"), c.Service(), calories.Config{Now: clk.Now})
	if err != nil {
		t.Fatalf("NewCaloriesModule: %v", err)
	}
	c.AddNotificationProvider(cal.NotificationProvider())
	c.AddAssistant(cal.Assistant())
	c.AddToolProvider(cal.ToolProvider())
	for _, route := range cal.SyncKeyRoutes() {
		c.OpenToSyncKeys(route)
	}
	return &nando{
		t:      t,
		client: client,
		core:   c,
		handler: server.New(server.Config{
			AllowedOrigins: []string{webOrigin},
			Core:           c,
			Modules:        []server.Module{cal},
		}),
		clock:    clk,
		telegram: telegram,
	}
}

// browser is Nando on the Owner's iPhone, with a Session.
type browser struct {
	nando   *nando
	session *http.Cookie
	// passkey is the Owner's Passkey on this iPhone, to approve a Connector.
	passkey *testpasskey.Passkey
}

// tools is the MCP session of a Connector the Owner approves now, as the
// Calories Assistant writes through one (the web app only reads). It is a
// fresh one each time: a test that moves the clock on by Days would outlive
// an earlier one's access token.
func (d *browser) tools() *mcp.ClientSession {
	d.nando.t.Helper()
	return d.connect()
}

// signedInBrowser returns Nando with a browser on the Owner's iPhone that has
// enrolled a Passkey and has a Session, its clock set to now.
func signedInBrowser(t *testing.T, now time.Time) (*nando, *browser) {
	t.Helper()
	n := newNando(t)
	phone := &browser{nando: n}
	code, err := n.core.IssueEnrollmentCode(context.Background()).Get()
	if err != nil {
		t.Fatalf("IssueEnrollmentCode: %v", err)
	}
	passkey := testpasskey.New()
	phone.passkey = passkey
	rec := phone.must(http.MethodPost, "/auth/register/begin", map[string]string{"code": code}, http.StatusOK)
	phone.must(http.MethodPost, "/auth/register/finish", json.RawMessage(passkey.Create(t, webOrigin, rec.Body.Bytes())), http.StatusNoContent)
	n.clock.Set(now)
	return n, phone
}

// do sends a request from the web app with this browser's Session cookie;
// body, unless nil, is sent as JSON.
func (d *browser) do(method, path string, body any) *httptest.ResponseRecorder {
	t := d.nando.t
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Origin", webOrigin)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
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
	return rec
}

// must sends the request and fails the test unless it is answered with status.
func (d *browser) must(method, path string, body any, status int) *httptest.ResponseRecorder {
	t := d.nando.t
	t.Helper()
	rec := d.do(method, path, body)
	if rec.Code != status {
		t.Fatalf("%s %s: status = %d, body %q; want %d", method, path, rec.Code, rec.Body, status)
	}
	return rec
}

// get GETs path, which must answer 200, and decodes its JSON into a T.
func get[T any](d *browser, path string) T {
	t := d.nando.t
	t.Helper()
	rec := d.must(http.MethodGet, path, nil, http.StatusOK)
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("GET %s: %v in %q", path, err, rec.Body)
	}
	return v
}

// notification is a Notification as the Owner got it in Telegram: the bot's
// message is its title, a line break and its body.
type notification struct{ Title, Body string }

// received is every Notification the Owner got in Telegram so far.
func (n *nando) received() []notification {
	var got []notification
	for _, c := range n.telegram.CallsTo("sendMessage") {
		title, body, _ := strings.Cut(c.Params["text"].(string), "\n")
		got = append(got, notification{Title: title, Body: body})
	}
	return got
}
