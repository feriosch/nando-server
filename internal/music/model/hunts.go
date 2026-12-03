package model

import (
	"context"
	"errors"
	"time"
)

// Hunt is a Song Hunt: one pass in which the Music Assistant finds new Songs
// and adds them as Suggested. Each leaves this record, so the next reads
// from the last (ADR 0022).
type Hunt struct {
	ID   string   `bson:"_id"`
	Kind HuntKind `bson:"kind"`
	// Starter is whether it is the Starter Hunt: no Hunt had finished with a
	// Song when it started.
	Starter   bool      `bson:"starter"`
	StartedAt time.Time `bson:"startedAt"`
	// FinishedAt is nil until the run finishes the Hunt, or it is closed as
	// failed.
	FinishedAt *time.Time `bson:"finishedAt"`
	// Failed is a Hunt never finished, closed when a later one started.
	Failed bool `bson:"failed"`
	// Open is true while FinishedAt is nil: at most one Hunt is open.
	Open bool `bson:"open"`
	Plan Plan `bson:"plan"`
	// SongIDs are the Songs the Hunt added.
	SongIDs []string `bson:"songIds"`
	Summary string   `bson:"summary"`
	Errors  []string `bson:"errors"`
	// AskedOther are the Songs Skipped as other the run asked the Owner
	// about.
	AskedOther []string `bson:"askedOther"`
}

// HuntKind is which Song Hunt: one Nando asked for at its time, or one the
// Owner asked for in the chat.
type HuntKind string

const (
	ScheduledHunt HuntKind = "scheduled"
	AskedHunt     HuntKind = "asked"
)

// Plan is how many Songs Nando tells a Song Hunt to bring, and whether only
// Classics for Both Crowds, at the Learning Limit.
type Plan struct {
	Min              int  `bson:"min" json:"min"`
	Max              int  `bson:"max" json:"max"`
	OnlyBothClassics bool `bson:"onlyBothClassics" json:"onlyBothClassics"`
}

// ErrHuntOpen is a Hunt started while another is open.
var ErrHuntOpen = errors.New("another Song Hunt is unfinished")

// HuntsRepository reads and writes the song_hunts collection.
type HuntsRepository interface {
	// Insert stores a new open Hunt, giving it an ID, and returns that ID;
	// or ErrHuntOpen while another Hunt is open.
	Insert(ctx context.Context, hunt Hunt) (string, error)
	// Find returns the Hunt with id, or Core's utils.ErrNotFound.
	Find(ctx context.Context, id string) (Hunt, error)
	// FindOpen returns the open Hunt, or Core's utils.ErrNotFound.
	FindOpen(ctx context.Context) (Hunt, error)
	// AddSong adds songID to the open Hunt with id, or returns Core's
	// utils.ErrNotFound if there is no such open Hunt.
	AddSong(ctx context.Context, id, songID string) error
	// Finish records how the open Hunt with id ended, or returns Core's
	// utils.ErrNotFound if there is no such open Hunt.
	Finish(ctx context.Context, id string, at time.Time, summary string, errs, askedOther []string) error
	// Fail closes the open Hunt with id as failed at at, with why among its
	// errors, or returns Core's utils.ErrNotFound if there is no such open
	// Hunt.
	Fail(ctx context.Context, id string, at time.Time, why string) error
	// LastFinished returns the Hunt that finished last, not as failed, with
	// at least one Song if withSongs; or Core's utils.ErrNotFound.
	LastFinished(ctx context.Context, withSongs bool) (Hunt, error)
	// List returns the latest limit Hunts, newest first.
	List(ctx context.Context, limit int) ([]Hunt, error)
}

// The JSON shapes below are what the Tools answer with.

// HuntJSON is a Hunt as the Tools answer it.
type HuntJSON struct {
	ID         string     `json:"id"`
	Kind       HuntKind   `json:"kind"`
	Starter    bool       `json:"starter"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	Failed     bool       `json:"failed"`
	Plan       Plan       `json:"plan"`
	SongIDs    []string   `json:"songIds"`
	Summary    string     `json:"summary"`
	Errors     []string   `json:"errors"`
	AskedOther []string   `json:"askedOther"`
}

// HuntStartJSON is what music_start_hunt answers: the new Hunt's id, its plan
// and what the run reads to choose its Songs.
type HuntStartJSON struct {
	ID      string `json:"id"`
	Starter bool   `json:"starter"`
	// LastFinished is the Hunt that finished last, or nil.
	LastFinished  *HuntJSON `json:"lastFinished"`
	Plan          Plan      `json:"plan"`
	Learning      int       `json:"learning"`
	LearningLimit int       `json:"learningLimit"`
	Mix           MixJSON   `json:"mix"`
	TasteProfile  string    `json:"tasteProfile"`
	// OtherSkips are the Songs Skipped as other never asked about.
	OtherSkips []SongRefJSON `json:"otherSkips"`
}

// MixJSON is the Mix Targets and how the Songs the Owner kept stand against
// them: kept counts the Songs at Learning, Chorus or Full by language (en,
// ja, es) and by kind (classic, trending).
type MixJSON struct {
	Targets MixTargetsJSON `json:"targets"`
	Kept    map[string]int `json:"kept"`
}

// SongRefJSON names a Song.
type SongRefJSON struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
}
