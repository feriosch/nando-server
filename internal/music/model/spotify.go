package model

import (
	"context"
	"time"
)

// Spotify is what Nando keeps of its connection to the Owner's Spotify, in
// Music's settings document under spotify (ADR 0022). Only the server ever
// reads its tokens: no answer carries them.
type Spotify struct {
	// Tokens are nil while Nando isn't connected.
	Tokens *SpotifyTokens `bson:"tokens"`
	// ConnectedAt is when the Owner last connected Spotify, nil while Nando
	// isn't connected.
	ConnectedAt *time.Time `bson:"connectedAt"`
	// InboxPlaylistID and KaraokePlaylistID are the Inbox Playlist's and the
	// Karaoke Playlist's Spotify IDs, "" until Nando creates them. They are
	// kept when the Owner disconnects, as the playlists stay in Spotify.
	InboxPlaylistID   string `bson:"inboxPlaylistId"`
	KaraokePlaylistID string `bson:"karaokePlaylistId"`
	// LastSync is how the last Playlist Sync went, nil until the first.
	LastSync *SyncRecord `bson:"lastSync"`
	// Changes counts the Song changes that touched the playlists, and
	// Synced is how many of them the last good sync covered: a sync started
	// for a change may never finish, so the tick makes up for it while
	// Synced is behind.
	Changes int64 `bson:"changes"`
	Synced  int64 `bson:"synced"`
}

// SpotifyTokens are Nando's OAuth tokens for the Owner's Spotify.
type SpotifyTokens struct {
	Refresh   string    `bson:"refresh"`
	Access    string    `bson:"access"`
	ExpiresAt time.Time `bson:"expiresAt"`
}

// SyncRecord is how a Playlist Sync went: when it ran, and why it failed,
// "" if it didn't.
type SyncRecord struct {
	At    time.Time `bson:"at"`
	Error string    `bson:"error"`
}

// SpotifyRepository reads and writes the spotify part of Music's settings
// document. Each change writes only its own fields, so a change to the
// settings, or another to the connection, is never undone by it.
type SpotifyRepository interface {
	// Find returns what Nando keeps of its connection, empty if nothing.
	Find(ctx context.Context) (Spotify, error)
	// Connect keeps tokens, from the Owner connecting Spotify at at.
	Connect(ctx context.Context, tokens SpotifyTokens, at time.Time) error
	// Refresh replaces the tokens with tokens, only while the refresh token
	// kept is still was: it returns Core's utils.ErrNotFound if the Owner
	// disconnected, or connected again, meanwhile.
	Refresh(ctx context.Context, was string, tokens SpotifyTokens) error
	// Disconnect forgets the tokens, or, given a refresh token, forgets
	// them only while that one is still kept.
	Disconnect(ctx context.Context, refresh string) error
	// SavePlaylists keeps the playlists' IDs.
	SavePlaylists(ctx context.Context, inbox, karaoke string) error
	// SaveSync keeps how the last Playlist Sync went, and, for one that went
	// well, that it covered the first synced Song changes.
	SaveSync(ctx context.Context, record SyncRecord, synced int64) error
	// CountChange counts a Song change that touches the playlists.
	CountChange(ctx context.Context) error
}

// SpotifyStatesRepository keeps the state of each connect until its
// callback, by its hash: single-use and short-lived.
type SpotifyStatesRepository interface {
	// Insert keeps the state with hash until expiresAt.
	Insert(ctx context.Context, hash string, expiresAt time.Time) error
	// Take deletes the state with hash and reports whether it was kept and
	// not expired at now.
	Take(ctx context.Context, hash string, now time.Time) (bool, error)
}

// SpotifyJSON is the spotify part of the settings as the Tools and the web
// app read it: never a token.
type SpotifyJSON struct {
	Connected   bool            `json:"connected"`
	ConnectedAt *time.Time      `json:"connectedAt"`
	LastSync    *SyncRecordJSON `json:"lastSync"`
}

// SyncRecordJSON is how the last Playlist Sync went.
type SyncRecordJSON struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Error string    `json:"error"`
}
