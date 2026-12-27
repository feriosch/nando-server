package service

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/courses/model"
)

type CompletedLessonsService struct {
	completed model.CompletedLessonsRepository
	core      coremodel.CoreService
}

func NewCompletedLessons(completed model.CompletedLessonsRepository, core coremodel.CoreService) *CompletedLessonsService {
	return &CompletedLessonsService{completed: completed, core: core}
}

func (s *CompletedLessonsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/courses/{course}/completed-lessons", s.list)
	mux.HandleFunc("PUT /api/courses/{course}/completed-lessons/{lesson}", s.complete)
	mux.HandleFunc("DELETE /api/courses/{course}/completed-lessons/{lesson}", s.undo)
}

var validName = regexp.MustCompile(`^[a-z0-9-]{1,100}$`)

// named reads the path's Course or Lesson name, or answers 400. Nando doesn't know which ones exist.
func named(w http.ResponseWriter, r *http.Request, what string) (string, bool) {
	name := r.PathValue(what)
	if !validName.MatchString(name) {
		http.Error(w, "the "+what+" must be 1 to 100 lowercase letters, digits and hyphens", http.StatusBadRequest)
		return "", false
	}
	return name, true
}

func (s *CompletedLessonsService) list(w http.ResponseWriter, r *http.Request) {
	course, ok := named(w, r, "course")
	if !ok {
		return
	}
	completed := s.completed.List(r.Context(), course)
	if completed.IsError() {
		coreutils.ServerError(w, completed.Error())
		return
	}
	list := make([]model.CompletedLessonJSON, len(completed.MustGet()))
	for i, c := range completed.MustGet() {
		list[i] = model.CompletedLessonJSON{Lesson: c.Lesson, CompletedAt: c.CompletedAt}
	}
	coreutils.WriteJSON(w, http.StatusOK, list)
}

func (s *CompletedLessonsService) complete(w http.ResponseWriter, r *http.Request) {
	course, lesson, ok := namedLesson(w, r)
	if !ok {
		return
	}
	var body struct {
		CompletedAt time.Time `json:"completedAt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.CompletedAt.IsZero() {
		http.Error(w, "the body isn't a completedAt", http.StatusBadRequest)
		return
	}
	at := body.CompletedAt
	if now := s.core.Now(); at.After(now) {
		at = now // the browser's clock is ahead
	}
	answerDone(w, s.completed.Save(r.Context(), model.CompletedLesson{Course: course, Lesson: lesson, CompletedAt: at}))
}

func (s *CompletedLessonsService) undo(w http.ResponseWriter, r *http.Request) {
	course, lesson, ok := namedLesson(w, r)
	if !ok {
		return
	}
	answerDone(w, s.completed.Delete(r.Context(), course, lesson))
}

func namedLesson(w http.ResponseWriter, r *http.Request) (course, lesson string, ok bool) {
	if course, ok = named(w, r, "course"); ok {
		lesson, ok = named(w, r, "lesson")
	}
	return course, lesson, ok
}

func answerDone(w http.ResponseWriter, write mo.Result[bool]) {
	if write.IsError() {
		coreutils.ServerError(w, write.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
