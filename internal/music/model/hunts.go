package model

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
)

// Hunt is a Song Hunt (ADR 0022).
type Hunt struct {
	ID         string               `bson:"_id"`
	Kind       HuntKind             `bson:"kind"`
	Starter    bool                 `bson:"starter"`
	StartedAt  time.Time            `bson:"startedAt"`
	FinishedAt mo.Option[time.Time] `bson:"finishedAt"` // None while open
	Failed     bool                 `bson:"failed"`
	Open       bool                 `bson:"open"` // at most one Hunt is open
	Plan       Plan                 `bson:"plan"`
	SongIDs    []string             `bson:"songIds"`
	Summary    string               `bson:"summary"`
	Errors     []string             `bson:"errors"`
	AskedOther []string             `bson:"askedOther"` // other Skips the run asked the Owner about
}

type HuntKind string

const (
	ScheduledHunt HuntKind = "scheduled"
	AskedHunt     HuntKind = "asked"
)

// Plan is how many Songs a Song Hunt brings.
type Plan struct {
	Min              int  `bson:"min" json:"min"`
	Max              int  `bson:"max" json:"max"`
	OnlyBothClassics bool `bson:"onlyBothClassics" json:"onlyBothClassics"`
}

var ErrHuntOpen = errors.New("another Song Hunt is unfinished")

type HuntsRepository interface {
	// Insert opens hunt with a new ID, or answers ErrHuntOpen.
	Insert(ctx context.Context, hunt Hunt) mo.Result[string]
	Find(ctx context.Context, id string) mo.Result[Hunt]
	FindOpen(ctx context.Context) mo.Result[Hunt]
	// AddSong, Finish and Fail change only an open Hunt, or answer Core's utils.ErrNotFound.
	AddSong(ctx context.Context, id, songID string) mo.Result[bool]
	Finish(ctx context.Context, id string, at time.Time, summary string, errs, askedOther []string) mo.Result[bool]
	Fail(ctx context.Context, id string, at time.Time, why string) mo.Result[bool]
	// LastFinished leaves out failed Hunts, and those without Songs if withSongs.
	LastFinished(ctx context.Context, withSongs bool) mo.Result[Hunt]
	// List is newest first.
	List(ctx context.Context, limit int) mo.Result[[]Hunt]
}

// HuntJSON keeps texts and their structs as pointers, as Core writes a Tool's answer without escaping & (info.md).
type HuntJSON struct {
	ID         string               `json:"id"`
	Kind       HuntKind             `json:"kind"`
	Starter    bool                 `json:"starter"`
	StartedAt  time.Time            `json:"startedAt"`
	FinishedAt mo.Option[time.Time] `json:"finishedAt"`
	Failed     bool                 `json:"failed"`
	Plan       Plan                 `json:"plan"`
	SongIDs    []string             `json:"songIds"`
	Summary    string               `json:"summary"`
	Errors     []string             `json:"errors"`
	AskedOther []string             `json:"askedOther"`
}

// HuntStartJSON is what music_start_hunt answers.
type HuntStartJSON struct {
	ID            string        `json:"id"`
	Starter       bool          `json:"starter"`
	LastFinished  *HuntJSON     `json:"lastFinished"`
	Plan          Plan          `json:"plan"`
	Learning      int           `json:"learning"`
	LearningLimit int           `json:"learningLimit"`
	Mix           MixJSON       `json:"mix"`
	TasteProfile  string        `json:"tasteProfile"`
	OtherSkips    []SongRefJSON `json:"otherSkips"` // other Skips never asked about
}

// MixJSON's Kept counts the kept Songs by language (en, ja, es) and kind (classic, trending).
type MixJSON struct {
	Targets MixTargetsJSON `json:"targets"`
	Kept    map[string]int `json:"kept"`
}

type SongRefJSON struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
}
