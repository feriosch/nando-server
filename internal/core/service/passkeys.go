package service

import (
	"encoding/base64"
	"net/http"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// PasskeysService handles requests about the Owner's Passkeys. Registering
// one and signing in with one are the IdentityService's.
type PasskeysService struct {
	passkeys model.PasskeysRepository
}

// NewPasskeys returns the PasskeysService.
func NewPasskeys(passkeys model.PasskeysRepository) *PasskeysService {
	return &PasskeysService{passkeys: passkeys}
}

// Routes adds the Passkey routes to mux, under /api/passkeys.
func (s *PasskeysService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/passkeys", s.listPasskeys)
	mux.HandleFunc("DELETE /api/passkeys/{id}", s.deletePasskey)
}

// listPasskeys lists the Owner's Passkeys.
func (s *PasskeysService) listPasskeys(w http.ResponseWriter, r *http.Request) {
	passkeys := s.passkeys.List(r.Context())
	if passkeys.IsError() {
		utils.ServerError(w, passkeys.Error())
		return
	}
	list := make([]model.PasskeyJSON, len(passkeys.MustGet()))
	for i, passkey := range passkeys.MustGet() {
		list[i] = model.PasskeyJSON{ID: base64.RawURLEncoding.EncodeToString(passkey.ID), CreatedAt: passkey.CreatedAt}
	}
	utils.WriteJSON(w, http.StatusOK, list)
}

// deletePasskey stops a Passkey signing in. Sessions it already started last
// until they end or are deleted.
func (s *PasskeysService) deletePasskey(w http.ResponseWriter, r *http.Request) {
	id, err := base64.RawURLEncoding.DecodeString(r.PathValue("id"))
	if err != nil {
		http.Error(w, "that is not a passkey id", http.StatusBadRequest)
		return
	}
	deletion := s.passkeys.Delete(r.Context(), id)
	if deletion.IsError() {
		utils.ServerError(w, deletion.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
