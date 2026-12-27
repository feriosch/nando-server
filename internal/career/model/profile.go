package model

import (
	"context"

	"github.com/samber/mo"
)

// ProfileRepository keeps the Career Profile, one Markdown document.
type ProfileRepository interface {
	// Find is "" if it was never saved.
	Find(ctx context.Context) mo.Result[string]
	Save(ctx context.Context, markdown string) mo.Result[bool]
}

type ProfileJSON struct {
	Markdown string `json:"markdown"`
}
