package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/samber/mo"
)

// SyncKeysService lists, removes and checks Sync Keys; the IdentityService creates them.
type SyncKeysService struct {
	keys model.SyncKeysRepository
	now  func() time.Time
	open map[string]bool // routes Modules opened, as "METHOD /path"
}

func NewSyncKeys(keys model.SyncKeysRepository, now func() time.Time) *SyncKeysService {
	return &SyncKeysService{keys: keys, now: now, open: map[string]bool{}}
}

func (s *SyncKeysService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sync-keys", s.listSyncKeys)
	mux.HandleFunc("DELETE /api/sync-keys/{id}", s.deleteSyncKey)
}

// Open lets a Sync Key call route, such as "POST /api/calories/health-sync". It is for startup only, and panics on
// a read or a wildcard.
func (s *SyncKeysService) Open(route string) {
	method, path, ok := strings.Cut(route, " ")
	if !ok || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "{} ") {
		panic(fmt.Sprintf("Sync Keys can't open %q: write it \"METHOD /path\", with no wildcards", route))
	}
	if method == http.MethodGet || method == http.MethodHead {
		panic(fmt.Sprintf("Sync Keys can't open %q: a Sync Key can't read", route))
	}
	s.open[route] = true
}

// Guard answers 401 to an unknown Sync Key on an opened route. Requests without a Sync Key, or to other routes, go
// to sessionGuarded.
func (s *SyncKeysService) Guard(sessionGuarded, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, bearer := bearerToken(r)
		// The escaped path, as the mux matches it: /api/calories%2Fhealth-sync is routed elsewhere, so it isn't open.
		if !bearer || !s.open[r.Method+" "+r.URL.EscapedPath()] {
			sessionGuarded.ServeHTTP(w, r)
			return
		}
		foundRes := s.keys.FindByKey(r.Context(), utils.Sha256Of(key))
		if foundRes.IsError() {
			if errors.Is(foundRes.Error(), utils.ErrNotFound) {
				http.Error(w, "that Sync Key is unknown or was removed", http.StatusUnauthorized)
				return
			}
			utils.ServerError(w, foundRes.Error())
			return
		}
		found := foundRes.MustGet()
		// Failing to record this doesn't refuse the Sync Key.
		usedMarking := s.keys.MarkUsed(r.Context(), found.ID, s.now())
		if usedMarking.IsError() {
			log.Printf("record Sync Key %s as used: %v", found.ID, usedMarking.Error())
		}
		next.ServeHTTP(w, r)
	})
}

// bearerToken is false if r has none. The scheme's case doesn't matter (RFC 9110 section 11.1).
func bearerToken(r *http.Request) (string, bool) {
	const scheme = "bearer "
	header := r.Header.Get("Authorization")
	if len(header) < len(scheme) || !strings.EqualFold(header[:len(scheme)], scheme) {
		return "", false
	}
	return header[len(scheme):], true
}

const maxSyncKeyName = 50 // characters

func syncKeyName(name string) mo.Result[string] {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxSyncKeyName {
		return mo.Errf[string]("a Sync Key's name must be 1 to %d characters", maxSyncKeyName)
	}
	return mo.Ok(name)
}

// create's answer is the only one that ever has the key.
func (s *SyncKeysService) create(ctx context.Context, name string) mo.Result[model.SyncKeyJSON] {
	secret := rand.Text() + rand.Text()
	key := model.SyncKey{ID: rand.Text(), Name: name, KeyHash: utils.Sha256Of(secret), CreatedAt: s.now()}
	insertion := s.keys.Insert(ctx, key)
	if insertion.IsError() {
		return mo.Err[model.SyncKeyJSON](insertion.Error())
	}
	created := syncKeyJSON(key)
	created.Key = secret
	return mo.Ok(created)
}

func (s *SyncKeysService) listSyncKeys(w http.ResponseWriter, r *http.Request) {
	keysRes := s.keys.List(r.Context())
	if keysRes.IsError() {
		utils.ServerError(w, keysRes.Error())
		return
	}
	keys := keysRes.MustGet()
	list := make([]model.SyncKeyJSON, len(keys))
	for i, key := range keys {
		list[i] = syncKeyJSON(key)
	}
	utils.WriteJSON(w, http.StatusOK, list)
}

func syncKeyJSON(key model.SyncKey) model.SyncKeyJSON {
	return model.SyncKeyJSON{ID: key.ID, Name: key.Name, CreatedAt: key.CreatedAt, LastUsedAt: key.LastUsedAt}
}

// deleteSyncKey also succeeds if the Sync Key doesn't exist.
func (s *SyncKeysService) deleteSyncKey(w http.ResponseWriter, r *http.Request) {
	deletion := s.keys.Delete(r.Context(), r.PathValue("id"))
	if deletion.IsError() {
		utils.ServerError(w, deletion.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
