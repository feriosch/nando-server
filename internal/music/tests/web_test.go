package tests

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// summaryJSON is a Song as the web app's lists give it.
type summaryJSON struct {
	ID           string             `json:"id"`
	Title        string             `json:"title"`
	TitleReading *string            `json:"titleReading"`
	Artist       string             `json:"artist"`
	Language     string             `json:"language"`
	Kind         string             `json:"kind"`
	Crowd        string             `json:"crowd"`
	Progress     string             `json:"progress"`
	Links        map[string]*string `json:"links"`
	Karaoke      map[string]*bool   `json:"karaoke"`
}

// songsAt adds a made-up Song for each title, a minute apart from at, each
// with fields and then moved to progress by the Music Assistant, and returns
// them by title.
func (n *nando) songsAt(session *mcp.ClientSession, at time.Time, progress string, fields map[string]any, titles ...string) map[string]songJSON {
	n.t.Helper()
	songs := map[string]songJSON{}
	for i, title := range titles {
		n.clock.Set(at.Add(time.Duration(i) * time.Minute))
		args := madeUpSong()
		for field, value := range fields {
			args[field] = value
		}
		args["title"] = title
		song := callTool[songJSON](n.t, session, "music_add_song", args)
		if progress != "suggested" {
			move := map[string]any{"id": song.ID, "progress": progress}
			if progress == "skipped" {
				move["skip"] = map[string]any{"reason": "not_my_vibe"}
			}
			song = callTool[songJSON](n.t, session, "music_update_song", move)
		}
		songs[title] = song
	}
	return songs
}

// summaryTitles are the titles of summaries, in order.
func summaryTitles(summaries []summaryJSON) []string {
	list := []string{}
	for _, s := range summaries {
		list = append(list, s.Title)
	}
	return list
}

func TestTheInboxListsTheSuggestedSongsOldestFirst(t *testing.T) {
	n, phone := signedInBrowser(t)
	session := phone.tools()
	n.songsAt(session, today, "suggested", nil, "Older Suggestion", "Newer Suggestion")
	n.songsAt(session, today.Add(10*time.Minute), "learning", nil, "Kept Song")
	n.songsAt(session, today.Add(20*time.Minute), "skipped", nil, "Skipped Song")
	n.songsAt(session, today.Add(30*time.Minute), "chorus", nil, "Sung Song")

	inbox := get[[]summaryJSON](phone, "/api/music/inbox", 200)

	if got, want := summaryTitles(inbox), []string{"Older Suggestion", "Newer Suggestion"}; !slices.Equal(got, want) {
		t.Errorf("GET /api/music/inbox = %q; want %q", got, want)
	}
}

func TestASummaryHoldsWhatTheListsShow(t *testing.T) {
	n, phone := signedInBrowser(t)
	song := n.songsAt(phone.tools(), today, "suggested", map[string]any{"titleReading": "ぺーぱー"}, "Paper Lanterns")["Paper Lanterns"]

	inbox := get[[]map[string]any](phone, "/api/music/inbox", 200)

	if len(inbox) != 1 {
		t.Fatalf("GET /api/music/inbox has %d Songs; want 1", len(inbox))
	}
	keys := []string{}
	for key := range inbox[0] {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	want := []string{"artist", "crowd", "id", "karaoke", "kind", "language", "links", "progress", "title", "titleReading"}
	if !slices.Equal(keys, want) {
		t.Errorf("a summary's fields = %q; want %q", keys, want)
	}
	summary := get[[]summaryJSON](phone, "/api/music/inbox", 200)[0]
	wantSummary := summaryJSON{
		ID: song.ID, Title: "Paper Lanterns", TitleReading: ptr("ぺーぱー"), Artist: song.Artist,
		Language: "en", Kind: "classic", Crowd: "both", Progress: "suggested", Links: song.Links, Karaoke: song.Karaoke,
	}
	if !reflect.DeepEqual(summary, wantSummary) {
		t.Errorf("summary = %+v\nwant %+v", summary, wantSummary)
	}
}

// move has the Music Assistant move the Song with id to progress at at.
func (n *nando) move(session *mcp.ClientSession, id, progress string, at time.Time) songJSON {
	n.t.Helper()
	n.clock.Set(at)
	return callTool[songJSON](n.t, session, "music_update_song", map[string]any{"id": id, "progress": progress})
}

func TestTheLearningListHoldsTheLearningSongsLongestAtLearningFirst(t *testing.T) {
	n, phone := signedInBrowser(t)
	session := phone.tools()
	songs := n.songsAt(session, today, "suggested", nil, "Added First", "Added Second")
	n.move(session, songs["Added Second"].ID, "learning", today.Add(5*time.Minute))
	n.move(session, songs["Added First"].ID, "learning", today.Add(6*time.Minute))
	n.songsAt(session, today.Add(10*time.Minute), "suggested", nil, "Still Suggested")
	n.songsAt(session, today.Add(20*time.Minute), "chorus", nil, "Sung Song")
	n.songsAt(session, today.Add(30*time.Minute), "skipped", nil, "Skipped Song")

	learning := get[[]summaryJSON](phone, "/api/music/learning", 200)

	if got, want := summaryTitles(learning), []string{"Added Second", "Added First"}; !slices.Equal(got, want) {
		t.Errorf("GET /api/music/learning = %q; want %q", got, want)
	}
}

// karaokeTitles are the titles in a Karaoke List, by language.
func karaokeTitles(list map[string][]summaryJSON) map[string][]string {
	titles := map[string][]string{}
	for language, summaries := range list {
		titles[language] = summaryTitles(summaries)
	}
	return titles
}

func TestTheKaraokeListGroupsTheChorusAndFullSongsByLanguageAndFiltersByCrowd(t *testing.T) {
	n, phone := signedInBrowser(t)
	session := phone.tools()
	n.songsAt(session, today, "full", map[string]any{"crowd": "japanese"}, "Zebra Night")
	n.songsAt(session, today.Add(1*time.Minute), "chorus", map[string]any{"crowd": "both"}, "Apple Road")
	n.songsAt(session, today.Add(2*time.Minute), "full", map[string]any{"crowd": "international"}, "Moon Bay")
	n.songsAt(session, today.Add(3*time.Minute), "chorus", map[string]any{"crowd": "international"}, "Banana Sky")
	n.songsAt(session, today.Add(4*time.Minute), "chorus", map[string]any{"crowd": "japanese", "language": "ja", "titleReading": "よあけのつくりばなし"}, "夜明けの作り話")
	// By its reading, あおい, it comes before よあけ, though 青 comes after 夜.
	n.songsAt(session, today.Add(4*time.Minute+30*time.Second), "chorus", map[string]any{"crowd": "both", "language": "ja", "titleReading": "あおいつくりばなし"}, "青い作り話")
	n.songsAt(session, today.Add(5*time.Minute), "learning", map[string]any{"crowd": "both"}, "Almost Sung")
	n.songsAt(session, today.Add(6*time.Minute), "suggested", map[string]any{"crowd": "both", "language": "es"}, "Canción Nueva")
	n.songsAt(session, today.Add(7*time.Minute), "skipped", map[string]any{"crowd": "both", "language": "es"}, "Canción Olvidada")

	for _, tc := range []struct {
		query string
		want  map[string][]string
	}{
		{"", map[string][]string{
			"en": {"Moon Bay", "Zebra Night", "Apple Road", "Banana Sky"},
			"ja": {"青い作り話", "夜明けの作り話"},
			"es": {},
		}},
		{"?crowd=japanese", map[string][]string{
			"en": {"Zebra Night", "Apple Road"},
			"ja": {"青い作り話", "夜明けの作り話"},
			"es": {},
		}},
		{"?crowd=international", map[string][]string{
			"en": {"Moon Bay", "Apple Road", "Banana Sky"},
			"ja": {"青い作り話"},
			"es": {},
		}},
	} {
		list := get[map[string][]summaryJSON](phone, "/api/music/karaoke"+tc.query, 200)
		if got := karaokeTitles(list); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("GET /api/music/karaoke%s = %q; want %q", tc.query, got, tc.want)
		}
	}

	for _, crowd := range []string{"both", "everyone", "Japanese"} {
		get[struct{}](phone, "/api/music/karaoke?crowd="+crowd, 400)
	}
}

// homeCardJSON is the Music Home Card.
type homeCardJSON struct {
	Suggested int             `json:"suggested"`
	Learning  int             `json:"learning"`
	Karaoke   int             `json:"karaoke"`
	NextHunt  json.RawMessage `json:"nextHunt"`
}

func TestTheHomeCardCountsTheInboxLearningAndTheKaraokeList(t *testing.T) {
	n, phone := signedInBrowser(t)
	if got, want := get[homeCardJSON](phone, "/api/music/home-card", 200), (homeCardJSON{NextHunt: json.RawMessage("null")}); !reflect.DeepEqual(got, want) {
		t.Errorf("GET /api/music/home-card with no Songs = %+v; want %+v", got, want)
	}
	session := phone.tools()
	n.songsAt(session, today, "suggested", nil, "Suggested One", "Suggested Two", "Suggested Three")
	n.songsAt(session, today.Add(5*time.Minute), "learning", nil, "Learning One", "Learning Two")
	n.songsAt(session, today.Add(10*time.Minute), "chorus", nil, "Chorus One")
	n.songsAt(session, today.Add(15*time.Minute), "full", nil, "Full One")
	n.songsAt(session, today.Add(20*time.Minute), "skipped", nil, "Skipped One")

	got := get[homeCardJSON](phone, "/api/music/home-card", 200)

	if want := (homeCardJSON{Suggested: 3, Learning: 2, Karaoke: 2, NextHunt: json.RawMessage("null")}); !reflect.DeepEqual(got, want) {
		t.Errorf("GET /api/music/home-card = %+v; want %+v", got, want)
	}
}

func TestASongsPageHasTheWholeSong(t *testing.T) {
	n, phone := signedInBrowser(t)
	song := n.songsAt(phone.tools(), today, "learning", nil, "Paper Lanterns")["Paper Lanterns"]

	got := get[songJSON](phone, "/api/music/songs/"+song.ID, 200)

	if !reflect.DeepEqual(got, song) || got.Notes == nil {
		t.Errorf("GET /api/music/songs/%s = %+v\nwant what the Tools answer, with its notes: %+v", song.ID, got, song)
	}
	get[struct{}](phone, "/api/music/songs/6650c0ffee0000000000abcd", 404)
}

// post POSTs body to path from the web app, which must answer status, and
// decodes a 200's JSON into a T.
func post[T any](d *browser, path string, body any, status int) T {
	d.nando.t.Helper()
	rec := d.must(http.MethodPost, path, body, status)
	var v T
	if status == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			d.nando.t.Fatalf("POST %s: %v in %q", path, err, rec.Body)
		}
	}
	return v
}

func TestEachDecisionMovesASuggestedSongOnce(t *testing.T) {
	for _, tc := range []struct {
		body     map[string]any
		progress string
		skip     *skipJSON
	}{
		{map[string]any{"decision": "keep"}, "learning", nil},
		{map[string]any{"decision": "known"}, "chorus", nil},
		{map[string]any{"decision": "skip", "skipReason": "too_hard"}, "skipped", &skipJSON{Reason: ptr("too_hard")}},
		{map[string]any{"decision": "skip"}, "skipped", &skipJSON{}},
	} {
		t.Run(tc.progress, func(t *testing.T) {
			n, phone := signedInBrowser(t)
			session := phone.tools()
			song := n.songsAt(session, today, "suggested", nil, "Paper Lanterns")["Paper Lanterns"]
			decided := today.Add(30 * time.Minute)
			n.clock.Set(decided)
			path := "/api/music/songs/" + song.ID + "/decision"

			got := post[songJSON](phone, path, tc.body, 200)

			want := song
			want.Progress, want.Skip, want.ProgressAt, want.DecidedAt = tc.progress, tc.skip, decided, &decided
			if !reflect.DeepEqual(got, want) {
				t.Errorf("POST %s with %v = %+v\nwant %+v", path, tc.body, got, want)
			}
			if saved := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": song.ID}); !reflect.DeepEqual(saved, want) {
				t.Errorf("music_get_song after the decision = %+v\nwant %+v", saved, want)
			}

			n.clock.Set(decided.Add(time.Minute))
			phone.must(http.MethodPost, path, map[string]any{"decision": "keep"}, http.StatusConflict)
			if saved := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": song.ID}); !reflect.DeepEqual(saved, want) {
				t.Errorf("music_get_song after a second decision = %+v\nwant it unchanged, %+v", saved, want)
			}
		})
	}
}

func TestABadDecisionIsRefusedAndChangesNothing(t *testing.T) {
	n, phone := signedInBrowser(t)
	session := phone.tools()
	song := n.songsAt(session, today, "suggested", nil, "Paper Lanterns")["Paper Lanterns"]
	path := "/api/music/songs/" + song.ID + "/decision"

	for _, body := range []any{
		json.RawMessage(`"keep"`),
		map[string]any{},
		map[string]any{"decision": "maybe"},
		map[string]any{"decision": "Keep"},
		map[string]any{"decision": "skip", "skipReason": "boring"},
		map[string]any{"decision": "keep", "skipReason": "too_hard"},
	} {
		phone.must(http.MethodPost, path, body, http.StatusBadRequest)
	}
	phone.must(http.MethodPost, "/api/music/songs/6650c0ffee0000000000abcd/decision", map[string]any{"decision": "keep"}, http.StatusNotFound)

	if got := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": song.ID}); !reflect.DeepEqual(got, song) {
		t.Errorf("music_get_song after bad decisions = %+v\nwant it unchanged, %+v", got, song)
	}
}

func TestAProgressTapMovesASongUpAndBackDown(t *testing.T) {
	n, phone := signedInBrowser(t)
	session := phone.tools()
	song := n.songsAt(session, today, "learning", nil, "Paper Lanterns")["Paper Lanterns"]
	path := "/api/music/songs/" + song.ID + "/progress"

	for i, progress := range []string{"chorus", "full", "chorus", "learning", "full"} {
		at := today.Add(time.Duration(i+1) * time.Minute)
		n.clock.Set(at)
		got := post[songJSON](phone, path, map[string]any{"progress": progress}, 200)

		want := song
		want.Progress, want.ProgressAt = progress, at
		if !reflect.DeepEqual(got, want) {
			t.Errorf("POST %s to %s = %+v\nwant %+v", path, progress, got, want)
		}
		if saved := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": song.ID}); !reflect.DeepEqual(saved, want) {
			t.Errorf("music_get_song after the tap to %s = %+v\nwant %+v", progress, saved, want)
		}
	}
}

func TestAProgressTapRefusesSuggestedAndSkippedSongsAndBadBodies(t *testing.T) {
	n, phone := signedInBrowser(t)
	session := phone.tools()
	suggested := n.songsAt(session, today, "suggested", nil, "Still Suggested")["Still Suggested"]
	skipped := n.songsAt(session, today, "skipped", nil, "Skipped Song")["Skipped Song"]
	learning := n.songsAt(session, today, "learning", nil, "Learning Song")["Learning Song"]
	n.clock.Set(today.Add(10 * time.Minute))

	for _, song := range []songJSON{suggested, skipped} {
		phone.must(http.MethodPost, "/api/music/songs/"+song.ID+"/progress", map[string]any{"progress": "chorus"}, http.StatusConflict)
	}
	for _, body := range []any{
		json.RawMessage(`"chorus"`),
		map[string]any{},
		map[string]any{"progress": "suggested"},
		map[string]any{"progress": "skipped"},
		map[string]any{"progress": "mastered"},
	} {
		phone.must(http.MethodPost, "/api/music/songs/"+learning.ID+"/progress", body, http.StatusBadRequest)
	}
	phone.must(http.MethodPost, "/api/music/songs/6650c0ffee0000000000abcd/progress", map[string]any{"progress": "chorus"}, http.StatusNotFound)

	for _, song := range []songJSON{suggested, skipped, learning} {
		if got := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": song.ID}); !reflect.DeepEqual(got, song) {
			t.Errorf("music_get_song after refused taps = %+v\nwant it unchanged, %+v", got, song)
		}
	}
}

func TestTheWebAppsMusicRoutesNeedASession(t *testing.T) {
	n, phone := signedInBrowser(t)
	song := n.songsAt(phone.tools(), today, "suggested", nil, "Paper Lanterns")["Paper Lanterns"]
	stranger := &browser{nando: n}

	for _, path := range []string{"/api/music/home-card", "/api/music/inbox", "/api/music/learning", "/api/music/karaoke", "/api/music/songs/" + song.ID} {
		stranger.must(http.MethodGet, path, nil, http.StatusUnauthorized)
	}
	stranger.must(http.MethodPost, "/api/music/songs/"+song.ID+"/decision", map[string]any{"decision": "keep"}, http.StatusUnauthorized)
	stranger.must(http.MethodPost, "/api/music/songs/"+song.ID+"/progress", map[string]any{"progress": "chorus"}, http.StatusUnauthorized)

	if got := get[songJSON](phone, "/api/music/songs/"+song.ID, 200); got.Progress != "suggested" {
		t.Errorf("the Song after a stranger's taps is %s; want suggested", got.Progress)
	}
}
