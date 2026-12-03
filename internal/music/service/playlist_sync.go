package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
)

// syncTimeout is the longest a Playlist Sync runs.
const syncTimeout = 30 * time.Second

// Sync runs a Playlist Sync now, after any running one, and records how it
// went in lastSync: making the Inbox Playlist and the Karaoke Playlist match
// the Songs, creating either one Nando has no ID for, or whose ID Spotify no
// longer knows. It returns the record, or nil if Nando isn't connected to
// Spotify, when nothing runs. It runs on a context detached from ctx, as a
// sync half done is worth finishing. Only an error reading the connection or
// saving the record is returned: any other, Spotify's or Nando's own during
// the sync, such as reading the Songs, is recorded, Nando's also logged.
func (s *SpotifyService) Sync(ctx context.Context) (*model.SyncRecord, error) {
	if !s.configured() {
		return nil, nil
	}
	s.syncing.Lock()
	defer s.syncing.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), syncTimeout)
	defer cancel()
	spotify, err := s.spotify.Find(ctx)
	if err != nil || spotify.Tokens == nil {
		return nil, err
	}
	err = s.match(ctx, spotify)
	if errors.Is(err, errDisconnected) {
		// The Owner disconnected meanwhile: nothing to record.
		return nil, nil
	}
	record := model.SyncRecord{At: s.now()}
	var spotifyErr *spotifyError
	switch {
	case errors.As(err, &spotifyErr) || errors.Is(err, errUnreachable) || errors.Is(err, errReconnect):
		record.Error = err.Error()
	case errors.Is(err, context.DeadlineExceeded):
		record.Error = "the Playlist Sync took over 30 seconds: Nando tries again at the next one"
	case err != nil:
		log.Printf("Playlist Sync: %v", err)
		record.Error = "something went wrong in Nando: its logs say what"
	}
	// Recorded even when the sync ran out of time.
	saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelSave()
	if err := s.spotify.SaveSync(saveCtx, record, spotify.Changes); err != nil {
		return nil, err
	}
	return &record, nil
}

// syncInterval is how often the tick runs a Playlist Sync while the last
// one went well, to undo changes made in Spotify.
const syncInterval = 24 * time.Hour

// RunAtTick runs a Playlist Sync once a day, and at every tick while the
// last one failed or a Song change is left unsynced, its background sync
// stopped short. It never fails the tick: a sync's error is in lastSync, and
// any other is logged.
func (s *SpotifyService) RunAtTick(ctx context.Context) error {
	if !s.configured() {
		return nil
	}
	spotify, err := s.spotify.Find(ctx)
	if err != nil {
		log.Printf("Playlist Sync at the tick: %v", err)
		return nil
	}
	last := spotify.LastSync
	if spotify.Tokens == nil || last != nil && last.Error == "" && s.core.Now().Sub(last.At) < syncInterval &&
		spotify.Synced >= spotify.Changes {
		return nil
	}
	if _, err := s.Sync(ctx); err != nil {
		log.Printf("Playlist Sync at the tick: %v", err)
	}
	return nil
}

// SongChanged starts a Playlist Sync in the background if the change from
// before to after, either nil for a Song added or deleted, touches the
// playlists: one Song leaving, joining or moving between them, or changing
// its track in one. It counts the change first, for the tick to make up for
// a sync that never finishes, but never waits for the sync.
func (s *SpotifyService) SongChanged(ctx context.Context, before, after *model.Song) {
	if !s.configured() || placeOf(before) == placeOf(after) {
		return
	}
	if err := s.spotify.CountChange(ctx); err != nil {
		log.Printf("count a Song change for the Playlist Sync: %v", err)
	}
	s.syncInBackground()
}

// place is where a Song stands in the playlists: the playlist it is in, by
// name, and its track there; empty if it is in neither.
type place struct{ playlist, track string }

func placeOf(song *model.Song) place {
	if song == nil || song.Links.SpotifyTrackID == "" {
		return place{}
	}
	for _, p := range []playlist{inboxPlaylist, karaokePlaylist} {
		if slices.Contains(p.progresses, song.Progress) {
			return place{p.name, song.Links.SpotifyTrackID}
		}
	}
	return place{}
}

// syncInBackground runs a Playlist Sync in the background. Asked for while
// one runs there, it runs one more after it, which covers every change made
// meanwhile.
func (s *SpotifyService) syncInBackground() {
	s.pending.Lock()
	defer s.pending.Unlock()
	if s.running {
		s.again = true
		return
	}
	s.running = true
	done := make(chan struct{})
	s.done = done
	go func() {
		defer close(done)
		for {
			if _, err := s.Sync(context.Background()); err != nil {
				log.Printf("Playlist Sync: %v", err)
			}
			s.pending.Lock()
			if !s.again {
				s.running = false
				s.pending.Unlock()
				return
			}
			s.again = false
			s.pending.Unlock()
		}
	}()
}

// errDisconnected is the Owner disconnecting Spotify during a sync.
var errDisconnected = errors.New("the Owner disconnected Spotify")

// errReconnect is Spotify refusing Nando's refresh token: the Owner must
// connect again.
var errReconnect = errors.New("Spotify no longer accepts Nando's connection: connect Spotify again in Music's settings")

// playlist is one of the two playlists Nando keeps.
type playlist struct {
	name, description string
	// progresses are the Progresses of the Songs it holds.
	progresses []model.Progress
}

// The Inbox Playlist and the Karaoke Playlist.
var (
	inboxPlaylist = playlist{
		name:        "Nando Inbox",
		description: "Nando's Inbox Playlist: the Songs it suggests, to hear before you decide. Nando keeps it, and undoes changes made here.",
		progresses:  []model.Progress{model.Suggested},
	}
	karaokePlaylist = playlist{
		name:        "Nando Karaoke",
		description: "Nando's Karaoke Playlist: the Songs you are learning or can sing. Nando keeps it, and undoes changes made here.",
		progresses:  []model.Progress{model.Learning, model.Chorus, model.Full},
	}
)

// match makes both playlists match the Songs, by spotify's tokens and
// playlist IDs.
func (s *SpotifyService) match(ctx context.Context, spotify model.Spotify) error {
	token, err := s.accessToken(ctx, *spotify.Tokens)
	if err != nil {
		return err
	}
	songs, err := s.songs.List(ctx, model.SongFilter{Progress: slices.Concat(inboxPlaylist.progresses, karaokePlaylist.progresses)})
	if err != nil {
		return err
	}
	ids := []*string{&spotify.InboxPlaylistID, &spotify.KaraokePlaylistID}
	for i, p := range []playlist{inboxPlaylist, karaokePlaylist} {
		id := ids[i]
		var have []string
		if *id != "" {
			have, err = s.readItems(ctx, token, *id)
			var spotifyErr *spotifyError
			if errors.As(err, &spotifyErr) && spotifyErr.status == http.StatusNotFound {
				// Deleted in Spotify: Nando makes it again.
				*id, have, err = "", nil, nil
			}
			if err != nil {
				return err
			}
		}
		if *id == "" {
			if *id, err = s.createPlaylist(ctx, token, p); err != nil {
				return err
			}
			if err := s.spotify.SavePlaylists(ctx, spotify.InboxPlaylistID, spotify.KaraokePlaylistID); err != nil {
				return err
			}
		}
		if err := s.matchPlaylist(ctx, token, *id, have, p.uris(songs)); err != nil {
			return err
		}
	}
	return nil
}

// uris are the Spotify URIs of the tracks of the Songs p holds, of songs.
func (p playlist) uris(songs []model.Song) []string {
	uris := []string{}
	for _, song := range songs {
		if slices.Contains(p.progresses, song.Progress) && song.Links.SpotifyTrackID != "" {
			uris = append(uris, "spotify:track:"+song.Links.SpotifyTrackID)
		}
	}
	return uris
}

// batch is the most items Spotify adds to or removes from a playlist in one
// request.
const batch = 100

// matchPlaylist makes the playlist with id, which holds the items have, hold
// the tracks want once each, in no particular order: it removes what
// shouldn't be there, and every track that is there more than once, then
// adds what's missing.
func (s *SpotifyService) matchPlaylist(ctx context.Context, token, id string, have, want []string) error {
	count, wanted := map[string]int{}, map[string]bool{}
	for _, uri := range have {
		count[uri]++
	}
	var remove, add []string
	for _, uri := range want {
		// A track there more than once is removed, then added once.
		if count[uri] != 1 && !wanted[uri] {
			add = append(add, uri)
		}
		wanted[uri] = true
	}
	for uri, n := range count {
		if n > 1 || !wanted[uri] {
			remove = append(remove, uri)
		}
	}
	slices.Sort(remove)
	path := "/playlists/" + url.PathEscape(id) + "/items"
	for chunk := range slices.Chunk(remove, batch) {
		items := []map[string]string{}
		for _, uri := range chunk {
			items = append(items, map[string]string{"uri": uri})
		}
		if err := s.call(ctx, token, http.MethodDelete, path, map[string]any{"items": items}, nil); err != nil {
			return err
		}
	}
	for chunk := range slices.Chunk(add, batch) {
		if err := s.call(ctx, token, http.MethodPost, path, map[string]any{"uris": chunk}, nil); err != nil {
			return err
		}
	}
	return nil
}

// pageSize is the most items Spotify answers a page of a playlist with.
const pageSize = 50

// readItems is the URI of every item in the playlist with id, paging
// through all of it. An item with no track, such as one no longer
// available, is left out.
func (s *SpotifyService) readItems(ctx context.Context, token, id string) ([]string, error) {
	uris := []string{}
	for offset := 0; ; {
		var page struct {
			Items []struct {
				// Item is the track, which the older shape called Track.
				Item  *struct{ URI string } `json:"item"`
				Track *struct{ URI string } `json:"track"`
			} `json:"items"`
			Next *string `json:"next"`
		}
		path := fmt.Sprintf("/playlists/%s/items?limit=%d&offset=%d", url.PathEscape(id), pageSize, offset)
		if err := s.call(ctx, token, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			track := cmp.Or(item.Item, item.Track)
			if track != nil && track.URI != "" {
				uris = append(uris, track.URI)
			}
		}
		if page.Next == nil || len(page.Items) == 0 {
			return uris, nil
		}
		offset += len(page.Items)
	}
}

// accessToken is an access token for the Web API, from tokens, refreshed
// first if it expires within a minute.
func (s *SpotifyService) accessToken(ctx context.Context, tokens model.SpotifyTokens) (string, error) {
	if s.core.Now().Before(tokens.ExpiresAt.Add(-time.Minute)) {
		return tokens.Access, nil
	}
	fresh, err := s.requestTokens(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tokens.Refresh}}, tokens.Refresh)
	var refused *tokenError
	if errors.As(err, &refused) && refused.code == "invalid_grant" {
		// The Owner removed Nando's access in Spotify, or the refresh token
		// expired: only connecting again helps.
		if err := s.spotify.Disconnect(ctx, tokens.Refresh); err != nil {
			return "", err
		}
		return "", errReconnect
	}
	if err != nil {
		return "", err
	}
	err = s.spotify.Refresh(ctx, tokens.Refresh, fresh)
	if errors.Is(err, coreutils.ErrNotFound) {
		return "", errDisconnected
	}
	return fresh.Access, err
}

// createPlaylist creates p, private, in the Owner's Spotify, and returns its
// ID.
func (s *SpotifyService) createPlaylist(ctx context.Context, token string, p playlist) (string, error) {
	var created struct {
		ID string `json:"id"`
	}
	err := s.call(ctx, token, http.MethodPost, "/me/playlists",
		map[string]any{"name": p.name, "public": false, "description": p.description}, &created)
	if err == nil && created.ID == "" {
		err = errors.New("Spotify created a playlist without an ID")
	}
	return created.ID, err
}

// spotifyError is the Web API answering a request with an error status.
type spotifyError struct {
	status       int
	method, path string
	// retryAfter is how long a 429 asks to wait, or -1 if it doesn't say.
	retryAfter time.Duration
}

func (e *spotifyError) Error() string {
	if e.status == http.StatusForbidden {
		// Since March 2026, a Development Mode app works only while its
		// owner has Premium (ADR 0022).
		return "Spotify refused: is the Owner's Premium active?"
	}
	if e.status == http.StatusTooManyRequests {
		return fmt.Sprintf("Spotify answered 429, Too Many Requests, to %s %s: Nando tries again at the next sync", e.method, e.path)
	}
	return fmt.Sprintf("Spotify answered %d to %s %s", e.status, e.method, e.path)
}

// maxRetryAfter is the longest a Playlist Sync waits for Spotify when it
// answers 429, Too Many Requests.
const maxRetryAfter = 30 * time.Second

// call sends method to the Web API's path, under its URL, with token and
// body as JSON, if not nil, and decodes the answer into out, if not nil. A
// 429 is tried once more after its Retry-After, if that is at most
// maxRetryAfter: else the sync gives up until the next one.
func (s *SpotifyService) call(ctx context.Context, token, method, path string, body, out any) error {
	err := s.callOnce(ctx, token, method, path, body, out)
	var spotifyErr *spotifyError
	if !errors.As(err, &spotifyErr) || spotifyErr.status != http.StatusTooManyRequests ||
		spotifyErr.retryAfter < 0 || spotifyErr.retryAfter > maxRetryAfter {
		return err
	}
	select {
	case <-time.After(spotifyErr.retryAfter):
	case <-ctx.Done():
		return ctx.Err()
	}
	return s.callOnce(ctx, token, method, path, body, out)
}

// callOnce is call without trying again.
func (s *SpotifyService) callOnce(ctx context.Context, token, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, s.cfg.APIURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		spotifyErr := &spotifyError{status: resp.StatusCode, method: method, path: pathOnly(path), retryAfter: -1}
		if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds >= 0 {
			spotifyErr.retryAfter = time.Duration(seconds) * time.Second
		}
		return spotifyErr
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 10<<20)).Decode(out); err != nil {
		return fmt.Errorf("Spotify's answer to %s %s isn't JSON: %w", method, pathOnly(path), err)
	}
	return nil
}

// pathOnly is path without its query.
func pathOnly(path string) string {
	u, err := url.Parse(path)
	if err != nil {
		return path
	}
	return u.Path
}
