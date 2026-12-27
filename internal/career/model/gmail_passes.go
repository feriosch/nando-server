package model

import (
	"context"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// GmailPass is one Gmail Career Sync's pass (ADR 0010), kept apart from the LinkedIn Syncs.
type GmailPass struct {
	ID         bson.ObjectID `bson:"_id,omitempty"`
	StartedAt  time.Time     `bson:"startedAt"`
	FinishedAt time.Time     `bson:"finishedAt,omitempty"` // zero until finished
}

// GmailBacklogStart is how far back the first Gmail Career Sync reads, as the first LinkedIn Sync did.
var GmailBacklogStart = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

type GmailPassesRepository interface {
	Start(ctx context.Context, at time.Time) mo.Result[GmailPass]
	Finish(ctx context.Context, id bson.ObjectID, at time.Time) mo.Result[bool]
	// LastFinished is the finished pass that started last.
	LastFinished(ctx context.Context) mo.Result[GmailPass]
}

// GmailPassJSON is what career_start_gmail_career_sync answers.
type GmailPassJSON struct {
	PassID string       `json:"passId"`
	Since  time.Time    `json:"since"`
	Held   []ThreadJSON `json:"held"`
}
