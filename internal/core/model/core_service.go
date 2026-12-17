package model

import (
	"context"
	"errors"
	"time"
)

// CoreService is the only way Modules read Core's data.
type CoreService interface {
	OwnerTimeZone(ctx context.Context) (*time.Location, error)
	// Today is in the Owner Time Zone.
	Today(ctx context.Context) (Day, error)
	// Now is Core's clock, which tests set by hand.
	Now() time.Time
	// HeightCm is 0 until it is set.
	HeightCm(ctx context.Context) (int, error)
	// MessengerFile downloads what the Owner sent assistant's bot, or returns ErrFileGone.
	MessengerFile(ctx context.Context, assistant, id string) ([]byte, error)
	// ReadFile returns a PDF's pages, a CSV's lines or an image. pages and lines may be empty.
	ReadFile(ctx context.Context, data []byte, pages, lines string) (any, error)
}

// ErrFileGone is a file Telegram doesn't know for this bot, or no longer keeps.
var ErrFileGone = errors.New("Telegram has no such file for this bot")
