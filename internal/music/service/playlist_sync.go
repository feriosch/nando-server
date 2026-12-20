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

	"github.com/samber/mo"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
)

const syncTimeout = 30 * time.Second

// Sync runs a Playlist Sync after any running one, and answers its record, or None while not connected. It answers
// only an error reading the connection or saving the record: the others are recorded.
func (s *SpotifyService) Sync(ctx context.Context) mo.Result[mo.Option[model.SyncRecord]] {
	none := mo.Ok(mo.None[model.SyncRecord]())
	if !s.configured() {
		return none
	}
	s.syncing.Lock()
	defer s.syncing.Unlock()
	// Detached, as a sync half done is worth finishing.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), syncTimeout)
	defer cancel()
	found := s.spotify.Find(ctx)
	if found.IsError() {
		return mo.Err[mo.Option[model.SyncRecord]](found.Error())
	}
	spotify := found.MustGet()
	if spotify.Tokens.IsAbsent() {
		return none
	}
	err := s.match(ctx, spotify)
	if errors.Is(err, errDisconnected) {
		return none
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
	if saved := s.spotify.SaveSync(saveCtx, record, spotify.Changes); saved.IsError() {
		return mo.Err[mo.Option[model.SyncRecord]](saved.Error())
	}
	return mo.Ok(mo.Some(record))
}

// syncInterval undoes changes made in Spotify.
const syncInterval = 24 * time.Hour

// RunAtTick never fails the tick: a sync's error is in lastSync, and any other is logged.
func (s *SpotifyService) RunAtTick(ctx context.Context) error {
	if !s.configured() {
		return nil
	}
	found := s.spotify.Find(ctx)
	if found.IsError() {
		log.Printf("Playlist Sync at the tick: %v", found.Error())
		return nil
	}
	spotify := found.MustGet()
	last, synced := spotify.LastSync.Get()
	if spotify.Tokens.IsAbsent() || synced && last.Error == "" && s.core.Now().Sub(last.At) < syncInterval &&
		spotify.Synced >= spotify.Changes {
		return nil
	}
	if result := s.Sync(ctx); result.IsError() {
		log.Printf("Playlist Sync at the tick: %v", result.Error())
	}
	return nil
}

// SongChanged syncs in the background if the change moved a track in the playlists; before is None for a Song added,
// after for one deleted. It counts the change first, for the tick to make up for a sync that never finishes.
func (s *SpotifyService) SongChanged(ctx context.Context, before, after mo.Option[model.Song]) {
	if !s.configured() || placeOf(before) == placeOf(after) {
		return
	}
	if counted := s.spotify.CountChange(ctx); counted.IsError() {
		log.Printf("count a Song change for the Playlist Sync: %v", counted.Error())
	}
	s.syncInBackground()
}

// place is a Song's playlist, by name, and its track there: empty if in neither.
type place struct{ playlist, track string }

func placeOf(option mo.Option[model.Song]) place {
	song, ok := option.Get()
	if !ok || song.Links.SpotifyTrackID == "" {
		return place{}
	}
	for _, p := range []playlist{inboxPlaylist, karaokePlaylist} {
		if slices.Contains(p.progresses, song.Progress) {
			return place{p.name, song.Links.SpotifyTrackID}
		}
	}
	return place{}
}

// syncInBackground, asked while a sync runs, runs one more after it, covering every change made meanwhile.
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
			if result := s.Sync(context.Background()); result.IsError() {
				log.Printf("Playlist Sync: %v", result.Error())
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

// errDisconnected is the Owner disconnecting during a sync: nothing to record.
var errDisconnected = errors.New("the Owner disconnected Spotify")

var errReconnect = errors.New("Spotify no longer accepts Nando's connection: connect Spotify again in Music's settings")

type playlist struct {
	name, description string
	progresses        []model.Progress // of the Songs it holds
}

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

// match makes both playlists match the Songs, creating one Nando has no ID for or Spotify no longer knows.
func (s *SpotifyService) match(ctx context.Context, spotify model.Spotify) error {
	token := s.accessToken(ctx, spotify.Tokens.MustGet())
	if token.IsError() {
		return token.Error()
	}
	songs := s.songs.List(ctx, model.SongFilter{Progress: slices.Concat(inboxPlaylist.progresses, karaokePlaylist.progresses)})
	if songs.IsError() {
		return songs.Error()
	}
	ids := []*string{&spotify.InboxPlaylistID, &spotify.KaraokePlaylistID}
	for i, p := range []playlist{inboxPlaylist, karaokePlaylist} {
		id := ids[i]
		var have []string
		if *id != "" {
			items := s.readItems(ctx, token.MustGet(), *id)
			var spotifyErr *spotifyError
			if errors.As(items.Error(), &spotifyErr) && spotifyErr.status == http.StatusNotFound {
				// Deleted in Spotify: Nando makes it again.
				*id, items = "", mo.Ok[[]string](nil)
			}
			if items.IsError() {
				return items.Error()
			}
			have = items.MustGet()
		}
		if *id == "" {
			created := s.createPlaylist(ctx, token.MustGet(), p)
			if created.IsError() {
				return created.Error()
			}
			*id = created.MustGet()
			if saved := s.spotify.SavePlaylists(ctx, spotify.InboxPlaylistID, spotify.KaraokePlaylistID); saved.IsError() {
				return saved.Error()
			}
		}
		if err := s.matchPlaylist(ctx, token.MustGet(), *id, have, p.uris(songs.MustGet())); err != nil {
			return err
		}
	}
	return nil
}

// uris are of the tracks of the Songs p holds.
func (p playlist) uris(songs []model.Song) []string {
	uris := []string{}
	for _, song := range songs {
		if slices.Contains(p.progresses, song.Progress) && song.Links.SpotifyTrackID != "" {
			uris = append(uris, "spotify:track:"+song.Links.SpotifyTrackID)
		}
	}
	return uris
}

// batch is the most items Spotify adds or removes in one request.
const batch = 100

// matchPlaylist makes the playlist hold each track of want once, in no particular order.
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

const pageSize = 50

// readItems leaves out an item with no track, such as one no longer available.
func (s *SpotifyService) readItems(ctx context.Context, token, id string) mo.Result[[]string] {
	uris := []string{}
	for offset := 0; ; {
		var page struct {
			Items []struct {
				// The older shape called Item Track.
				Item  *struct{ URI string } `json:"item"`
				Track *struct{ URI string } `json:"track"`
			} `json:"items"`
			Next *string `json:"next"`
		}
		path := fmt.Sprintf("/playlists/%s/items?limit=%d&offset=%d", url.PathEscape(id), pageSize, offset)
		if err := s.call(ctx, token, http.MethodGet, path, nil, &page); err != nil {
			return mo.Err[[]string](err)
		}
		for _, item := range page.Items {
			track := cmp.Or(item.Item, item.Track)
			if track != nil && track.URI != "" {
				uris = append(uris, track.URI)
			}
		}
		if page.Next == nil || len(page.Items) == 0 {
			return mo.Ok(uris)
		}
		offset += len(page.Items)
	}
}

// accessToken refreshes the tokens first if they expire within a minute.
func (s *SpotifyService) accessToken(ctx context.Context, tokens model.SpotifyTokens) mo.Result[string] {
	if s.core.Now().Before(tokens.ExpiresAt.Add(-time.Minute)) {
		return mo.Ok(tokens.Access)
	}
	fresh := s.requestTokens(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tokens.Refresh}}, tokens.Refresh)
	var refused *tokenError
	if errors.As(fresh.Error(), &refused) && refused.code == "invalid_grant" {
		// Access removed in Spotify, or the refresh token expired: only connecting again helps.
		if disconnected := s.spotify.Disconnect(ctx, tokens.Refresh); disconnected.IsError() {
			return mo.Err[string](disconnected.Error())
		}
		return mo.Err[string](errReconnect)
	}
	if fresh.IsError() {
		return mo.Err[string](fresh.Error())
	}
	refreshed := s.spotify.Refresh(ctx, tokens.Refresh, fresh.MustGet())
	if errors.Is(refreshed.Error(), coreutils.ErrNotFound) {
		return mo.Err[string](errDisconnected)
	}
	if refreshed.IsError() {
		return mo.Err[string](refreshed.Error())
	}
	return mo.Ok(fresh.MustGet().Access)
}

// createPlaylist creates p, private.
func (s *SpotifyService) createPlaylist(ctx context.Context, token string, p playlist) mo.Result[string] {
	var created struct {
		ID string `json:"id"`
	}
	err := s.call(ctx, token, http.MethodPost, "/me/playlists",
		map[string]any{"name": p.name, "public": false, "description": p.description}, &created)
	if err != nil {
		return mo.Err[string](err)
	}
	if created.ID == "" {
		return mo.Err[string](errors.New("Spotify created a playlist without an ID"))
	}
	return mo.Ok(created.ID)
}

type spotifyError struct {
	status       int
	method, path string
	retryAfter   time.Duration // -1 if a 429 doesn't say
}

func (e *spotifyError) Error() string {
	if e.status == http.StatusForbidden {
		// A Development Mode app works only while its owner has Premium (ADR 0022).
		return "Spotify refused: is the Owner's Premium active?"
	}
	if e.status == http.StatusTooManyRequests {
		return fmt.Sprintf("Spotify answered 429, Too Many Requests, to %s %s: Nando tries again at the next sync", e.method, e.path)
	}
	return fmt.Sprintf("Spotify answered %d to %s %s", e.status, e.method, e.path)
}

const maxRetryAfter = 30 * time.Second

// call sends body and decodes into out, either if not nil. A 429 is tried once more after its Retry-After, if that is
// at most maxRetryAfter: else the sync gives up until the next one.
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

func pathOnly(path string) string {
	u, err := url.Parse(path)
	if err != nil {
		return path
	}
	return u.Path
}
