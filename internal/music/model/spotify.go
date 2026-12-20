package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// Spotify is Nando's connection to the Owner's Spotify, under spotify in the settings document (ADR 0022). No
// answer carries its tokens.
type Spotify struct {
	Tokens      mo.Option[SpotifyTokens] `bson:"tokens"`      // None while not connected
	ConnectedAt mo.Option[time.Time]     `bson:"connectedAt"` // None while not connected
	// The playlists' IDs are "" until Nando creates them, and kept on disconnecting, as the playlists stay.
	InboxPlaylistID   string                `bson:"inboxPlaylistId"`
	KaraokePlaylistID string                `bson:"karaokePlaylistId"`
	LastSync          mo.Option[SyncRecord] `bson:"lastSync"`
	// Changes counts the Song changes that touched the playlists, and Synced those the last good sync covered.
	Changes int64 `bson:"changes"`
	Synced  int64 `bson:"synced"`
}

type SpotifyTokens struct {
	Refresh   string    `bson:"refresh"`
	Access    string    `bson:"access"`
	ExpiresAt time.Time `bson:"expiresAt"`
}

// SyncRecord is how a Playlist Sync went: Error is "" if it didn't fail.
type SyncRecord struct {
	At    time.Time `bson:"at"`
	Error string    `bson:"error"`
}

// SpotifyRepository writes only its own fields of the settings document, so it never undoes another change.
type SpotifyRepository interface {
	// Find answers an empty Spotify if nothing is kept.
	Find(ctx context.Context) mo.Result[Spotify]
	Connect(ctx context.Context, tokens SpotifyTokens, at time.Time) mo.Result[bool]
	// Refresh replaces the tokens only while the kept refresh token is still was, or answers Core's
	// utils.ErrNotFound.
	Refresh(ctx context.Context, was string, tokens SpotifyTokens) mo.Result[bool]
	// Disconnect forgets the tokens, given a refresh token only while it is still kept.
	Disconnect(ctx context.Context, refresh string) mo.Result[bool]
	SavePlaylists(ctx context.Context, inbox, karaoke string) mo.Result[bool]
	// SaveSync keeps record, and for a good sync that it covered the first synced changes.
	SaveSync(ctx context.Context, record SyncRecord, synced int64) mo.Result[bool]
	CountChange(ctx context.Context) mo.Result[bool]
}

// SpotifyStatesRepository keeps each connect's state, by its hash, until its callback.
type SpotifyStatesRepository interface {
	Insert(ctx context.Context, hash string, expiresAt time.Time) mo.Result[bool]
	// Take deletes the state, and answers whether it was kept and unexpired at now.
	Take(ctx context.Context, hash string, now time.Time) mo.Result[bool]
}

// SpotifyJSON never has a token.
type SpotifyJSON struct {
	Connected   bool                 `json:"connected"`
	ConnectedAt mo.Option[time.Time] `json:"connectedAt"`
	LastSync    *SyncRecordJSON      `json:"lastSync"`
}

type SyncRecordJSON struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Error string    `json:"error"`
}
