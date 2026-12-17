package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// AuthorizationRequest is a Connector waiting for the Owner to approve or deny it.
type AuthorizationRequest struct {
	ID            string    `bson:"_id"`
	ClientID      string    `bson:"clientId"`
	RedirectURI   string    `bson:"redirectUri"`
	CodeChallenge string    `bson:"codeChallenge"` // S256 PKCE
	State         string    `bson:"state"`
	ExpiresAt     time.Time `bson:"expiresAt"`
}

type AuthorizationRequestsRepository interface {
	Insert(ctx context.Context, request AuthorizationRequest) mo.Result[bool]
	FindByID(ctx context.Context, id string, now time.Time) mo.Result[AuthorizationRequest]
	// Take deletes and returns an unexpired request, so it is answered only once.
	Take(ctx context.Context, id string, now time.Time) mo.Result[AuthorizationRequest]
}

// AuthorizationRequestJSON is what the consent page shows.
type AuthorizationRequestJSON struct {
	ClientName        string   `json:"clientName"`
	RedirectHost      string   `json:"redirectHost"`
	ToolsDescriptions []string `json:"toolsDescriptions"`
}

// RedirectJSON sends the browser back to the Connector.
type RedirectJSON struct {
	Redirect string `json:"redirect"`
}
