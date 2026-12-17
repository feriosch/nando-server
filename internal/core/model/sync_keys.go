package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// SyncKey lets one of the Owner's automations call a few routes (ADR 0015).
type SyncKey struct {
	ID         string               `bson:"_id"`
	Name       string               `bson:"name"`
	KeyHash    []byte               `bson:"keyHash"`
	CreatedAt  time.Time            `bson:"createdAt"`
	LastUsedAt mo.Option[time.Time] `bson:"lastUsedAt,omitempty"` // None if never
}

type SyncKeysRepository interface {
	Insert(ctx context.Context, key SyncKey) mo.Result[bool]
	FindByKey(ctx context.Context, hash []byte) mo.Result[SyncKey]
	// List is oldest first.
	List(ctx context.Context) mo.Result[[]SyncKey]
	MarkUsed(ctx context.Context, id string, at time.Time) mo.Result[bool]
	// Delete succeeds even if the Sync Key doesn't exist.
	Delete(ctx context.Context, id string) mo.Result[bool]
}

type SyncKeyJSON struct {
	ID         string               `json:"id"`
	Name       string               `json:"name"`
	CreatedAt  time.Time            `json:"createdAt"`
	LastUsedAt mo.Option[time.Time] `json:"lastUsedAt"`    // null if never
	Key        string               `json:"key,omitempty"` // only in the answer that creates it
}

type SyncKeyNameJSON struct {
	Name string `json:"name"`
}
