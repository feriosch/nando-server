package tests

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// quoteJSON is a short quote pointing to a line of a Song, and what it means.
type quoteJSON struct {
	Quote   string `json:"quote"`
	Meaning string `json:"meaning"`
}

// notesJSON is a Song's Song Notes.
type notesJSON struct {
	Gist     string      `json:"gist"`
	Chorus   []quoteJSON `json:"chorus"`
	Verse    *quoteJSON  `json:"verse"`
	Japanese *string     `json:"japanese"`
}

// skipJSON is why the Owner skipped a Song.
type skipJSON struct {
	Reason  *string    `json:"reason"`
	Note    string     `json:"note"`
	AskedAt *time.Time `json:"askedAt"`
}

// songJSON is a Song as the Tools answer it; a list's summaries have no
// notes.
type songJSON struct {
	ID           string             `json:"id"`
	Title        string             `json:"title"`
	TitleReading *string            `json:"titleReading"`
	Artist       string             `json:"artist"`
	Language     string             `json:"language"`
	Kind         string             `json:"kind"`
	Crowd        string             `json:"crowd"`
	Karaoke      map[string]*bool   `json:"karaoke"`
	Links        map[string]*string `json:"links"`
	Notes        *notesJSON         `json:"notes"`
	Progress     string             `json:"progress"`
	Skip         *skipJSON          `json:"skip"`
	Source       string             `json:"source"`
	HuntID       *string            `json:"huntId"`
	AddedAt      time.Time          `json:"addedAt"`
	ProgressAt   time.Time          `json:"progressAt"`
	DecidedAt    *time.Time         `json:"decidedAt"`
}

// songListJSON is music_list_songs' answer.
type songListJSON struct {
	Songs []songJSON `json:"songs"`
}

// madeUpSong is the arguments of music_add_song for a made-up English
// Classic on DAM, which callers change.
func madeUpSong() map[string]any {
	return map[string]any{
		"title":    "Paper Lanterns Over Nowhere",
		"artist":   "The Imaginary Tides",
		"language": "en",
		"kind":     "classic",
		"crowd":    "both",
		"karaoke":  map[string]any{"dam": true, "joysound": nil},
		"links": map[string]any{
			"spotifyTrackId": "4uLU6hMCjMI75M1A2tKUQC",
			"youtubeUrl":     "https://www.youtube.com/watch?v=madeup0001",
			"geniusUrl":      "https://genius.com/The-imaginary-tides-paper-lanterns-over-nowhere-lyrics",
		},
		"notes": map[string]any{
			"gist":   "A made-up anthem about walking home after a festival, everyone's last song of the night.",
			"chorus": []any{map[string]any{"quote": "lanterns over nowhere", "meaning": "the lights of a town that has gone to sleep"}},
		},
	}
}

func ptr[T any](v T) *T { return &v }

func TestTheAssistantAddsASuggestedSongAndGetsItBack(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()

	added := callTool[songJSON](t, session, "music_add_song", madeUpSong())

	want := songJSON{
		ID:       added.ID,
		Title:    "Paper Lanterns Over Nowhere",
		Artist:   "The Imaginary Tides",
		Language: "en",
		Kind:     "classic",
		Crowd:    "both",
		Karaoke:  map[string]*bool{"dam": ptr(true), "joysound": nil},
		Links: map[string]*string{
			"spotifyTrackId": ptr("4uLU6hMCjMI75M1A2tKUQC"),
			"youtubeUrl":     ptr("https://www.youtube.com/watch?v=madeup0001"),
			"geniusUrl":      ptr("https://genius.com/The-imaginary-tides-paper-lanterns-over-nowhere-lyrics"),
		},
		Notes: &notesJSON{
			Gist:   "A made-up anthem about walking home after a festival, everyone's last song of the night.",
			Chorus: []quoteJSON{{Quote: "lanterns over nowhere", Meaning: "the lights of a town that has gone to sleep"}},
		},
		Progress:   "suggested",
		Source:     "hunt",
		AddedAt:    today,
		ProgressAt: today,
	}
	if added.ID == "" || !reflect.DeepEqual(added, want) {
		t.Errorf("music_add_song = %+v\nwant %+v", added, want)
	}
	if got := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": added.ID}); !reflect.DeepEqual(got, want) {
		t.Errorf("music_get_song = %+v\nwant %+v", got, want)
	}
}

func TestASongTheOwnerAddsIsLearningAndDecided(t *testing.T) {
	_, phone := signedInBrowser(t)
	args := madeUpSong()
	args["progress"] = "learning"

	added := callTool[songJSON](t, phone.tools(), "music_add_song", args)

	if added.Progress != "learning" || added.Source != "owner" || added.HuntID != nil {
		t.Errorf("a Song added as learning is %s from %s (Hunt %v); want learning from the owner, no Hunt", added.Progress, added.Source, added.HuntID)
	}
	if added.DecidedAt == nil || !added.DecidedAt.Equal(today) || !added.ProgressAt.Equal(today) {
		t.Errorf("a Song added as learning was decided at %v, its Progress at %s; want both now, %s", added.DecidedAt, added.ProgressAt, today)
	}
}

func TestASongAddedAgainIsRefusedWithTheOneKept(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()
	kept := callTool[songJSON](t, session, "music_add_song", madeUpSong())

	// Matched despite case, width, punctuation and spaces.
	again := madeUpSong()
	again["title"] = "PAPER-LANTERNS, over nowhere!"
	again["artist"] = "ｔｈｅ　ImaginaryTides"
	again["progress"] = "learning"
	why := toolError(t, session, "music_add_song", again)
	if !strings.Contains(why, kept.ID) || !strings.Contains(why, "suggested") {
		t.Errorf("adding the Song again was refused with %q; want it to give the one kept, %s, and its Progress, suggested", why, kept.ID)
	}

	// And despite a symbol, such as the tilde a wave dash becomes.
	tilde := callTool[songJSON](t, session, "music_add_song", with("title", "作り話の歌〜"))
	why = toolError(t, session, "music_add_song", with("title", "作り話の歌～"))
	if !strings.Contains(why, tilde.ID) {
		t.Errorf("adding the Song again with a fullwidth tilde was refused with %q; want it to give the one kept, %s", why, tilde.ID)
	}

	// Another artist's song of the same title is another Song.
	cover := madeUpSong()
	cover["artist"] = "The Imaginary Tides Tribute Band"
	callTool[songJSON](t, session, "music_add_song", cover)
}

func TestTheSpotifyTrackIDIsKeptBareFromEachForm(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()
	const id = "4uLU6hMCjMI75M1A2tKUQC"

	for i, form := range []string{
		id,
		"spotify:track:" + id,
		"https://open.spotify.com/track/" + id + "?si=0123456789abcdef",
		"open.spotify.com/intl-ja/track/" + id,
	} {
		args := madeUpSong()
		args["title"] = fmt.Sprintf("Made-Up Song Number %d", i)
		args["links"] = map[string]any{"spotifyTrackId": form}
		added := callTool[songJSON](t, session, "music_add_song", args)
		if got := added.Links["spotifyTrackId"]; got == nil || *got != id {
			t.Errorf("music_add_song with the Spotify track %q kept %v; want %s", form, got, id)
		}
	}

	for _, bad := range []string{
		"4uLU6hMCjMI75M1A2tKUQ",
		"spotify:album:" + id,
		"https://open.spotify.com/album/" + id,
		"https://example.com/track/" + id,
	} {
		args := madeUpSong()
		args["links"] = map[string]any{"spotifyTrackId": bad}
		if why := toolError(t, session, "music_add_song", args); !strings.Contains(why, "spotifyTrackId") {
			t.Errorf("music_add_song with the Spotify track %q was refused with %q; want it to name spotifyTrackId", bad, why)
		}
	}
}

// with is madeUpSong's arguments with field set to value; a dotted field is
// in an object.
func with(field string, value any) map[string]any {
	args := madeUpSong()
	if parent, child, ok := strings.Cut(field, "."); ok {
		args[parent].(map[string]any)[child] = value
	} else {
		args[field] = value
	}
	return args
}

func TestBadSongFieldsAreRefused(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()

	for _, tc := range []struct {
		args map[string]any
		// says is a word of the refusal, naming what's wrong.
		says string
	}{
		{with("title", " "), "title"},
		{with("artist", ""), "artist"},
		{with("language", "fr"), "language"},
		{with("language", nil), "language"},
		{with("kind", "oldie"), "kind"},
		{with("crowd", "everyone"), "crowd"},
		{with("progress", "chorus"), "progress"},
		{with("progress", "done"), "progress"},
		{with("links.youtubeUrl", "http://www.youtube.com/watch?v=madeup0001"), "youtubeUrl"},
		{with("links.youtubeUrl", "https://vimeo.com/madeup0001"), "youtubeUrl"},
		{with("links.youtubeUrl", "https://notyoutube.com/watch?v=madeup0001"), "youtubeUrl"},
		{with("links.geniusUrl", "https://lyrics.example.com/made-up-lyrics"), "geniusUrl"},
		{with("links.geniusUrl", "genius.com/made-up-lyrics"), "geniusUrl"},
		{with("karaoke", map[string]any{"dam": true, "cyberdam": true}), "cyberdam"},
		{with("lyrics", "la la la"), "lyrics"},
	} {
		if why := toolError(t, session, "music_add_song", tc.args); !strings.Contains(why, tc.says) {
			t.Errorf("music_add_song with %v refused with %q; want it to say %s", tc.args, why, tc.says)
		}
	}

	if list := callTool[songListJSON](t, session, "music_list_songs", nil); len(list.Songs) != 0 {
		t.Errorf("after only refused adds, music_list_songs = %+v; want no Songs", list.Songs)
	}

	// Each link may be on another host of its site.
	for i, links := range []map[string]any{
		{"youtubeUrl": "https://youtu.be/madeup0001"},
		{"youtubeUrl": "https://music.youtube.com/watch?v=madeup0001"},
		{"youtubeUrl": "https://youtube.com/watch?v=madeup0001", "geniusUrl": "https://www.genius.com/made-up-lyrics"},
	} {
		args := with("links", links)
		args["title"] = fmt.Sprintf("Made-Up Linked Song %d", i)
		callTool[songJSON](t, session, "music_add_song", args)
	}
}

// chorus is n made-up chorus lines' notes.
func chorus(n int) []any {
	lines := []any{}
	for i := range n {
		lines = append(lines, map[string]any{"quote": fmt.Sprintf("made-up line %d", i+1), "meaning": "something made up"})
	}
	return lines
}

func TestSongNotesQuoteOnlyAFewWords(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()
	gist := "A made-up song."
	long := map[string]any{"quote": strings.Repeat("a", 41), "meaning": "too long a pointer"}

	for _, tc := range []struct {
		notes map[string]any
		says  string
	}{
		{map[string]any{"gist": gist, "chorus": []any{long}}, "Song Notes quote at most 40 characters"},
		{map[string]any{"gist": gist, "chorus": chorus(1), "verse": long}, "Song Notes quote at most 40 characters"},
		{map[string]any{"gist": gist, "chorus": chorus(13)}, "12"},
		{map[string]any{"gist": gist, "chorus": chorus(0)}, "chorus"},
		{map[string]any{"gist": gist}, "chorus"},
		{map[string]any{"gist": gist, "chorus": []any{map[string]any{"quote": "made-up line", "meaning": " "}}}, "meaning"},
		{map[string]any{"gist": gist, "chorus": []any{map[string]any{"quote": "", "meaning": "something"}}}, "quote"},
		{map[string]any{"gist": " ", "chorus": chorus(1)}, "gist"},
		{map[string]any{"gist": strings.Repeat("a", 1501), "chorus": chorus(1)}, "1500"},
		{map[string]any{"gist": gist, "chorus": chorus(1), "japanese": "読み方: made-up readings"}, "japanese"},
	} {
		if why := toolError(t, session, "music_add_song", with("notes", tc.notes)); !strings.Contains(why, tc.says) {
			t.Errorf("music_add_song with the notes %v refused with %q; want it to say %s", tc.notes, why, tc.says)
		}
	}
	if why := toolError(t, session, "music_add_song", with("notes", nil)); !strings.Contains(why, "notes") {
		t.Errorf("music_add_song without notes refused with %q; want it to say notes", why)
	}

	// 40 characters is the most, however many bytes they take, and 12 lines.
	japanese := madeUpSong()
	japanese["title"], japanese["titleReading"], japanese["language"] = "作り話の歌", "つくりばなしのうた", "ja"
	japanese["notes"] = map[string]any{
		"gist":     strings.Repeat("あ", 1500),
		"chorus":   append(chorus(11), map[string]any{"quote": strings.Repeat("あ", 40), "meaning": "a long pointer"}),
		"verse":    map[string]any{"quote": "made-up verse", "meaning": "a made-up highlight"},
		"japanese": strings.Repeat("あ", 1500),
	}
	added := callTool[songJSON](t, session, "music_add_song", japanese)
	if n := added.Notes; n == nil || len(n.Chorus) != 12 || n.Verse == nil || n.Japanese == nil || *added.TitleReading != "つくりばなしのうた" {
		t.Errorf("a Japanese Song's notes at their limits were kept as %+v, reading %v", added.Notes, added.TitleReading)
	}
}

func TestASuggestedSongInEnglishOrJapaneseIsOnDAMOrJoysound(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()

	for _, karaoke := range []map[string]any{
		{"dam": nil, "joysound": nil},
		{"dam": false, "joysound": false},
		{"dam": false},
	} {
		for _, language := range []string{"en", "ja"} {
			args := with("karaoke", karaoke)
			args["language"] = language
			if why := toolError(t, session, "music_add_song", args); !strings.Contains(why, "DAM") || !strings.Contains(why, "JOYSOUND") {
				t.Errorf("a Suggested %s Song with karaoke %v was refused with %q; want it to name DAM and JOYSOUND", language, karaoke, why)
			}
		}
	}
	if why := toolError(t, session, "music_add_song", with("karaoke", nil)); !strings.Contains(why, "DAM") {
		t.Errorf("a Suggested en Song without karaoke was refused with %q; want it to name DAM", why)
	}

	// The Owner's own Song needn't be, nor a Spanish one.
	owners := with("karaoke", map[string]any{"dam": false, "joysound": nil})
	owners["progress"] = "learning"
	callTool[songJSON](t, session, "music_add_song", owners)
	spanish := with("karaoke", nil)
	spanish["title"], spanish["language"] = "Canción Inventada", "es"
	added := callTool[songJSON](t, session, "music_add_song", spanish)
	if added.Karaoke["dam"] != nil || added.Karaoke["joysound"] != nil {
		t.Errorf("a Spanish Song added without karaoke has %v; want both unchecked", added.Karaoke)
	}
	joysound := with("karaoke", map[string]any{"dam": false, "joysound": true})
	joysound["title"] = "Another Made-Up Song"
	callTool[songJSON](t, session, "music_add_song", joysound)
}

// titles are the titles of songs, in order.
func titles(songs []songJSON) []string {
	list := []string{}
	for _, song := range songs {
		list = append(list, song.Title)
	}
	return list
}

func TestTheAssistantListsSongsByEveryFilterNewestProgressFirst(t *testing.T) {
	n, phone := signedInBrowser(t)
	session := phone.tools()
	for i, song := range []map[string]any{
		{"title": "Neon Harbor Lights", "artist": "Made-Up Band", "language": "en", "kind": "classic", "crowd": "both"},
		{"title": "夜明けの作り話", "titleReading": "よあけのつくりばなし", "artist": "架空バンド", "language": "ja", "kind": "trending", "crowd": "japanese", "progress": "learning"},
		{"title": "Canción del Faro", "artist": "Los Inventados", "language": "es", "kind": "classic", "crowd": "international"},
		{"title": "Midnight Carousel", "artist": "MADE-UP BAND", "language": "en", "kind": "trending", "crowd": "international", "progress": "learning"},
	} {
		n.clock.Set(today.Add(time.Duration(i) * time.Minute))
		args := madeUpSong()
		for field, value := range song {
			args[field] = value
		}
		callTool[songJSON](t, session, "music_add_song", args)
	}

	for _, tc := range []struct {
		filter map[string]any
		want   []string
	}{
		{nil, []string{"Midnight Carousel", "Canción del Faro", "夜明けの作り話", "Neon Harbor Lights"}},
		{map[string]any{"progress": []string{"suggested"}}, []string{"Canción del Faro", "Neon Harbor Lights"}},
		{map[string]any{"progress": []string{"learning", "chorus"}}, []string{"Midnight Carousel", "夜明けの作り話"}},
		{map[string]any{"progress": []string{"skipped"}}, []string{}},
		{map[string]any{"language": "en"}, []string{"Midnight Carousel", "Neon Harbor Lights"}},
		{map[string]any{"crowd": "international"}, []string{"Midnight Carousel", "Canción del Faro"}},
		{map[string]any{"kind": "classic"}, []string{"Canción del Faro", "Neon Harbor Lights"}},
		{map[string]any{"query": "made-up band"}, []string{"Midnight Carousel", "Neon Harbor Lights"}},
		{map[string]any{"query": "よあけ"}, []string{"夜明けの作り話"}},
		{map[string]any{"query": "harbor"}, []string{"Neon Harbor Lights"}},
		{map[string]any{"query": "faro", "language": "es", "crowd": "international", "kind": "classic", "progress": []string{"suggested"}}, []string{"Canción del Faro"}},
		{map[string]any{"language": "en", "progress": []string{"learning"}}, []string{"Midnight Carousel"}},
		{map[string]any{"limit": 2}, []string{"Midnight Carousel", "Canción del Faro"}},
	} {
		list := callTool[songListJSON](t, session, "music_list_songs", tc.filter)
		if got := titles(list.Songs); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("music_list_songs with %v = %q; want %q", tc.filter, got, tc.want)
		}
		for _, song := range list.Songs {
			if song.Notes != nil || song.ID == "" {
				t.Errorf("music_list_songs' summary of %s has notes %+v and id %q; want no notes, and its id", song.Title, song.Notes, song.ID)
			}
		}
	}

	for _, tc := range []struct {
		filter map[string]any
		says   string
	}{
		{map[string]any{"progress": []string{"done"}}, "progress"},
		{map[string]any{"progress": "learning"}, "progress"},
		{map[string]any{"language": "fr"}, "language"},
		{map[string]any{"crowd": "everyone"}, "crowd"},
		{map[string]any{"kind": "oldie"}, "kind"},
		{map[string]any{"limit": 0}, "limit"},
	} {
		if why := toolError(t, session, "music_list_songs", tc.filter); !strings.Contains(why, tc.says) {
			t.Errorf("music_list_songs with %v refused with %q; want it to say %s", tc.filter, why, tc.says)
		}
	}
}

func TestTheAssistantChangesOnlyTheSongFieldsItSends(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()
	song := callTool[songJSON](t, session, "music_add_song", madeUpSong())

	got := callTool[songJSON](t, session, "music_update_song", map[string]any{
		"id":      song.ID,
		"kind":    "trending",
		"karaoke": map[string]any{"joysound": true},
		"links":   map[string]any{"youtubeUrl": "https://youtu.be/madeup0002", "geniusUrl": ""},
		"notes": map[string]any{
			"gist":   "A made-up anthem, rewritten.",
			"chorus": chorus(2),
			"verse":  map[string]any{"quote": "made-up verse", "meaning": "a made-up highlight"},
		},
	})
	want := song
	want.Kind = "trending"
	want.Karaoke = map[string]*bool{"dam": ptr(true), "joysound": ptr(true)}
	want.Links = map[string]*string{
		"spotifyTrackId": ptr("4uLU6hMCjMI75M1A2tKUQC"),
		"youtubeUrl":     ptr("https://youtu.be/madeup0002"),
		"geniusUrl":      nil,
	}
	want.Notes = &notesJSON{
		Gist:   "A made-up anthem, rewritten.",
		Chorus: []quoteJSON{{"made-up line 1", "something made up"}, {"made-up line 2", "something made up"}},
		Verse:  &quoteJSON{"made-up verse", "a made-up highlight"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("music_update_song = %+v\nwant %+v", got, want)
	}
	if got := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": song.ID}); !reflect.DeepEqual(got, want) {
		t.Errorf("music_get_song after the update = %+v\nwant %+v", got, want)
	}

	// A Japanese Song keeps its Japanese notes only while it is in Japanese.
	got = callTool[songJSON](t, session, "music_update_song", map[string]any{
		"id": song.ID, "title": "作り話の灯籠", "titleReading": "つくりばなしのとうろう", "language": "ja",
		"notes": map[string]any{"gist": "A made-up anthem.", "chorus": chorus(1), "japanese": "made-up readings"},
	})
	if got.Title != "作り話の灯籠" || got.TitleReading == nil || *got.TitleReading != "つくりばなしのとうろう" ||
		got.Notes.Japanese == nil || *got.Notes.Japanese != "made-up readings" {
		t.Errorf("after making the Song Japanese: %+v", got)
	}
	if why := toolError(t, session, "music_update_song", map[string]any{"id": song.ID, "language": "en"}); !strings.Contains(why, "japanese") {
		t.Errorf("making a Song with Japanese notes English was refused with %q; want it to name japanese", why)
	}
	got = callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "titleReading": ""})
	if got.TitleReading != nil {
		t.Errorf("after taking the reading out, it is %q; want none", *got.TitleReading)
	}
}

func TestBadSongChangesAreRefusedAndChangeNothing(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()
	song := callTool[songJSON](t, session, "music_add_song", madeUpSong())
	other := callTool[songJSON](t, session, "music_add_song", with("title", "Another Made-Up Song"))

	for _, tc := range []struct {
		args map[string]any
		says string
	}{
		{map[string]any{"id": song.ID, "title": "ANOTHER made-up song"}, other.ID},
		{map[string]any{"id": song.ID, "title": ""}, "title"},
		{map[string]any{"id": song.ID, "language": "fr"}, "language"},
		{map[string]any{"id": song.ID, "kind": "oldie"}, "kind"},
		{map[string]any{"id": song.ID, "crowd": "everyone"}, "crowd"},
		{map[string]any{"id": song.ID, "progress": "done"}, "progress"},
		{map[string]any{"id": song.ID, "karaoke": map[string]any{"dam": false}}, "DAM"},
		{map[string]any{"id": song.ID, "karaoke": map[string]any{"cyberdam": true}}, "cyberdam"},
		{map[string]any{"id": song.ID, "links": map[string]any{"spotifyTrackId": "spotify:album:4uLU6hMCjMI75M1A2tKUQC"}}, "spotifyTrackId"},
		{map[string]any{"id": song.ID, "links": map[string]any{"geniusUrl": "https://example.com/made-up"}}, "geniusUrl"},
		{map[string]any{"id": song.ID, "notes": map[string]any{"gist": "A made-up song.", "chorus": chorus(13)}}, "12"},
		{map[string]any{"id": song.ID, "kind": "trending", "notes": map[string]any{"gist": "A made-up song.", "chorus": []any{
			map[string]any{"quote": strings.Repeat("a", 41), "meaning": "too long"}}}}, "Song Notes quote at most 40 characters"},
		{map[string]any{"id": song.ID, "lyrics": "la la la"}, "lyrics"},
		{map[string]any{"id": song.ID, "source": "owner"}, "source"},
		{map[string]any{"id": "000000000000000000000000", "kind": "trending"}, "000000000000000000000000"},
		{map[string]any{"kind": "trending"}, "id"},
	} {
		if why := toolError(t, session, "music_update_song", tc.args); !strings.Contains(why, tc.says) {
			t.Errorf("music_update_song with %v refused with %q; want it to say %s", tc.args, why, tc.says)
		}
	}
	if got := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": song.ID}); !reflect.DeepEqual(got, song) {
		t.Errorf("after only refused changes, the Song is %+v\nwant it unchanged, %+v", got, song)
	}
}

func TestASongIsDecidedOnceWhenItLeavesSuggested(t *testing.T) {
	n, phone := signedInBrowser(t)
	session := phone.tools()
	song := callTool[songJSON](t, session, "music_add_song", madeUpSong())
	if song.DecidedAt != nil {
		t.Fatalf("a Suggested Song was decided at %s; want not yet", song.DecidedAt)
	}

	kept := today.Add(10 * time.Minute)
	n.clock.Set(kept)
	got := callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "progress": "learning"})
	if got.Progress != "learning" || !got.ProgressAt.Equal(kept) || got.DecidedAt == nil || !got.DecidedAt.Equal(kept) {
		t.Errorf("after keeping it: %s at %s, decided at %v; want learning, both at %s", got.Progress, got.ProgressAt, got.DecidedAt, kept)
	}

	// Another field leaves the Progress's time; a step up moves it, but
	// not when the Song was decided.
	n.clock.Set(kept.Add(5 * time.Minute))
	got = callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "crowd": "japanese", "progress": "learning"})
	if !got.ProgressAt.Equal(kept) {
		t.Errorf("after changing only the Crowd, the Progress changed at %s; want still %s", got.ProgressAt, kept)
	}
	learnt := kept.Add(20 * time.Minute)
	n.clock.Set(learnt)
	got = callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "progress": "chorus"})
	if got.Progress != "chorus" || !got.ProgressAt.Equal(learnt) || got.DecidedAt == nil || !got.DecidedAt.Equal(kept) {
		t.Errorf("after learning the chorus: %s at %s, decided at %v; want chorus at %s, decided still at %s",
			got.Progress, got.ProgressAt, got.DecidedAt, learnt, kept)
	}

	// Back to the Inbox and out again: it was decided when it first left.
	n.clock.Set(learnt.Add(10 * time.Minute))
	callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "progress": "suggested"})
	got = callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "progress": "full"})
	if got.Progress != "full" || got.DecidedAt == nil || !got.DecidedAt.Equal(kept) {
		t.Errorf("after leaving Suggested again: %s, decided at %v; want full, decided still at %s", got.Progress, got.DecidedAt, kept)
	}
	if got := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": song.ID}); got.Progress != "full" ||
		got.DecidedAt == nil || !got.DecidedAt.Equal(kept) {
		t.Errorf("music_get_song: %s, decided at %v; want full, decided at %s", got.Progress, got.DecidedAt, kept)
	}
}

func TestASkipTakesAReasonAndLeavingSkippedClearsIt(t *testing.T) {
	n, phone := signedInBrowser(t)
	session := phone.tools()
	song := callTool[songJSON](t, session, "music_add_song", madeUpSong())

	for _, args := range []map[string]any{
		{"id": song.ID, "progress": "skipped"},
		{"id": song.ID, "progress": "skipped", "skip": map[string]any{"note": "Too sad for a party."}},
		{"id": song.ID, "progress": "skipped", "skip": map[string]any{"reason": "boring"}},
	} {
		if why := toolError(t, session, "music_update_song", args); !strings.Contains(why, "skip.reason") {
			t.Errorf("music_update_song with %v refused with %q; want it to name skip.reason", args, why)
		}
	}
	// A skip is only for a Skipped Song.
	if why := toolError(t, session, "music_update_song", map[string]any{"id": song.ID, "skip": map[string]any{"reason": "too_hard"}}); !strings.Contains(why, "skip") {
		t.Errorf("a skip for a Suggested Song was refused with %q; want it to name skip", why)
	}

	skipped := today.Add(10 * time.Minute)
	n.clock.Set(skipped)
	got := callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "progress": "skipped", "skip": map[string]any{"reason": "other"}})
	want := skipJSON{Reason: ptr("other")}
	if got.Progress != "skipped" || got.Skip == nil || !reflect.DeepEqual(*got.Skip, want) || got.DecidedAt == nil || !got.DecidedAt.Equal(skipped) {
		t.Errorf("after skipping it: %s, skip %+v, decided at %v; want skipped, %+v, decided at %s", got.Progress, got.Skip, got.DecidedAt, want, skipped)
	}

	// What the Owner says about an other Skip is kept, the Progress staying.
	got = callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "skip": map[string]any{"note": "Too sad for a party."}})
	want.Note = "Too sad for a party."
	if got.Skip == nil || !reflect.DeepEqual(*got.Skip, want) || !got.ProgressAt.Equal(skipped) {
		t.Errorf("after the Owner's note: skip %+v, Progress at %s; want %+v at %s", got.Skip, got.ProgressAt, want, skipped)
	}
	if got := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": song.ID}); got.Skip == nil || !reflect.DeepEqual(*got.Skip, want) {
		t.Errorf("music_get_song's skip = %+v; want %+v", got.Skip, want)
	}

	got = callTool[songJSON](t, session, "music_update_song", map[string]any{"id": song.ID, "progress": "learning"})
	if got.Progress != "learning" || got.Skip != nil {
		t.Errorf("after keeping it after all: %s, skip %+v; want learning, no skip", got.Progress, got.Skip)
	}
	if got := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": song.ID}); got.Skip != nil {
		t.Errorf("music_get_song's skip after leaving Skipped = %+v; want none", got.Skip)
	}
}

func TestDeletingASongRemovesIt(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()
	wrong := callTool[songJSON](t, session, "music_add_song", madeUpSong())
	kept := callTool[songJSON](t, session, "music_add_song", with("title", "Another Made-Up Song"))

	got := callTool[map[string]string](t, session, "music_delete_song", map[string]any{"id": wrong.ID})

	if got["deleted"] != wrong.ID {
		t.Errorf("music_delete_song = %v; want it deleted %s", got, wrong.ID)
	}
	if why := toolError(t, session, "music_get_song", map[string]any{"id": wrong.ID}); !strings.Contains(why, wrong.ID) {
		t.Errorf("music_get_song of the deleted Song refused with %q; want it to say there is no %s", why, wrong.ID)
	}
	if list := callTool[songListJSON](t, session, "music_list_songs", nil); !reflect.DeepEqual(titles(list.Songs), []string{kept.Title}) {
		t.Errorf("after the delete, music_list_songs = %q; want only %s", titles(list.Songs), kept.Title)
	}
	if why := toolError(t, session, "music_delete_song", map[string]any{"id": wrong.ID}); !strings.Contains(why, wrong.ID) {
		t.Errorf("deleting the Song again refused with %q; want it to say there is no %s", why, wrong.ID)
	}
	// The right song can be added again.
	callTool[songJSON](t, session, "music_add_song", madeUpSong())
}
