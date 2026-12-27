package model

import (
	"context"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Sync is one pass in which the Mac's script handed Nando new LinkedIn messages, or told Nando it couldn't.
type Sync struct {
	ID      bson.ObjectID          `bson:"_id,omitempty"`
	At      time.Time              `bson:"at"`
	Threads int                    `bson:"threads"`           // how many threads it sent
	Problem mo.Option[SyncProblem] `bson:"problem,omitempty"` // why it couldn't read LinkedIn
	// StoppedEarly is a Sync that stopped before reading every thread it had to.
	StoppedEarly bool `bson:"stoppedEarly,omitempty"`
}

type SyncProblem struct {
	Kind string `bson:"kind"`
	Text string `bson:"text,omitempty"`
}

const (
	ProblemSessionExpired = "session_expired" // LinkedIn wants the Owner to log in again on the Mac
	ProblemOther          = "other"
)

type SyncsRepository interface {
	Insert(ctx context.Context, sync Sync) mo.Result[bool]
	// Read is the Sync if it read LinkedIn, with no problem.
	Read(ctx context.Context, id bson.ObjectID) mo.Result[Sync]
	AddThreads(ctx context.Context, id bson.ObjectID, n int) mo.Result[bool]
	// LatestRead is the newest n Syncs that read LinkedIn, newest first.
	LatestRead(ctx context.Context, n int64) mo.Result[[]Sync]
	// AllReadSince is the Syncs that read LinkedIn at or after since, oldest first.
	AllReadSince(ctx context.Context, since time.Time) mo.Result[[]Sync]
	FirstProblemAfter(ctx context.Context, kind string, after time.Time) mo.Result[Sync]
	// FirstRead is the first Sync that read LinkedIn.
	FirstRead(ctx context.Context) mo.Result[Sync]
}

// SyncStatusJSON is what the Mac's Sync script is told before it reads LinkedIn.
type SyncStatusJSON struct {
	Due     bool         `json:"due"`
	Since   string       `json:"since"` // the oldest Day a Sync reads
	Threads []ThreadJSON `json:"threads"`
	// ReadThrough is false when the newest Sync that read LinkedIn stopped early.
	ReadThrough bool `json:"readThrough"`
}

type ThreadJSON struct {
	ThreadID string    `json:"threadId"`
	Newest   time.Time `json:"newest"`
	Ignored  bool      `json:"ignored"`
}

// RecordSyncJSON is what the Sync script sends: the new messages of each thread it opened.
type RecordSyncJSON struct {
	Sync         string                     `json:"sync"` // the id its first batch was answered with, on later batches
	Threads      []ThreadUpdateJSON         `json:"threads"`
	Problem      mo.Option[SyncProblemJSON] `json:"problem"`
	StoppedEarly bool                       `json:"stoppedEarly"` // on its first batch
}

type SyncProblemJSON struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type ThreadUpdateJSON struct {
	ThreadID string        `json:"threadId"`
	URL      string        `json:"url"`
	Person   PersonJSON    `json:"person"`
	Messages []MessageJSON `json:"messages"`
}

type PersonJSON struct {
	Name       string `json:"name"`
	ProfileURL string `json:"profileUrl"`
	Email      string `json:"email,omitempty"`
}

type MessageJSON struct {
	ID          string    `json:"id"`
	From        string    `json:"from"`
	SentAt      time.Time `json:"sentAt"`
	Text        string    `json:"text"`
	GmailID     string    `json:"gmailId,omitempty"` // a Gmail message's, as Attachments
	Attachments []string  `json:"attachments,omitempty"`
}

// RecordedSyncJSON is what career_record_sync answers.
type RecordedSyncJSON struct {
	Sync   string `json:"sync"`
	Stored int    `json:"stored"`
}
