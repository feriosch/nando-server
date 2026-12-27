package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/feriosch/nando-server/internal/server"
)

func newHandler() http.Handler {
	return server.New(server.Config{
		AllowedOrigins: []string{"https://web.example.com", "http://localhost:5173"},
		LearningOrigin: learningOrigin,
	})
}

// learningOrigin is the lesson pages', which may call only Courses (ADR 0024).
const learningOrigin = "https://learning.example.com"

// call sends a request from origin, unless it is "", and returns the answer.
func call(h http.Handler, method, path, origin string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if method == http.MethodOptions {
		req.Header.Set("Access-Control-Request-Method", http.MethodPut)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthReportsOK(t *testing.T) {
	rec := httptest.NewRecorder()
	newHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health: status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestAllowedOriginMayCallWithCredentials(t *testing.T) {
	for _, origin := range []string{"https://web.example.com", "http://localhost:5173"} {
		t.Run(origin, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/health", nil)
			req.Header.Set("Origin", origin)
			rec := httptest.NewRecorder()
			newHandler().ServeHTTP(rec, req)

			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, origin)
			}
			if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
				t.Errorf("Access-Control-Allow-Credentials = %q, want %q", got, "true")
			}
		})
	}
}

func TestAllowedOriginIsNotShownExtraHeaders(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://web.example.com")
	rec := httptest.NewRecorder()
	newHandler().ServeHTTP(rec, req)

	// The web app downloaded the JLPT deck, named from Content-Disposition; it no longer
	// downloads anything, so no header is exposed beyond the safe ones (ADR 0018).
	if got := rec.Header().Get("Access-Control-Expose-Headers"); got != "" {
		t.Errorf("Access-Control-Expose-Headers = %q, want none", got)
	}
}

func TestOtherOriginGetsNoCORSHeaders(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://evil.example.net")
	rec := httptest.NewRecorder()
	newHandler().ServeHTTP(rec, req)

	for _, h := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Access-Control-Expose-Headers"} {
		if got := rec.Header().Get(h); got != "" {
			t.Errorf("%s = %q, want none", h, got)
		}
	}
}

func TestAllowedOriginPreflightIsAnswered(t *testing.T) {
	req := httptest.NewRequest(http.MethodOptions, "/health", nil)
	req.Header.Set("Origin", "https://web.example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	req.Header.Set("Access-Control-Request-Headers", "Content-Type")
	rec := httptest.NewRecorder()
	newHandler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight: status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://web.example.com" {
		t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, "https://web.example.com")
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, http.MethodPost) {
		t.Errorf("Access-Control-Allow-Methods = %q, want it to include POST", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Content-Type") {
		t.Errorf("Access-Control-Allow-Headers = %q, want it to include Content-Type", got)
	}
}

func TestPreflightIsCachedPerRequestedMethodAndHeaders(t *testing.T) {
	req := httptest.NewRequest(http.MethodOptions, "/health", nil)
	req.Header.Set("Origin", "https://web.example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	rec := httptest.NewRecorder()
	newHandler().ServeHTTP(rec, req)

	vary := strings.Join(rec.Header().Values("Vary"), ", ")
	for _, h := range []string{"Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers"} {
		if !strings.Contains(vary, h) {
			t.Errorf("Vary = %q, want it to include %s", vary, h)
		}
	}
}

func TestLessonPagesMayCallOnlyCourses(t *testing.T) {
	for _, tc := range []struct {
		path   string
		opened bool
	}{
		{"/api/courses/nisa-investing/completed-lessons", true},
		{"/api/coursesx/nisa-investing", false},
		{"/api/sessions", false},
		{"/health", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			want := ""
			if tc.opened {
				want = learningOrigin
			}
			if got := call(newHandler(), http.MethodGet, tc.path, learningOrigin).Header().Get("Access-Control-Allow-Origin"); got != want {
				t.Errorf("GET: Access-Control-Allow-Origin = %q, want %q", got, want)
			}
			rec := call(newHandler(), http.MethodOptions, tc.path, learningOrigin)
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != want {
				t.Errorf("preflight: Access-Control-Allow-Origin = %q, want %q", got, want)
			}
			if answered := rec.Code == http.StatusNoContent; answered != tc.opened {
				t.Errorf("preflight: status = %d, want it answered: %v", rec.Code, tc.opened)
			}
		})
	}
}

// learning. and api. are the same site, so the Session cookie comes along with a request CORS never sees.
func TestOnlyAnOriginThatMayCallAPathChangesAnythingThere(t *testing.T) {
	const courses, elsewhere = "/api/courses/nisa-investing/completed-lessons", "/api/calories/days/2026-10-21/entries"
	for _, tc := range []struct {
		name, method, path, origin string
		refused                    bool
	}{
		{"the web app", http.MethodPost, elsewhere, "https://web.example.com", false},
		{"no origin, as a Sync Key's Shortcut", http.MethodPost, elsewhere, "", false},
		{"lesson pages, on Courses", http.MethodPost, courses, learningOrigin, false},
		{"lesson pages, elsewhere", http.MethodPost, elsewhere, learningOrigin, true},
		{"an unknown origin", http.MethodPost, elsewhere, "https://evil.example.net", true},
		{"an unknown origin, on Courses", http.MethodPost, courses, "https://evil.example.net", true},
		{"a hidden origin", http.MethodPost, elsewhere, "null", true},
		{"an unknown origin deleting", http.MethodDelete, elsewhere, "https://evil.example.net", true},
		{"an unknown origin reading", http.MethodGet, elsewhere, "https://evil.example.net", false},
		{"an unknown origin outside the API", http.MethodPost, "/oauth/token", "https://evil.example.net", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := call(newHandler(), tc.method, tc.path, tc.origin).Code; (got == http.StatusForbidden) != tc.refused {
				t.Errorf("%s %s: status = %d, want it refused: %v", tc.method, tc.path, got, tc.refused)
			}
		})
	}
}

func TestWithoutALearningOriginLessonPagesAreUnknown(t *testing.T) {
	h := server.New(server.Config{AllowedOrigins: []string{"https://web.example.com"}})
	for _, origin := range []string{"", learningOrigin} {
		if got := call(h, http.MethodGet, "/api/courses/nisa-investing/completed-lessons", origin).Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("origin %q: Access-Control-Allow-Origin = %q, want none", origin, got)
		}
	}
}
