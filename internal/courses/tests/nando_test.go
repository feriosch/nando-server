package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core"
	"github.com/feriosch/nando-server/internal/courses"
	"github.com/feriosch/nando-server/internal/server"
	"github.com/feriosch/nando-server/internal/testmongo"
	"github.com/feriosch/nando-server/internal/testpasskey"
)

const (
	webOrigin      = "https://web.example.com"
	learningOrigin = "https://learning.example.com"
)

// today is Nando's time in every test once the Owner is signed in.
var today = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

// lessonPage is a lesson page in a browser with the Owner's Session, over the whole HTTP API as main wires it.
type lessonPage struct {
	t       *testing.T
	handler http.Handler
	session *http.Cookie
}

func signedInLessonPage(t *testing.T) *lessonPage {
	t.Helper()
	client, err := mongo.Connect(options.Client().ApplyURI(testmongo.URI(t)))
	if err != nil {
		t.Fatalf("connect MongoDB: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	// Real time to start with: go-webauthn checks its ceremony timeouts against it.
	now := time.Now()
	c, err := core.New(context.Background(), client.Database("core"), core.Config{
		Now:                  func() time.Time { return now },
		Domain:               "example.com",
		Origins:              []string{webOrigin},
		VerifySchedulerToken: func(context.Context, string) error { return nil },
	})
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	m, err := courses.NewCoursesModule(context.Background(), client.Database("courses"), c.Service())
	if err != nil {
		t.Fatalf("NewCoursesModule: %v", err)
	}
	p := &lessonPage{t: t, handler: server.New(server.Config{
		AllowedOrigins: []string{webOrigin},
		LearningOrigin: learningOrigin,
		Core:           c,
		Modules:        []server.Module{m},
	})}

	// The Owner signs in in the web app; the cookie covers the lesson pages too.
	code, err := c.IssueEnrollmentCode(context.Background()).Get()
	if err != nil {
		t.Fatalf("IssueEnrollmentCode: %v", err)
	}
	begun := p.send(webOrigin, http.MethodPost, "/auth/register/begin", `{"code":"`+code+`"}`)
	created := testpasskey.New().Create(t, webOrigin, begun.Body.Bytes())
	for _, cookie := range p.send(webOrigin, http.MethodPost, "/auth/register/finish", string(created)).Result().Cookies() {
		if cookie.Name == "nando_session" {
			p.session = cookie
		}
	}
	if p.session == nil {
		t.Fatal("signing in gave no Session")
	}
	now = today
	return p
}

func (p *lessonPage) send(origin, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	if p.session != nil {
		req.AddCookie(p.session)
	}
	rec := httptest.NewRecorder()
	p.handler.ServeHTTP(rec, req)
	return rec
}

// must sends a request from the lesson page and fails the test unless it is answered with status, readable there.
func (p *lessonPage) must(method, path, body string, status int) *httptest.ResponseRecorder {
	p.t.Helper()
	rec := p.send(learningOrigin, method, path, body)
	if rec.Code != status {
		p.t.Fatalf("%s %s: status = %d, body %q; want %d", method, path, rec.Code, rec.Body, status)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != learningOrigin {
		p.t.Fatalf("%s %s: Access-Control-Allow-Origin = %q, want %q", method, path, got, learningOrigin)
	}
	return rec
}

type completedLessonJSON struct {
	Lesson      string    `json:"lesson"`
	CompletedAt time.Time `json:"completedAt"`
}

func (p *lessonPage) completed(course string) []completedLessonJSON {
	p.t.Helper()
	rec := p.must(http.MethodGet, "/api/courses/"+course+"/completed-lessons", "", http.StatusOK)
	var list []completedLessonJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		p.t.Fatalf("%v in %q", err, rec.Body)
	}
	if list == nil {
		p.t.Fatalf("body = %q, want a list", rec.Body)
	}
	return list
}

func (p *lessonPage) complete(course, lesson string, at time.Time) {
	p.t.Helper()
	p.must(http.MethodPut, "/api/courses/"+course+"/completed-lessons/"+lesson, `{"completedAt":"`+at.Format(time.RFC3339)+`"}`, http.StatusNoContent)
}
