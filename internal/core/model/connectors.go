package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// Connector is an outside app the Owner approved to use Nando's Tools.
type Connector struct {
	ID                        string               `bson:"_id"`
	ClientID                  string               `bson:"clientId"`
	Name                      string               `bson:"name"` // the OAuth client's, when approved
	ApprovedAt                time.Time            `bson:"approvedAt"`
	LastUsedAt                mo.Option[time.Time] `bson:"lastUsedAt,omitempty"` // None if never
	Tokens                    ConnectorTokens      `bson:",inline"`
	RetiredRefreshTokenHashes [][]byte             `bson:"retiredRefreshTokenHashes,omitempty"` // using one again usually removes the Connector
}

type ConnectorTokens struct {
	AccessTokenHash  []byte    `bson:"accessTokenHash,omitempty"`
	AccessExpiresAt  time.Time `bson:"accessExpiresAt,omitempty"`
	RefreshTokenHash []byte    `bson:"refreshTokenHash,omitempty"`
	RefreshExpiresAt time.Time `bson:"refreshExpiresAt,omitempty"`
}

type ConnectorsRepository interface {
	Insert(ctx context.Context, connector Connector) mo.Result[bool]
	SetTokens(ctx context.Context, id string, tokens ConnectorTokens) mo.Result[bool]
	FindByAccessToken(ctx context.Context, hash []byte, now time.Time) mo.Result[Connector]
	// FindByRefreshToken finds expired tokens too.
	FindByRefreshToken(ctx context.Context, hash []byte) mo.Result[Connector]
	FindByRetiredRefreshToken(ctx context.Context, hash []byte) mo.Result[Connector]
	FindByID(ctx context.Context, id string) mo.Result[Connector]
	// Rotate retires oldHash, or returns ErrNotFound if it is no longer the current one.
	Rotate(ctx context.Context, id string, oldHash []byte, tokens ConnectorTokens) mo.Result[bool]
	// Delete succeeds even if the Connector doesn't exist.
	Delete(ctx context.Context, id string) mo.Result[bool]
	CountForClient(ctx context.Context, clientID string) mo.Result[int64]
	// List is oldest approved first.
	List(ctx context.Context) mo.Result[[]Connector]
	MarkUsed(ctx context.Context, id string, at time.Time) mo.Result[bool]
}

type ConnectorJSON struct {
	ID         string               `json:"id"`
	Name       string               `json:"name"`
	ApprovedAt time.Time            `json:"approvedAt"`
	LastUsedAt mo.Option[time.Time] `json:"lastUsedAt"` // null if never
}

// TokenJSON is the token endpoint's answer (RFC 6749 section 5.1).
type TokenJSON struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
}
