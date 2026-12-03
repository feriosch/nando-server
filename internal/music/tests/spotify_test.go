package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// spotifyNando is Nando, its Music Module talking to a fake Spotify, with a
// browser on the Owner's iPhone.
func spotifyNando(t *testing.T) (*nando, *browser, *fakeSpotify) {
	t.Helper()
	spotify := newFakeSpotify(t)
	n, phone := signedInBrowserWith(t, spotify.config())
	return n, phone, spotify
}

// startConnecting opens Music's connect route as the web app's Connect
// button does, and returns where it sent the browser.
func (d *browser) startConnecting() *url.URL {
	d.nando.t.Helper()
	rec := d.must(http.MethodGet, "/api/music/spotify/connect", nil, http.StatusFound)
	u, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		d.nando.t.Fatal(err)
	}
	return u
}

func TestConnectingSendsTheOwnerToSpotifysConsentPage(t *testing.T) {
	_, phone, spotify := spotifyNando(t)

	to := phone.startConnecting()

	if got, want := to.Scheme+"://"+to.Host+to.Path, spotify.URL+"/authorize"; got != want {
		t.Errorf("connect sent the browser to %s; want %s", got, want)
	}
	q := to.Query()
	for param, want := range map[string]string{
		"client_id":     spotifyClientID,
		"response_type": "code",
		"redirect_uri":  redirectURL,
		"scope":         "playlist-read-private playlist-modify-private",
	} {
		if got := q.Get(param); got != want {
			t.Errorf("%s = %q; want %q", param, got, want)
		}
	}
	if len(q.Get("state")) < 26 {
		t.Errorf("state = %q; want a long random one", q.Get("state"))
	}
	if other := phone.startConnecting().Query().Get("state"); other == q.Get("state") {
		t.Errorf("two connects gave the same state %q", other)
	}
	if calls := spotify.calls(); len(calls) != 0 {
		t.Errorf("Spotify got %v; want no call before the Owner consents", calls)
	}
}

// spotifyJSON is the spotify part of Music's settings.
type spotifyJSON struct {
	Connected   bool       `json:"connected"`
	ConnectedAt *time.Time `json:"connectedAt"`
	LastSync    *struct {
		At    time.Time `json:"at"`
		OK    bool      `json:"ok"`
		Error string    `json:"error"`
	} `json:"lastSync"`
}

// spotifyOf is the spotify part of the settings the web app reads.
func (d *browser) spotify() spotifyJSON {
	d.nando.t.Helper()
	return get[struct {
		Spotify spotifyJSON `json:"spotify"`
	}](d, "/api/music/settings", http.StatusOK).Spotify
}

// callback comes back from Spotify's consent page to the callback route
// with query, as the browser does, and returns where it was sent then.
func (d *browser) callback(query url.Values) string {
	d.nando.t.Helper()
	rec := d.must(http.MethodGet, "/api/music/spotify/callback?"+query.Encode(), nil, http.StatusFound)
	return rec.Header().Get("Location")
}

// connectSpotify connects Spotify as the Owner does, consenting in Spotify,
// and fails the test unless the web app's Settings Section is told it is
// connected.
func (d *browser) connectSpotify() {
	d.nando.t.Helper()
	state := d.startConnecting().Query().Get("state")
	if to := d.callback(url.Values{"code": {spotifyCode}, "state": {state}}); to != webOrigin+"/settings?spotify=connected" {
		d.nando.t.Fatalf("the callback sent the browser to %s; want connected", to)
	}
}

func TestConnectingKeepsTheTokensAndCreatesBothPlaylistsOnce(t *testing.T) {
	_, phone, spotify := spotifyNando(t)

	phone.connectSpotify()

	if got := spotify.tokenGrants(); !slices.Equal(got, []string{"authorization_code"}) {
		t.Errorf("token requests = %q; want one code exchange", got)
	}
	for name, description := range map[string]string{"Nando Inbox": "Inbox", "Nando Karaoke": "Karaoke"} {
		_, p, ok := spotify.playlist(name)
		if !ok {
			t.Fatalf("Spotify has no single playlist %q", name)
		}
		if p.Public || !strings.Contains(p.Description, "Nando") || !strings.Contains(p.Description, description) {
			t.Errorf("%s is public %v, described %q; want private, described as Nando's %s", name, p.Public, p.Description, description)
		}
	}
	got := phone.spotify()
	if !got.Connected || got.ConnectedAt == nil || !got.ConnectedAt.Equal(today) {
		t.Errorf("settings' spotify = %+v; want connected at %v", got, today)
	}

	phone.connectSpotify()

	if n := spotify.countCalls("POST /v1/me/playlists"); n != 2 {
		t.Errorf("Spotify was asked to create %d playlists over two connects; want 2", n)
	}
}

func TestTheCallbackRefusesABadStateAndSendsTheOwnerToFailed(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	failed := webOrigin + "/settings?spotify=failed"
	expired := phone.startConnecting().Query().Get("state")
	n.clock.Set(today.Add(10*time.Minute + time.Second))
	used := phone.startConnecting().Query().Get("state")
	phone.callback(url.Values{"code": {"some-other-code"}, "state": {used}})
	denied := phone.startConnecting().Query().Get("state")

	// In order: the denied state is used again after its denial.
	for _, c := range []struct {
		why   string
		query url.Values
	}{
		{"no state", url.Values{"code": {spotifyCode}}},
		{"a state never given", url.Values{"code": {spotifyCode}, "state": {"MADEUPSTATEMADEUPSTATEMADE"}}},
		{"an expired state", url.Values{"code": {spotifyCode}, "state": {expired}}},
		{"a used state", url.Values{"code": {spotifyCode}, "state": {used}}},
		{"a denied consent", url.Values{"error": {"access_denied"}, "state": {denied}}},
		{"a denied state used again", url.Values{"code": {spotifyCode}, "state": {denied}}},
	} {
		why, query := c.why, c.query
		if to := phone.callback(query); to != failed {
			t.Errorf("the callback with %s sent the browser to %s; want %s", why, to, failed)
		}
	}

	if got := spotify.tokenGrants(); !slices.Equal(got, []string{"authorization_code"}) {
		t.Errorf("token requests = %q; want only the used state's, whose code Spotify refused", got)
	}
	if got := phone.spotify(); got.Connected || got.ConnectedAt != nil {
		t.Errorf("settings' spotify = %+v; want not connected", got)
	}
	if n := spotify.countCalls("POST /v1/me/playlists"); n != 0 {
		t.Errorf("Spotify was asked to create %d playlists; want none", n)
	}
}

func TestTheCallbackNeedsASession(t *testing.T) {
	n, phone, _ := spotifyNando(t)
	state := phone.startConnecting().Query().Get("state")
	stranger := &browser{nando: n}

	stranger.must(http.MethodGet, "/api/music/spotify/callback?"+url.Values{"code": {spotifyCode}, "state": {state}}.Encode(), nil, http.StatusUnauthorized)
}

func TestTheSettingsNeverCarryAToken(t *testing.T) {
	_, phone, _ := spotifyNando(t)
	phone.connectSpotify()

	web := phone.must(http.MethodGet, "/api/music/settings", nil, http.StatusOK).Body.String()
	result, err := phone.tools().CallTool(t.Context(), &mcp.CallToolParams{Name: "music_get_settings", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("music_get_settings: %v, %+v", err, result)
	}
	tool := result.Content[0].(*mcp.TextContent).Text

	for _, answer := range []string{web, tool} {
		if !strings.Contains(answer, `"connected":true`) {
			t.Errorf("settings = %s; want spotify connected", answer)
		}
		for _, secret := range []string{"access-token", "refresh-token", "token", spotifyClientSecret} {
			if strings.Contains(strings.ToLower(answer), secret) {
				t.Errorf("settings = %s; carry %q", answer, secret)
			}
		}
	}
}

// trackID is the made-up Spotify track ID of the Song numbered i.
func trackID(i int) string {
	return fmt.Sprintf("madeUpTrack%011d", i)
}

// trackURI is the Spotify URI of the made-up track numbered i.
func trackURI(i int) string {
	return "spotify:track:" + trackID(i)
}

// songWithTrack adds a made-up Song with the track numbered i, or with
// none if i is 0, and moves it to progress.
func (n *nando) songWithTrack(session *mcp.ClientSession, title string, i int, progress string) songJSON {
	n.t.Helper()
	links := map[string]any{"spotifyTrackId": ""}
	if i != 0 {
		links["spotifyTrackId"] = trackID(i)
	}
	return n.songsAt(session, n.clock.now, progress, map[string]any{"links": links}, title)[title]
}

func TestASyncAddsTheMissingTracksAndRemovesTheOthers(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	session := phone.tools()
	n.songWithTrack(session, "Suggested Song", 1, "suggested")
	n.songWithTrack(session, "Suggested Song Not On Spotify", 0, "suggested")
	n.songWithTrack(session, "Learning Song", 2, "learning")
	n.songWithTrack(session, "Chorus Song", 3, "chorus")
	n.songWithTrack(session, "Full Song", 4, "full")
	n.songWithTrack(session, "Learning Song Not On Spotify", 0, "learning")
	n.songWithTrack(session, "Skipped Song", 5, "skipped")
	phone.connectSpotify()
	inbox, _, _ := spotify.playlist("Nando Inbox")
	karaoke, _, _ := spotify.playlist("Nando Karaoke")
	// The Owner changes the playlists in Spotify: an extra track, a
	// duplicate, and a Song taken out.
	spotify.put(inbox, trackURI(1), trackURI(1), trackURI(9), trackURI(2))
	spotify.put(karaoke, trackURI(3), trackURI(8), "spotify:episode:madeUpEpisode0000000001")

	record := callTool[struct {
		At    time.Time `json:"at"`
		OK    bool      `json:"ok"`
		Error string    `json:"error"`
	}](t, session, "music_sync_playlists", nil)

	if !record.OK || record.Error != "" || !record.At.Equal(today) {
		t.Errorf("music_sync_playlists = %+v; want ok at %v", record, today)
	}
	if got, want := spotify.uris("Nando Inbox"), []string{trackURI(1)}; !slices.Equal(got, want) {
		t.Errorf("the Inbox Playlist holds %q; want %q", got, want)
	}
	if got, want := spotify.uris("Nando Karaoke"), []string{trackURI(2), trackURI(3), trackURI(4)}; !slices.Equal(got, want) {
		t.Errorf("the Karaoke Playlist holds %q; want %q", got, want)
	}
	if got := phone.spotify().LastSync; got == nil || !got.OK || !got.At.Equal(today) {
		t.Errorf("settings' spotify.lastSync = %+v; want ok at %v", got, today)
	}
}

func TestASyncRecreatesAPlaylistSpotifyNoLongerKnows(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	session := phone.tools()
	n.songWithTrack(session, "Learning Song", 2, "learning")
	phone.connectSpotify()
	karaoke, _, _ := spotify.playlist("Nando Karaoke")
	spotify.remove(karaoke)

	phone.connectSpotify()

	if n := spotify.countCalls("POST /v1/me/playlists"); n != 3 {
		t.Errorf("Spotify was asked to create %d playlists; want the two, then the Karaoke Playlist again", n)
	}
	if got, want := spotify.uris("Nando Karaoke"), []string{trackURI(2)}; !slices.Equal(got, want) {
		t.Errorf("the new Karaoke Playlist holds %q; want %q", got, want)
	}
}

// changes are how many URIs each request of method to the items of the
// playlist with id sent, in order.
func (f *fakeSpotify) changes(method, id string) []int {
	sizes := []int{}
	for _, r := range f.calls() {
		if r.Method == method && r.Path == "/v1/playlists/"+id+"/items" {
			sizes = append(sizes, r.URIs)
		}
	}
	return sizes
}

func TestASyncPagesThroughLargePlaylistsAndChangesThemByHundreds(t *testing.T) {
	_, phone, spotify := spotifyNando(t)
	session := phone.tools()
	for i := 1; i <= 120; i++ {
		song := madeUpSong()
		song["title"] = fmt.Sprintf("Made-up Song %d", i)
		song["progress"] = "learning"
		song["links"] = map[string]any{"spotifyTrackId": trackID(i)}
		callTool[songJSON](t, session, "music_add_song", song)
	}
	phone.connectSpotify()
	inbox, _, _ := spotify.playlist("Nando Inbox")
	karaoke, _, _ := spotify.playlist("Nando Karaoke")
	if got, want := spotify.changes(http.MethodPost, karaoke), []int{100, 20}; !slices.Equal(got, want) {
		t.Errorf("connecting added %v tracks a request to the Karaoke Playlist; want %v", got, want)
	}
	extra := []string{}
	for i := 1001; i <= 1230; i++ {
		extra = append(extra, trackURI(i))
	}
	spotify.put(inbox, extra...)
	reads := spotify.countCalls("GET /v1/playlists/" + inbox + "/items")

	callTool[map[string]any](t, session, "music_sync_playlists", nil)

	if got := spotify.countCalls("GET /v1/playlists/"+inbox+"/items") - reads; got != 5 {
		t.Errorf("the sync read the 230 tracks of the Inbox Playlist in %d pages; want 5", got)
	}
	if got, want := spotify.changes(http.MethodDelete, inbox), []int{100, 100, 30}; !slices.Equal(got, want) {
		t.Errorf("the sync removed %v tracks a request from the Inbox Playlist; want %v", got, want)
	}
	if got := spotify.uris("Nando Inbox"); len(got) != 0 {
		t.Errorf("the Inbox Playlist holds %d tracks; want none", len(got))
	}
	if got := spotify.uris("Nando Karaoke"); len(got) != 120 {
		t.Errorf("the Karaoke Playlist holds %d tracks; want the 120", len(got))
	}
	if got, want := spotify.changes(http.MethodPost, karaoke), []int{100, 20}; !slices.Equal(got, want) {
		t.Errorf("the Karaoke Playlist was added %v tracks a request; want only connecting's %v", got, want)
	}
}

func TestADecisionTapLeadsToASyncWithoutWaitingForIt(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	song := n.songWithTrack(phone.tools(), "Suggested Song", 1, "suggested")
	phone.connectSpotify()
	arrived, release := spotify.hold()

	phone.must(http.MethodPost, "/api/music/songs/"+song.ID+"/decision", map[string]any{"decision": "keep"}, http.StatusOK)

	select {
	case <-arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("no Playlist Sync started after the tap")
	}
	// The tap was answered while the sync waits on Spotify.
	release()
	eventually(t, "the kept Song moves to the Karaoke Playlist", func() bool {
		_, inbox, _ := spotify.playlist("Nando Inbox")
		_, karaoke, _ := spotify.playlist("Nando Karaoke")
		return len(inbox.URIs) == 0 && slices.Equal(karaoke.URIs, []string{trackURI(1)})
	})
}

func TestEverySongChangeThatTouchesThePlaylistsLeadsToASync(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	session := phone.tools()
	phone.connectSpotify()
	playlistsHold := func(why string, inbox, karaoke []string) {
		t.Helper()
		eventually(t, why, func() bool {
			_, i, _ := spotify.playlist("Nando Inbox")
			_, k, _ := spotify.playlist("Nando Karaoke")
			slices.Sort(i.URIs)
			slices.Sort(k.URIs)
			return slices.Equal(i.URIs, inbox) && slices.Equal(k.URIs, karaoke)
		})
	}

	song := n.songWithTrack(session, "Suggested Song", 1, "suggested")
	playlistsHold("an added Song goes in the Inbox Playlist", []string{trackURI(1)}, []string{})

	callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "progress": "learning"})
	playlistsHold("a Song the Assistant moves to Learning goes in the Karaoke Playlist", []string{}, []string{trackURI(1)})

	callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "links": map[string]any{"spotifyTrackId": trackID(2)}})
	playlistsHold("a Song's new track replaces its old one", []string{}, []string{trackURI(2)})

	phone.must(http.MethodPost, "/api/music/songs/"+song.ID+"/progress", map[string]any{"progress": "chorus"}, http.StatusOK)
	other := n.songWithTrack(session, "Another Suggested Song", 3, "suggested")
	playlistsHold("a Song tapped up stays in the Karaoke Playlist", []string{trackURI(3)}, []string{trackURI(2)})

	callTool[map[string]any](t, session, "music_delete_song", map[string]any{"id": song.ID})
	phone.must(http.MethodPost, "/api/music/songs/"+other.ID+"/decision", map[string]any{"decision": "skip"}, http.StatusOK)
	playlistsHold("a deleted Song and a Skipped one leave the playlists", []string{}, []string{})
}

// syncRecord is music_sync_playlists' answer.
type syncRecord struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Error string    `json:"error"`
}

func TestASyncRefreshesTheAccessTokenWithinAMinuteOfItsExpiry(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	session := phone.tools()
	phone.connectSpotify()

	n.clock.Set(today.Add(58 * time.Minute))
	if got := callTool[syncRecord](t, session, "music_sync_playlists", nil); !got.OK {
		t.Fatalf("sync two minutes before expiry = %+v; want ok", got)
	}
	if got := spotify.tokenGrants(); !slices.Equal(got, []string{"authorization_code"}) {
		t.Errorf("token requests = %q; want no refresh two minutes before expiry", got)
	}

	n.clock.Set(today.Add(59*time.Minute + 30*time.Second))
	spotify.expireAccessTokens()
	if got := callTool[syncRecord](t, session, "music_sync_playlists", nil); !got.OK {
		t.Fatalf("sync 30 seconds before expiry = %+v; want ok with a new access token", got)
	}
	if got := callTool[syncRecord](t, session, "music_sync_playlists", nil); !got.OK {
		t.Fatalf("sync with the new access token = %+v; want ok", got)
	}
	if got := spotify.tokenGrants(); !slices.Equal(got, []string{"authorization_code", "refresh_token"}) {
		t.Errorf("token requests = %q; want one refresh, its token kept", got)
	}
}

func TestARefusedRefreshDisconnectsSpotify(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	phone.connectSpotify()
	n.clock.Set(today.Add(2 * time.Hour))
	session := phone.tools()
	spotify.refuseRefreshes()

	got := callTool[syncRecord](t, session, "music_sync_playlists", nil)

	if got.OK || !strings.Contains(got.Error, "connect Spotify again") {
		t.Errorf("music_sync_playlists = %+v; want an error saying to reconnect", got)
	}
	settings := phone.spotify()
	if settings.Connected || settings.ConnectedAt != nil || settings.LastSync == nil || !strings.Contains(settings.LastSync.Error, "connect Spotify again") {
		t.Errorf("settings' spotify = %+v; want disconnected, its last sync saying to reconnect", settings)
	}
	if msg := toolError(t, session, "music_sync_playlists", nil); !strings.Contains(msg, "isn't connected") {
		t.Errorf("music_sync_playlists once disconnected = %q; want a refusal saying Spotify isn't connected", msg)
	}
}

func TestAForbiddenSyncIsRecordedWithThePremiumHint(t *testing.T) {
	_, phone, spotify := spotifyNando(t)
	phone.connectSpotify()
	spotify.failEvery(http.StatusForbidden)

	got := callTool[syncRecord](t, phone.tools(), "music_sync_playlists", nil)

	if want := "Spotify refused: is the Owner's Premium active?"; got.OK || got.Error != want {
		t.Errorf("music_sync_playlists = %+v; want the error %q", got, want)
	}
	if last := phone.spotify().LastSync; last == nil || last.OK || last.Error != got.Error {
		t.Errorf("settings' spotify.lastSync = %+v; want the same error", last)
	}
}

func TestATooManyRequestsWaitsForRetryAfterUpToThirtySeconds(t *testing.T) {
	_, phone, spotify := spotifyNando(t)
	session := phone.tools()
	phone.connectSpotify()

	spotify.fail(fakeFailure{status: http.StatusTooManyRequests, retryAfter: "1"})
	if got := callTool[syncRecord](t, session, "music_sync_playlists", nil); !got.OK {
		t.Errorf("sync after a 429 asking to wait a second = %+v; want ok", got)
	}

	spotify.fail(fakeFailure{status: http.StatusTooManyRequests, retryAfter: "120"})
	started := time.Now()
	got := callTool[syncRecord](t, session, "music_sync_playlists", nil)
	if got.OK || !strings.Contains(got.Error, "429") {
		t.Errorf("sync after a 429 asking to wait two minutes = %+v; want it to give up", got)
	}
	if waited := time.Since(started); waited > 10*time.Second {
		t.Errorf("the sync waited %v before giving up; want no wait", waited)
	}
}

// tick calls POST /internal/tick as Cloud Scheduler does, and fails the test
// unless it succeeds.
func (n *nando) tick() {
	n.t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/internal/tick", nil)
	req.Header.Set("Authorization", "Bearer google-signed-scheduler-token")
	rec := httptest.NewRecorder()
	n.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		n.t.Fatalf("tick: status = %d, body %q", rec.Code, rec.Body)
	}
}

// syncsSoFar is how many Playlist Syncs reached Spotify so far: each reads
// the Inbox Playlist first.
func (f *fakeSpotify) syncsSoFar() int {
	f.t.Helper()
	inbox, _, ok := f.playlist("Nando Inbox")
	if !ok {
		f.t.Fatal("Spotify has no single Inbox Playlist")
	}
	return f.countCalls("GET /v1/playlists/" + inbox + "/items")
}

func TestTheTickSyncsOnceADayAndAgainWhileTheLastSyncFailed(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	phone.connectSpotify()
	before := spotify.syncsSoFar()
	tickAt := func(at time.Duration) {
		t.Helper()
		n.clock.Set(today.Add(at))
		n.tick()
	}
	syncs := func(want int, why string) {
		t.Helper()
		if got := spotify.syncsSoFar() - before; got != want {
			t.Fatalf("%d Playlist Syncs ran at the ticks; want %d: %s", got, want, why)
		}
	}

	tickAt(30 * time.Minute)
	tickAt(23*time.Hour + 30*time.Minute)
	syncs(0, "the last sync, at connecting, is less than a day old")

	tickAt(24 * time.Hour)
	syncs(1, "a day after the last sync")
	tickAt(24*time.Hour + 30*time.Minute)
	syncs(1, "the last sync just ran, and went well")

	spotify.failEvery(http.StatusInternalServerError)
	tickAt(48 * time.Hour)
	syncs(2, "a day after the last sync, failing")
	if last := phone.spotify().LastSync; last == nil || last.OK {
		t.Fatalf("lastSync = %+v; want the failure recorded", last)
	}
	spotify.failEvery(0)
	tickAt(48*time.Hour + 30*time.Minute)
	syncs(3, "the last sync failed")
	tickAt(49 * time.Hour)
	syncs(3, "the last sync went well")
}

func TestWithoutTheSpotifyAppConnectingSendsTheOwnerBackAndNothingCallsSpotify(t *testing.T) {
	spotify := newFakeSpotify(t)
	cfg := spotify.config()
	cfg.SpotifyClientID, cfg.SpotifyClientSecret = "", ""
	n, phone := signedInBrowserWith(t, cfg)
	session := phone.tools()

	// The Owner is sent back to Music's Settings Section, never left on a bare error page outside Nando.
	failed := webOrigin + "/settings?spotify=failed"
	if got := phone.startConnecting().String(); got != failed {
		t.Errorf("connect without the Spotify app sent the browser to %q; want %q", got, failed)
	}
	if got := phone.callback(url.Values{"code": {spotifyCode}, "state": {"MADEUPSTATEMADEUPSTATEMADE"}}); got != failed {
		t.Errorf("the callback without the Spotify app sent the browser to %q; want %q", got, failed)
	}
	song := n.songWithTrack(session, "Suggested Song", 1, "suggested")
	phone.must(http.MethodPost, "/api/music/songs/"+song.ID+"/decision", map[string]any{"decision": "keep"}, http.StatusOK)
	n.tick()
	msg := toolError(t, session, "music_sync_playlists", nil)
	n.WaitForSyncs()

	if !strings.Contains(msg, "isn't set up") {
		t.Errorf("music_sync_playlists = %q; want a refusal saying Spotify isn't set up", msg)
	}
	if calls := spotify.calls(); len(calls) != 0 {
		t.Errorf("Spotify got %v; want nothing", calls)
	}
	if got := phone.spotify(); got.Connected || got.LastSync != nil {
		t.Errorf("settings' spotify = %+v; want not connected, never synced", got)
	}
}

func TestDisconnectingForgetsTheTokensAndKeepsThePlaylists(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	session := phone.tools()
	song := n.songWithTrack(session, "Suggested Song", 1, "suggested")
	phone.connectSpotify()
	before := len(spotify.calls())

	phone.must(http.MethodPost, "/api/music/spotify/disconnect", nil, http.StatusNoContent)

	if got := phone.spotify(); got.Connected || got.ConnectedAt != nil {
		t.Errorf("settings' spotify = %+v; want not connected", got)
	}
	phone.must(http.MethodPost, "/api/music/songs/"+song.ID+"/decision", map[string]any{"decision": "keep"}, http.StatusOK)
	n.clock.Set(today.Add(48 * time.Hour))
	n.tick()
	n.WaitForSyncs()
	if calls := spotify.calls()[before:]; len(calls) != 0 {
		t.Errorf("Spotify got %v once disconnected; want nothing, the playlists left as they are", calls)
	}
	if got := spotify.uris("Nando Inbox"); !slices.Equal(got, []string{trackURI(1)}) {
		t.Errorf("the Inbox Playlist holds %q; want it left as it was", got)
	}

	phone.connectSpotify()

	if n := spotify.countCalls("POST /v1/me/playlists"); n != 2 {
		t.Errorf("Spotify was asked to create %d playlists; want the first connect's 2 only", n)
	}
	if got := spotify.uris("Nando Karaoke"); !slices.Equal(got, []string{trackURI(1)}) {
		t.Errorf("the Karaoke Playlist holds %q once connected again; want the kept Song", got)
	}
}

func TestTheSettingsAndTheSpotifyConnectionChangeApart(t *testing.T) {
	_, phone, _ := spotifyNando(t)
	session := phone.tools()
	phone.connectSpotify()

	if got := callTool[settingsJSON](t, session, "music_get_settings", nil); !reflect.DeepEqual(got, defaultSettings()) {
		t.Errorf("settings once connected = %+v; want the defaults", got)
	}
	callTool[settingsJSON](t, session, "music_save_settings", map[string]any{"learningLimit": 10})

	if got := phone.spotify(); !got.Connected || got.LastSync == nil {
		t.Errorf("settings' spotify after saving the settings = %+v; want still connected, its last sync kept", got)
	}
	if msg := toolError(t, session, "music_save_settings", map[string]any{"spotify": map[string]any{"connected": false}}); !strings.Contains(msg, "isn't a setting") {
		t.Errorf("music_save_settings with spotify = %q; want a refusal", msg)
	}
}

func TestASongChangeWhoseSyncNeverFinishedIsSyncedAtTheNextTick(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	song := n.songWithTrack(phone.tools(), "Suggested Song", 1, "suggested")
	phone.connectSpotify()
	arrived, release := spotify.holdNext()
	defer release()
	phone.must(http.MethodPost, "/api/music/songs/"+song.ID+"/decision", map[string]any{"decision": "keep"}, http.StatusOK)
	select {
	case <-arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("no Playlist Sync started after the tap")
	}
	// The instance's background sync stalls, as Cloud Run may stop it once
	// the tap is answered; the last recorded sync is less than a day old.
	other := n.anotherInstance()
	other.clock.Set(today.Add(30 * time.Minute))

	other.tick()

	if got := spotify.uris("Nando Karaoke"); !slices.Equal(got, []string{trackURI(1)}) {
		t.Errorf("after the next tick, the Karaoke Playlist holds %q; want the kept Song", got)
	}
	before := spotify.syncsSoFar()
	other.clock.Set(today.Add(time.Hour))
	other.tick()
	if got := spotify.syncsSoFar() - before; got != 0 {
		t.Errorf("%d Playlist Syncs ran at the tick after; want none, the change being synced", got)
	}
}

func TestATokenWithoutALifetimeLastsAnHour(t *testing.T) {
	n, phone, spotify := spotifyNando(t)
	spotify.expiresIn = 0
	phone.connectSpotify()
	n.clock.Set(today.Add(30 * time.Minute))

	callTool[syncRecord](t, phone.tools(), "music_sync_playlists", nil)

	if got := spotify.tokenGrants(); !slices.Equal(got, []string{"authorization_code"}) {
		t.Errorf("token requests = %q; want no refresh within the hour", got)
	}
}
