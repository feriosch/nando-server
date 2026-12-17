package service

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"time"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/samber/mo"
)

const (
	sessionCookieName = "nando_session"
	sessionLifetime   = 90 * 24 * time.Hour
	// renewalInterval keeps a Session in use from being written on every request.
	renewalInterval = 24 * time.Hour
)

// SessionsService guards every /api/ route with RequireSession, and starts a Session at the end of signing in.
type SessionsService struct {
	sessions model.SessionsRepository
	domain   string
	now      func() time.Time
}

func NewSessions(sessions model.SessionsRepository, domain string, now func() time.Time) *SessionsService {
	return &SessionsService{sessions: sessions, domain: domain, now: now}
}

func (s *SessionsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sessions", s.listSessions)
	mux.HandleFunc("DELETE /api/sessions/{id}", s.deleteSession)
}

func (s *SessionsService) startSession(w http.ResponseWriter, r *http.Request) mo.Result[bool] {
	token := rand.Text()
	now := s.now()
	insertion := s.sessions.Insert(r.Context(), model.Session{
		ID:        rand.Text(),
		TokenHash: utils.Sha256Of(token),
		UserAgent: r.UserAgent(),
		CreatedAt: now,
		RenewedAt: now,
		ExpiresAt: now.Add(sessionLifetime),
	})
	if insertion.IsError() {
		return mo.Err[bool](insertion.Error())
	}
	s.setSessionCookie(w, token)
	return mo.Ok(true)
}

func (s *SessionsService) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, s.sessionCookie(token, int(sessionLifetime/time.Second)))
}

func (s *SessionsService) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, s.sessionCookie("", -1)) // sent as Max-Age=0
}

// sessionCookie is for the parent domain, to cover both web. and api., and is kept from scripts and other sites.
func (s *SessionsService) sessionCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Domain:   s.domain,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
}

// RequireSession answers 401 without a valid Session, and renews one in use, at most once a day.
func (s *SessionsService) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			http.Error(w, "sign in first", http.StatusUnauthorized)
			return
		}
		now := s.now()
		sessionRes := s.sessions.Find(r.Context(), utils.Sha256Of(cookie.Value), now)
		if sessionRes.IsError() {
			if errors.Is(sessionRes.Error(), utils.ErrNotFound) {
				http.Error(w, "sign in first", http.StatusUnauthorized)
				return
			}
			utils.ServerError(w, sessionRes.Error())
			return
		}
		session := sessionRes.MustGet()
		if now.Sub(session.RenewedAt) >= renewalInterval {
			sessionRenewal := s.sessions.Renew(r.Context(), session.ID, now, now.Add(sessionLifetime))
			if sessionRenewal.IsError() {
				utils.ServerError(w, sessionRenewal.Error())
				return
			}
			s.setSessionCookie(w, cookie.Value)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), currentSessionKey{}, session.ID)))
	})
}

// currentSessionKey holds the Session's ID in a request's context.
type currentSessionKey struct{}

func currentSession(r *http.Request) string {
	id, _ := r.Context().Value(currentSessionKey{}).(string)
	return id
}

func (s *SessionsService) listSessions(w http.ResponseWriter, r *http.Request) {
	sessionsRes := s.sessions.List(r.Context(), s.now())
	if sessionsRes.IsError() {
		utils.ServerError(w, sessionsRes.Error())
		return
	}
	sessions := sessionsRes.MustGet()
	list := make([]model.SessionJSON, len(sessions))
	for i, session := range sessions {
		list[i] = model.SessionJSON{
			ID:        session.ID,
			UserAgent: session.UserAgent,
			CreatedAt: session.CreatedAt,
			ExpiresAt: session.ExpiresAt,
			Current:   session.ID == currentSession(r),
		}
	}
	utils.WriteJSON(w, http.StatusOK, list)
}

// deleteSession also clears the browser's cookie if it deletes the Session asking.
func (s *SessionsService) deleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	deletion := s.sessions.Delete(r.Context(), id)
	if deletion.IsError() {
		utils.ServerError(w, deletion.Error())
		return
	}
	if id == currentSession(r) {
		s.clearSessionCookie(w)
	}
	w.WriteHeader(http.StatusNoContent)
}
