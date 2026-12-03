package model

import (
	"context"
	"errors"
	"time"
)

// Language is the language a Song is sung in.
type Language string

const (
	English  Language = "en"
	Japanese Language = "ja"
	Spanish  Language = "es"
)

// Kind says whether a Song is a Classic, one everyone knows and keeps
// knowing, or Trending, on this month's charts.
type Kind string

const (
	Classic  Kind = "classic"
	Trending Kind = "trending"
)

// Crowd is who will sing along to a Song.
type Crowd string

const (
	// JapaneseCrowd is Japanese people, most foreigners not knowing it.
	JapaneseCrowd Crowd = "japanese"
	// InternationalCrowd is foreigners, Japanese people maybe not knowing it.
	InternationalCrowd Crowd = "international"
	Both               Crowd = "both"
)

// Progress is where a Song stands for the Owner.
type Progress string

const (
	// Suggested is in the Inbox, waiting for the Owner.
	Suggested Progress = "suggested"
	// Learning is kept, and in the Karaoke Playlist.
	Learning Progress = "learning"
	// Chorus is the Owner can sing the chorus: the goal.
	Chorus Progress = "chorus"
	// Full is the Owner can sing the whole song: a bonus.
	Full    Progress = "full"
	Skipped Progress = "skipped"
)

// SkipReason is why the Owner skipped a Song, in one tap.
type SkipReason string

const (
	NotMyVibe   SkipReason = "not_my_vibe"
	TooHard     SkipReason = "too_hard"
	NobodySings SkipReason = "nobody_sings"
	OtherReason SkipReason = "other"
)

// Source is where a Song came from.
type Source string

const (
	// FromHunt is a Song the Music Assistant suggested in a Song Hunt.
	FromHunt Source = "hunt"
	// FromOwner is a Song the Owner added themselves.
	FromOwner Source = "owner"
)

// Song is a song the Owner may learn to sing at karaoke. Nando never holds
// its lyrics (ADR 0022).
type Song struct {
	ID string `bson:"_id"`
	// Key is the Song's normalized title and artist, unique among Songs.
	Key   string `bson:"key"`
	Title string `bson:"title"`
	// TitleReading is the kana or romaji reading of a Japanese title, or "".
	TitleReading string   `bson:"titleReading"`
	Artist       string   `bson:"artist"`
	Language     Language `bson:"language"`
	Kind         Kind     `bson:"kind"`
	Crowd        Crowd    `bson:"crowd"`
	Karaoke      Karaoke  `bson:"karaoke"`
	Links        Links    `bson:"links"`
	Notes        Notes    `bson:"notes"`
	Progress     Progress `bson:"progress"`
	// Skip is why the Owner skipped the Song, only while it is Skipped.
	Skip   *Skip  `bson:"skip"`
	Source Source `bson:"source"`
	// HuntID is the Song Hunt that suggested the Song, or nil for one the
	// Owner added, or suggested before Song Hunts came.
	HuntID  *string   `bson:"huntId"`
	AddedAt time.Time `bson:"addedAt"`
	// ProgressAt is when the Progress last changed.
	ProgressAt time.Time `bson:"progressAt"`
	// DecidedAt is when the Song left Suggested, nil until it does.
	DecidedAt *time.Time `bson:"decidedAt"`
}

// Karaoke is whether the Song is on DAM and on JOYSOUND, Japan's two karaoke
// systems: nil if unchecked.
type Karaoke struct {
	DAM      *bool `bson:"dam" json:"dam"`
	Joysound *bool `bson:"joysound" json:"joysound"`
}

// Links are where the Owner hears the Song or reads its lyrics; "" for none.
type Links struct {
	// SpotifyTrackID is the bare 22-character ID of the Song's Spotify track.
	SpotifyTrackID string `bson:"spotifyTrackId"`
	YouTubeURL     string `bson:"youtubeUrl"`
	GeniusURL      string `bson:"geniusUrl"`
}

// Notes are a Song's Song Notes: Claude's own words about it, in English,
// with only short quotes of it.
type Notes struct {
	// Gist is what the Song is about, and why everyone knows it.
	Gist string `bson:"gist"`
	// Chorus is what the chorus's lines mean, 1 to 12 of them.
	Chorus []Quote `bson:"chorus"`
	// Verse is a verse highlight, or nil.
	Verse *Quote `bson:"verse"`
	// Japanese is the chorus's readings and grammar, only for a Japanese
	// Song, or "".
	Japanese string `bson:"japanese"`
}

// Quote points to a line of a Song with a few of its words, and says what
// the line means.
type Quote struct {
	Quote   string `bson:"quote"`
	Meaning string `bson:"meaning"`
}

// Skip is why the Owner skipped a Song.
type Skip struct {
	// Reason is the Skip Reason, or nil.
	Reason *SkipReason `bson:"reason"`
	// Note is what the Owner said about an other Skip, or "".
	Note string `bson:"note"`
	// AskedAt is when the Music Assistant asked what put the Owner off, or
	// nil.
	AskedAt *time.Time `bson:"askedAt"`
}

// ErrSongExists is a Song added, or changed, to the title and artist of
// another Song.
var ErrSongExists = errors.New("a Song with that title and artist exists")

// ErrSongChanged is a Song whose Progress changed between reading it and
// saving a change to it.
var ErrSongChanged = errors.New("the Song's Progress changed meanwhile")

// SongFilter is which Songs a list holds: all where a field is empty.
type SongFilter struct {
	Progress []Progress
	Language Language
	Crowd    Crowd
	Kind     Kind
	// Query is text in the title, its reading or the artist.
	Query string
	Limit int
	// OldestFirst lists the oldest Progress first, rather than the newest.
	OldestFirst bool
}

// SongsRepository reads and writes the songs collection.
type SongsRepository interface {
	// Insert adds song with a new ID, which it returns, or ErrSongExists.
	Insert(ctx context.Context, song Song) (string, error)
	// Find returns the Song with id, or Core's utils.ErrNotFound.
	Find(ctx context.Context, id string) (Song, error)
	// FindKey returns the Song with key, or Core's utils.ErrNotFound.
	FindKey(ctx context.Context, key string) (Song, error)
	// List returns the Songs filter holds, newest Progress first unless
	// filter.OldestFirst.
	List(ctx context.Context, filter SongFilter) ([]Song, error)
	// Replace saves song over the Song with its ID while that Song is still
	// at Progress was, or returns ErrSongChanged if it isn't, ErrSongExists,
	// or Core's utils.ErrNotFound.
	Replace(ctx context.Context, song Song, was Progress) error
	// MoveProgress saves only song's Progress, its time, decidedAt and skip
	// over the Song with its ID while that Song is still at Progress was,
	// leaving its other fields as they are saved, and returns the Song as
	// saved; or ErrSongChanged if it isn't at was, or Core's
	// utils.ErrNotFound.
	MoveProgress(ctx context.Context, song Song, was Progress) (Song, error)
	// CountByProgress returns how many Songs are at each Progress, leaving
	// out a Progress no Song is at.
	CountByProgress(ctx context.Context) (map[Progress]int, error)
	// MarkAsked sets skip.askedAt to at on each Skipped Song of ids not asked
	// about yet, leaving the rest of the Song as it is saved.
	MarkAsked(ctx context.Context, ids []string, at time.Time) error
	// Delete removes the Song with id, or returns Core's utils.ErrNotFound.
	Delete(ctx context.Context, id string) error
}

// The JSON shapes below are what the Tools answer with and are sent.

// SongJSON is a Song as the Tools answer it. A list's summaries leave out
// the notes.
type SongJSON struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	TitleReading *string    `json:"titleReading"`
	Artist       string     `json:"artist"`
	Language     Language   `json:"language"`
	Kind         Kind       `json:"kind"`
	Crowd        Crowd      `json:"crowd"`
	Karaoke      Karaoke    `json:"karaoke"`
	Links        LinksJSON  `json:"links"`
	Notes        *NotesJSON `json:"notes,omitempty"`
	Progress     Progress   `json:"progress"`
	Skip         *SkipJSON  `json:"skip"`
	Source       Source     `json:"source"`
	HuntID       *string    `json:"huntId"`
	AddedAt      time.Time  `json:"addedAt"`
	ProgressAt   time.Time  `json:"progressAt"`
	DecidedAt    *time.Time `json:"decidedAt"`
}

// LinksJSON is a Song's links, null for none.
type LinksJSON struct {
	SpotifyTrackID *string `json:"spotifyTrackId"`
	YouTubeURL     *string `json:"youtubeUrl"`
	GeniusURL      *string `json:"geniusUrl"`
}

// NotesJSON is a Song's Song Notes.
type NotesJSON struct {
	Gist     string      `json:"gist"`
	Chorus   []QuoteJSON `json:"chorus"`
	Verse    *QuoteJSON  `json:"verse"`
	Japanese *string     `json:"japanese"`
}

// QuoteJSON is a quote of a Song and what its line means.
type QuoteJSON struct {
	Quote   string `json:"quote"`
	Meaning string `json:"meaning"`
}

// SongSummaryJSON is a Song as the web app's lists give it.
type SongSummaryJSON struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	TitleReading *string   `json:"titleReading"`
	Artist       string    `json:"artist"`
	Language     Language  `json:"language"`
	Kind         Kind      `json:"kind"`
	Crowd        Crowd     `json:"crowd"`
	Progress     Progress  `json:"progress"`
	Links        LinksJSON `json:"links"`
	Karaoke      Karaoke   `json:"karaoke"`
}

// HomeCardJSON is the Music Home Card: how many Songs are in the Inbox, at
// Learning and in the Karaoke List, and the next Song Hunt.
type HomeCardJSON struct {
	Suggested int `json:"suggested"`
	Learning  int `json:"learning"`
	// Karaoke counts the Chorus and Full Songs.
	Karaoke int `json:"karaoke"`
	// NextHunt is when Nando next asks for a Song Hunt, or nil while Song
	// Hunts are off or held back.
	NextHunt *time.Time `json:"nextHunt"`
}

// SkipJSON is why the Owner skipped a Song.
type SkipJSON struct {
	Reason  *SkipReason `json:"reason"`
	Note    string      `json:"note"`
	AskedAt *time.Time  `json:"askedAt"`
}

// AddSongJSON is what music_add_song is sent.
type AddSongJSON struct {
	Title        string     `json:"title"`
	TitleReading *string    `json:"titleReading"`
	Artist       string     `json:"artist"`
	Language     Language   `json:"language"`
	Kind         Kind       `json:"kind"`
	Crowd        Crowd      `json:"crowd"`
	Karaoke      Karaoke    `json:"karaoke"`
	Links        *LinksJSON `json:"links"`
	Notes        *NotesJSON `json:"notes"`
	Progress     *Progress  `json:"progress"`
	// HuntID is the open Song Hunt that suggests the Song, or nil.
	HuntID *string `json:"huntId"`
}

// UpdateSongJSON is what music_update_song is sent: the id of the Song, and
// the fields that change. Within karaoke and links, only the fields given
// change; notes are replaced whole.
type UpdateSongJSON struct {
	ID           string           `json:"id"`
	Title        *string          `json:"title"`
	TitleReading *string          `json:"titleReading"`
	Artist       *string          `json:"artist"`
	Language     *Language        `json:"language"`
	Kind         *Kind            `json:"kind"`
	Crowd        *Crowd           `json:"crowd"`
	Karaoke      map[string]*bool `json:"karaoke"`
	Links        *LinksJSON       `json:"links"`
	Notes        *NotesJSON       `json:"notes"`
	Progress     *Progress        `json:"progress"`
	Skip         *SkipChangeJSON  `json:"skip"`
}

// SkipChangeJSON is the fields of a Song's skip that change.
type SkipChangeJSON struct {
	Reason *SkipReason `json:"reason"`
	Note   *string     `json:"note"`
}
