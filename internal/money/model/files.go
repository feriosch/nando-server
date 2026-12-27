package model

import (
	"context"

	"github.com/samber/mo"
)

// FileStore is where every Statement's file is kept for good (ADR 0014): Nando adds and reads, never overwrites or
// deletes.
type FileStore interface {
	// Put refuses a name that exists.
	Put(ctx context.Context, name string, data []byte, contentType string) mo.Result[bool]
	Get(ctx context.Context, name string) mo.Result[[]byte]
}
