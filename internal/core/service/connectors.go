package service

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/samber/mo"
)

// ConnectorsService lists and removes Connectors; the OAuthService creates them.
type ConnectorsService struct {
	connectors model.ConnectorsRepository
	clients    model.OAuthClientsRepository
	now        func() time.Time
}

func NewConnectors(connectors model.ConnectorsRepository, clients model.OAuthClientsRepository, now func() time.Time) *ConnectorsService {
	return &ConnectorsService{connectors: connectors, clients: clients, now: now}
}

func (s *ConnectorsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/connectors", s.listConnectors)
	mux.HandleFunc("DELETE /api/connectors/{id}", s.deleteConnector)
}

func (s *ConnectorsService) listConnectors(w http.ResponseWriter, r *http.Request) {
	connectorsRes := s.connectors.List(r.Context())
	if connectorsRes.IsError() {
		utils.ServerError(w, connectorsRes.Error())
		return
	}
	connectors := connectorsRes.MustGet()
	list := make([]model.ConnectorJSON, len(connectors))
	for i, c := range connectors {
		list[i] = model.ConnectorJSON{ID: c.ID, Name: c.Name, ApprovedAt: c.ApprovedAt, LastUsedAt: c.LastUsedAt}
	}
	utils.WriteJSON(w, http.StatusOK, list)
}

// deleteConnector also succeeds if the Connector doesn't exist.
func (s *ConnectorsService) deleteConnector(w http.ResponseWriter, r *http.Request) {
	removeRes := removeConnector(r.Context(), s.connectors, s.clients, r.PathValue("id"), s.now())
	if removeRes.IsError() {
		utils.ServerError(w, removeRes.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// removeConnector also has the registration expire in a day, unless another Connector uses it. Removing a
// Connector that doesn't exist does nothing.
func removeConnector(
	ctx context.Context,
	connectors model.ConnectorsRepository,
	clients model.OAuthClientsRepository,
	id string,
	now time.Time,
) mo.Result[bool] {
	connector := connectors.FindByID(ctx, id)
	if errors.Is(connector.Error(), utils.ErrNotFound) {
		return mo.Ok(true)
	}
	if connector.IsError() {
		return mo.Err[bool](connector.Error())
	}
	deletionRes := connectors.Delete(ctx, id)
	if deletionRes.IsError() {
		return mo.Err[bool](deletionRes.Error())
	}
	others := connectors.CountForClient(ctx, connector.MustGet().ClientID)
	if others.IsError() {
		return mo.Err[bool](others.Error())
	}
	if others.MustGet() > 0 {
		return mo.Ok(true)
	}
	return clients.Expire(ctx, connector.MustGet().ClientID, now.Add(unapprovedClientLifetime))
}
