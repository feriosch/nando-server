package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// OAuthClient is an app registered to ask to become a Connector.
type OAuthClient struct {
	ID           string               `bson:"_id"`
	Name         string               `bson:"name"`
	RedirectURIs []string             `bson:"redirectUris"`
	CreatedAt    time.Time            `bson:"createdAt"`
	ExpiresAt    mo.Option[time.Time] `bson:"expiresAt,omitempty"` // None once approved
}

type OAuthClientsRepository interface {
	Insert(ctx context.Context, client OAuthClient) mo.Result[bool]
	FindByID(ctx context.Context, id string, now time.Time) mo.Result[OAuthClient]
	// Approve keeps the client from expiring.
	Approve(ctx context.Context, id string) mo.Result[bool]
	Expire(ctx context.Context, id string, at time.Time) mo.Result[bool]
}

// ClientMetadataJSON is what a Connector registers with (RFC 7591).
type ClientMetadataJSON struct {
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

// ClientJSON is the registration as stored, which may differ from what was sent.
type ClientJSON struct {
	ClientID         string `json:"client_id"`
	ClientIDIssuedAt int64  `json:"client_id_issued_at"`
	ClientMetadataJSON
}
