package model

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
)

type Language string

const (
	English  Language = "en"
	Japanese Language = "ja"
	Spanish  Language = "es"
)

// Kind is Classic, known and kept knowing, or Trending, on this month's charts.
type Kind string

const (
	Classic  Kind = "classic"
	Trending Kind = "trending"
)

// Crowd is who will sing along.
type Crowd string

const (
	JapaneseCrowd      Crowd = "japanese"
	InternationalCrowd Crowd = "international"
	Both               Crowd = "both"
)

// Progress is where a Song stands for the Owner.
type Progress string

const (
	Suggested Progress = "suggested" // in the Inbox
	Learning  Progress = "learning"  // kept, and in the Karaoke Playlist
	Chorus    Progress = "chorus"    // the goal
	Full      Progress = "full"      // a bonus
	Skipped   Progress = "skipped"
)

type SkipReason string

const (
	NotMyVibe   SkipReason = "not_my_vibe"
	TooHard     SkipReason = "too_hard"
	NobodySings SkipReason = "nobody_sings"
	OtherReason SkipReason = "other"
)

type Source string

const (
	FromHunt  Source = "hunt"
	FromOwner Source = "owner"
)

// Song is a song the Owner may learn for karaoke. Nando never holds its lyrics (ADR 0022).
type Song struct {
	ID           string               `bson:"_id"`
	Key          string               `bson:"key"` // normalized title and artist, unique
	Title        string               `bson:"title"`
	TitleReading string               `bson:"titleReading"` // a Japanese title's kana or romaji, or ""
	Artist       string               `bson:"artist"`
	Language     Language             `bson:"language"`
	Kind         Kind                 `bson:"kind"`
	Crowd        Crowd                `bson:"crowd"`
	Karaoke      Karaoke              `bson:"karaoke"`
	Links        Links                `bson:"links"`
	Notes        Notes                `bson:"notes"`
	Progress     Progress             `bson:"progress"`
	Skip         mo.Option[Skip]      `bson:"skip"` // only while Skipped
	Source       Source               `bson:"source"`
	HuntID       mo.Option[string]    `bson:"huntId"` // None unless a Song Hunt suggested it
	AddedAt      time.Time            `bson:"addedAt"`
	ProgressAt   time.Time            `bson:"progressAt"`
	DecidedAt    mo.Option[time.Time] `bson:"decidedAt"` // when it left Suggested
}

// Karaoke is whether the Song is on DAM and JOYSOUND: None if unchecked.
type Karaoke struct {
	DAM      mo.Option[bool] `bson:"dam" json:"dam"`
	Joysound mo.Option[bool] `bson:"joysound" json:"joysound"`
}

// Links are "" for none.
type Links struct {
	SpotifyTrackID string `bson:"spotifyTrackId"` // the bare 22-character ID
	YouTubeURL     string `bson:"youtubeUrl"`
	GeniusURL      string `bson:"geniusUrl"`
}

// Notes are the Song Notes: Claude's own words, in English, with only short quotes.
type Notes struct {
	Gist     string           `bson:"gist"`
	Chorus   []Quote          `bson:"chorus"` // 1 to 12 lines
	Verse    mo.Option[Quote] `bson:"verse"`
	Japanese string           `bson:"japanese"` // the chorus's readings and grammar, only for a Japanese Song
}

type Quote struct {
	Quote   string `bson:"quote"`
	Meaning string `bson:"meaning"`
}

type Skip struct {
	Reason  mo.Option[SkipReason] `bson:"reason"`
	Note    string                `bson:"note"`    // only for an other Skip
	AskedAt mo.Option[time.Time]  `bson:"askedAt"` // when the Music Assistant asked what put the Owner off
}

var ErrSongExists = errors.New("a Song with that title and artist exists")

// ErrSongChanged is a Song whose Progress changed between reading and saving it.
var ErrSongChanged = errors.New("the Song's Progress changed meanwhile")

// SongFilter's empty fields hold every Song.
type SongFilter struct {
	Progress    []Progress
	Language    Language
	Crowd       Crowd
	Kind        Kind
	Query       string // in the title, its reading or the artist
	Limit       int
	OldestFirst bool // by Progress time
}

type SongsRepository interface {
	// Insert gives song a new ID, or answers ErrSongExists.
	Insert(ctx context.Context, song Song) mo.Result[string]
	Find(ctx context.Context, id string) mo.Result[Song]
	FindKey(ctx context.Context, key string) mo.Result[Song]
	// List is newest Progress first unless filter.OldestFirst.
	List(ctx context.Context, filter SongFilter) mo.Result[[]Song]
	// Replace and MoveProgress save only while the Song is still at was, or answer ErrSongChanged.
	Replace(ctx context.Context, song Song, was Progress) mo.Result[bool]
	// MoveProgress saves only the Progress, its times and the skip, and answers the Song as saved.
	MoveProgress(ctx context.Context, song Song, was Progress) mo.Result[Song]
	// CountByProgress leaves out a Progress no Song is at.
	CountByProgress(ctx context.Context) mo.Result[map[Progress]int]
	// MarkAsked marks the Skipped Songs of ids not asked about yet.
	MarkAsked(ctx context.Context, ids []string, at time.Time) mo.Result[bool]
	Delete(ctx context.Context, id string) mo.Result[bool]
}

// SongJSON keeps texts and their structs as pointers, as Core writes a Tool's answer without escaping & (info.md).
// A list leaves out the notes.
type SongJSON struct {
	ID           string               `json:"id"`
	Title        string               `json:"title"`
	TitleReading *string              `json:"titleReading"`
	Artist       string               `json:"artist"`
	Language     Language             `json:"language"`
	Kind         Kind                 `json:"kind"`
	Crowd        Crowd                `json:"crowd"`
	Karaoke      Karaoke              `json:"karaoke"`
	Links        LinksJSON            `json:"links"`
	Notes        *NotesJSON           `json:"notes,omitempty"`
	Progress     Progress             `json:"progress"`
	Skip         *SkipJSON            `json:"skip"`
	Source       Source               `json:"source"`
	HuntID       mo.Option[string]    `json:"huntId"`
	AddedAt      time.Time            `json:"addedAt"`
	ProgressAt   time.Time            `json:"progressAt"`
	DecidedAt    mo.Option[time.Time] `json:"decidedAt"`
}

// LinksJSON is null for none.
type LinksJSON struct {
	SpotifyTrackID *string `json:"spotifyTrackId"`
	YouTubeURL     *string `json:"youtubeUrl"`
	GeniusURL      *string `json:"geniusUrl"`
}

type NotesJSON struct {
	Gist     string      `json:"gist"`
	Chorus   []QuoteJSON `json:"chorus"`
	Verse    *QuoteJSON  `json:"verse"`
	Japanese *string     `json:"japanese"`
}

type QuoteJSON struct {
	Quote   string `json:"quote"`
	Meaning string `json:"meaning"`
}

// SongSummaryJSON is a Song in the web app's lists.
type SongSummaryJSON struct {
	ID           string            `json:"id"`
	Title        string            `json:"title"`
	TitleReading mo.Option[string] `json:"titleReading"`
	Artist       string            `json:"artist"`
	Language     Language          `json:"language"`
	Kind         Kind              `json:"kind"`
	Crowd        Crowd             `json:"crowd"`
	Progress     Progress          `json:"progress"`
	Links        LinksJSON         `json:"links"`
	Karaoke      Karaoke           `json:"karaoke"`
}

// HomeCardJSON is the Music Home Card.
type HomeCardJSON struct {
	Suggested int                  `json:"suggested"`
	Learning  int                  `json:"learning"`
	Karaoke   int                  `json:"karaoke"`  // Chorus and Full
	NextHunt  mo.Option[time.Time] `json:"nextHunt"` // None while Song Hunts are off or held back
}

type SkipJSON struct {
	Reason  mo.Option[SkipReason] `json:"reason"`
	Note    string                `json:"note"`
	AskedAt mo.Option[time.Time]  `json:"askedAt"`
}

// AddSongJSON is what music_add_song is sent.
type AddSongJSON struct {
	Title        string               `json:"title"`
	TitleReading mo.Option[string]    `json:"titleReading"`
	Artist       string               `json:"artist"`
	Language     Language             `json:"language"`
	Kind         Kind                 `json:"kind"`
	Crowd        Crowd                `json:"crowd"`
	Karaoke      Karaoke              `json:"karaoke"`
	Links        mo.Option[LinksJSON] `json:"links"`
	Notes        mo.Option[NotesJSON] `json:"notes"`
	Progress     mo.Option[Progress]  `json:"progress"`
	HuntID       mo.Option[string]    `json:"huntId"` // the open Song Hunt that suggests it
}

// UpdateSongJSON is what music_update_song is sent: only what changes. Within karaoke and links, only the fields given
// change; notes are replaced whole.
type UpdateSongJSON struct {
	ID           string                     `json:"id"`
	Title        mo.Option[string]          `json:"title"`
	TitleReading mo.Option[string]          `json:"titleReading"`
	Artist       mo.Option[string]          `json:"artist"`
	Language     mo.Option[Language]        `json:"language"`
	Kind         mo.Option[Kind]            `json:"kind"`
	Crowd        mo.Option[Crowd]           `json:"crowd"`
	Karaoke      map[string]mo.Option[bool] `json:"karaoke"`
	Links        mo.Option[LinksJSON]       `json:"links"`
	Notes        mo.Option[NotesJSON]       `json:"notes"`
	Progress     mo.Option[Progress]        `json:"progress"`
	Skip         mo.Option[SkipChangeJSON]  `json:"skip"`
}

type SkipChangeJSON struct {
	Reason mo.Option[SkipReason] `json:"reason"`
	Note   mo.Option[string]     `json:"note"`
}
