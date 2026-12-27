package tests

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	box     = "0001-nisa-is-a-box"
	selling = "0008-selling"
)

func (p *lessonPage) wantCompleted(course string, want ...completedLessonJSON) {
	p.t.Helper()
	if got := p.completed(course); !slices.Equal(got, want) {
		p.t.Errorf("Completed Lessons of %s = %v, want %v", course, got, want)
	}
}

func TestACompletedLessonIsListedInItsCourse(t *testing.T) {
	page := signedInLessonPage(t)
	page.wantCompleted("nisa-investing")

	yesterday := today.Add(-24 * time.Hour)
	page.complete("nisa-investing", selling, today)
	page.complete("nisa-investing", box, yesterday)

	page.wantCompleted("nisa-investing", completedLessonJSON{box, yesterday}, completedLessonJSON{selling, today})
	page.wantCompleted("go-samber-mo")
}

func TestCompletingALessonAgainKeepsTheEarliestTime(t *testing.T) {
	page := signedInLessonPage(t)
	first, second := today.Add(-48*time.Hour), today.Add(-24*time.Hour)

	page.complete("nisa-investing", box, second)
	page.complete("nisa-investing", box, today)
	page.wantCompleted("nisa-investing", completedLessonJSON{box, second})

	// Another browser was offline since before.
	page.complete("nisa-investing", box, first)
	page.wantCompleted("nisa-investing", completedLessonJSON{box, first})
}

func TestATimeInTheFutureIsKeptAsNow(t *testing.T) {
	page := signedInLessonPage(t)
	page.complete("nisa-investing", box, today.Add(time.Hour))
	page.wantCompleted("nisa-investing", completedLessonJSON{box, today})
}

func TestUndoingACompletedLesson(t *testing.T) {
	page := signedInLessonPage(t)
	page.complete("nisa-investing", box, today)
	page.complete("nisa-investing", selling, today)

	path := "/api/courses/nisa-investing/completed-lessons/" + box
	page.must(http.MethodDelete, path, "", http.StatusNoContent)
	page.wantCompleted("nisa-investing", completedLessonJSON{selling, today})
	page.must(http.MethodDelete, path, "", http.StatusNoContent)
}

func TestBadNamesAndBodiesAreRefused(t *testing.T) {
	page := signedInLessonPage(t)
	const good, path = `{"completedAt":"2026-12-27T12:00:00Z"}`, "/api/courses/nisa-investing/completed-lessons/"
	for _, tc := range []struct{ name, method, path, body string }{
		{"a Lesson with capitals", http.MethodPut, path + "0001-NISA", good},
		{"a Lesson with a dot", http.MethodPut, path + "0001-nisa.html", good},
		{"a Lesson that climbs out", http.MethodPut, path + "..%2Fselling", good},
		{"a Lesson over 100 letters", http.MethodPut, path + strings.Repeat("a", 101), good},
		{"a Course with a dollar sign", http.MethodPut, "/api/courses/$ne/completed-lessons/" + box, good},
		{"no body", http.MethodPut, path + box, ""},
		{"no time", http.MethodPut, path + box, "{}"},
		{"a time that isn't one", http.MethodPut, path + box, `{"completedAt":"yesterday"}`},
		{"undoing a bad Lesson", http.MethodDelete, path + "0001-NISA", ""},
		{"listing a bad Course", http.MethodGet, "/api/courses/$ne/completed-lessons", ""},
	} {
		if rec := page.send(learningOrigin, tc.method, tc.path, tc.body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want %d", tc.name, rec.Code, http.StatusBadRequest)
		}
	}
	page.wantCompleted("nisa-investing")
	page.complete("nisa-investing", strings.Repeat("a", 100), today)
}

func TestEveryRouteNeedsASession(t *testing.T) {
	page := signedInLessonPage(t)
	page.complete("nisa-investing", box, today)
	session := page.session
	page.session = nil
	for method, path := range map[string]string{
		http.MethodGet: "", http.MethodPut: "/" + selling, http.MethodDelete: "/" + box,
	} {
		page.must(method, "/api/courses/nisa-investing/completed-lessons"+path, `{"completedAt":"2026-12-27T12:00:00Z"}`, http.StatusUnauthorized)
	}
	page.session = session
	page.wantCompleted("nisa-investing", completedLessonJSON{box, today})
}
