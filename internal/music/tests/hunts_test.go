package tests

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// planJSON is how many Songs Nando tells a Song Hunt to bring.
type planJSON struct {
	Min              int  `json:"min"`
	Max              int  `json:"max"`
	OnlyBothClassics bool `json:"onlyBothClassics"`
}

// huntJSON is a Song Hunt's record.
type huntJSON struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Starter    bool       `json:"starter"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	Failed     bool       `json:"failed"`
	Plan       planJSON   `json:"plan"`
	SongIDs    []string   `json:"songIds"`
	Summary    string     `json:"summary"`
	Errors     []string   `json:"errors"`
	AskedOther []string   `json:"askedOther"`
}

// songRefJSON names a Song.
type songRefJSON struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
}

// huntStartJSON is music_start_hunt's answer.
type huntStartJSON struct {
	ID            string    `json:"id"`
	Starter       bool      `json:"starter"`
	LastFinished  *huntJSON `json:"lastFinished"`
	Plan          planJSON  `json:"plan"`
	Learning      int       `json:"learning"`
	LearningLimit int       `json:"learningLimit"`
	Mix           struct {
		Targets mixTargetsJSON `json:"targets"`
		Kept    map[string]int `json:"kept"`
	} `json:"mix"`
	TasteProfile string        `json:"tasteProfile"`
	OtherSkips   []songRefJSON `json:"otherSkips"`
}

// at sets Nando's clock to now, and returns the session of a Connector the
// Owner approves then: an access token lasts an hour.
func (d *browser) at(now time.Time) *mcp.ClientSession {
	d.nando.t.Helper()
	d.nando.clock.Set(now)
	return d.tools()
}

// startHunt has the Music Assistant start a Song Hunt of kind at now.
func (d *browser) startHunt(kind string, now time.Time) huntStartJSON {
	d.nando.t.Helper()
	return callTool[huntStartJSON](d.nando.t, d.at(now), "music_start_hunt", map[string]any{"kind": kind})
}

// huntSong has the Music Assistant add a made-up Song titled title in the
// Song Hunt huntID.
func (d *browser) huntSong(huntID, title string) songJSON {
	d.nando.t.Helper()
	args := madeUpSong()
	args["title"], args["huntId"] = title, huntID
	return callTool[songJSON](d.nando.t, d.tools(), "music_add_song", args)
}

// finishHunt has the Music Assistant finish the Song Hunt id at now, having
// asked the Owner about the Songs askedOther.
func (d *browser) finishHunt(id string, now time.Time, askedOther ...string) huntJSON {
	d.nando.t.Helper()
	return callTool[huntJSON](d.nando.t, d.at(now), "music_finish_hunt", map[string]any{
		"id": id, "summary": "Found a few made-up songs.", "errors": []string{}, "askedOther": askedOther,
	})
}

func TestTheStarterHuntPlansAboutTwentySongsUntilAHuntFinishesWithASong(t *testing.T) {
	_, phone := signedInBrowser(t)

	first := phone.startHunt("scheduled", at(0, 20, 5))
	if !first.Starter || first.Plan != (planJSON{Min: 18, Max: 22}) || first.LastFinished != nil {
		t.Errorf("the first Hunt = starter %v, plan %+v, lastFinished %+v; want the Starter Hunt's, 18 to 22, none before",
			first.Starter, first.Plan, first.LastFinished)
	}
	phone.finishHunt(first.ID, at(0, 20, 30))

	empty := phone.startHunt("asked", at(1, 10, 0))
	if !empty.Starter || empty.Plan != (planJSON{Min: 18, Max: 22}) {
		t.Errorf("after a Hunt that added nothing: starter %v, plan %+v; want the Starter Hunt's again", empty.Starter, empty.Plan)
	}
	phone.huntSong(empty.ID, "Paper Lanterns Over Nowhere")
	finished := phone.finishHunt(empty.ID, at(1, 10, 30))

	next := phone.startHunt("scheduled", at(7, 20, 5))
	if next.Starter || next.Plan != (planJSON{Min: 3, Max: 5}) {
		t.Errorf("after a Hunt with a Song: starter %v, plan %+v; want 3 to 5", next.Starter, next.Plan)
	}
	if next.LastFinished == nil || next.LastFinished.ID != finished.ID || !reflect.DeepEqual(next.LastFinished.SongIDs, finished.SongIDs) {
		t.Errorf("lastFinished = %+v; want the Hunt that finished last, %+v", next.LastFinished, finished)
	}
}

// finishedHuntWithASong has the Music Assistant run a Song Hunt at now that
// adds a Song, so the next is no Starter Hunt.
func (d *browser) finishedHuntWithASong(now time.Time) {
	d.nando.t.Helper()
	hunt := d.startHunt("asked", now)
	d.huntSong(hunt.ID, "Starter Song "+now.Format("0102"))
	d.finishHunt(hunt.ID, now.Add(10*time.Minute))
}

// learningSongs has the Music Assistant add a made-up Song at Learning for
// each title, as the Owner asked for them.
func (d *browser) learningSongs(titles ...string) {
	d.nando.t.Helper()
	session := d.tools()
	for _, title := range titles {
		args := madeUpSong()
		args["title"], args["progress"] = title, "learning"
		callTool[songJSON](d.nando.t, session, "music_add_song", args)
	}
}

func TestAtTheLearningLimitAHuntBringsOneOrTwoClassicsForBothCrowds(t *testing.T) {
	_, phone := signedInBrowser(t)
	callTool[settingsJSON](t, phone.tools(), "music_save_settings", map[string]any{"learningLimit": 2})
	phone.finishedHuntWithASong(at(0, 12, 0))
	phone.learningSongs("Kept One")

	below := phone.startHunt("asked", at(0, 13, 0))
	if below.Plan != (planJSON{Min: 3, Max: 5}) || below.Learning != 1 || below.LearningLimit != 2 {
		t.Errorf("below the Learning Limit: plan %+v, learning %d of %d; want 3 to 5, 1 of 2", below.Plan, below.Learning, below.LearningLimit)
	}
	phone.finishHunt(below.ID, at(0, 13, 10))
	phone.learningSongs("Kept Two")

	atLimit := phone.startHunt("asked", at(0, 14, 0))
	if want := (planJSON{Min: 1, Max: 2, OnlyBothClassics: true}); atLimit.Plan != want || atLimit.Learning != 2 {
		t.Errorf("at the Learning Limit: plan %+v, learning %d; want %+v, 2", atLimit.Plan, atLimit.Learning, want)
	}
}

func TestSongsAddedWithAHuntIDJoinTheHuntUntilItFinishes(t *testing.T) {
	_, phone := signedInBrowser(t)
	hunt := phone.startHunt("scheduled", at(0, 20, 5))

	first := phone.huntSong(hunt.ID, "Paper Lanterns Over Nowhere")
	second := phone.huntSong(hunt.ID, "Neon Rain on Imaginary Street")

	for _, song := range []songJSON{first, second} {
		if song.Source != "hunt" || song.HuntID == nil || *song.HuntID != hunt.ID || song.Progress != "suggested" {
			t.Errorf("%s: source %q, huntId %v, progress %q; want suggested from the Hunt %s", song.Title, song.Source, song.HuntID, song.Progress, hunt.ID)
		}
	}
	finished := phone.finishHunt(hunt.ID, at(0, 20, 40))
	if want := []string{first.ID, second.ID}; !slices.Equal(finished.SongIDs, want) {
		t.Errorf("the Hunt's songIds = %v; want %v", finished.SongIDs, want)
	}

	session := phone.tools()
	late := madeUpSong()
	late["title"], late["huntId"] = "A Song Too Late", hunt.ID
	if why := toolError(t, session, "music_add_song", late); !strings.Contains(why, "finished") {
		t.Errorf("adding to a finished Hunt was refused with %q; want it to say the Hunt is finished", why)
	}
	unknown := madeUpSong()
	unknown["title"], unknown["huntId"] = "A Song From Nowhere", "6650c0ffee0000000000abcd"
	toolError(t, session, "music_add_song", unknown)
	owners := madeUpSong()
	owners["title"], owners["huntId"], owners["progress"] = "The Owner's Own Song", hunt.ID, "learning"
	toolError(t, session, "music_add_song", owners)
	if got := callTool[songListJSON](t, session, "music_list_songs", nil).Songs; len(got) != 2 {
		t.Errorf("Songs after the refusals = %d; want the Hunt's 2 only", len(got))
	}
}

// addSongs has the Music Assistant add a made-up Song with fields for each
// title, moved to progress, a Skip being as other; and returns them by title.
func (d *browser) addSongs(progress string, fields map[string]any, titles ...string) map[string]songJSON {
	d.nando.t.Helper()
	session := d.tools()
	songs := map[string]songJSON{}
	for _, title := range titles {
		args := madeUpSong()
		for field, value := range fields {
			args[field] = value
		}
		args["title"] = title
		song := callTool[songJSON](d.nando.t, session, "music_add_song", args)
		if progress != "suggested" {
			move := map[string]any{"id": song.ID, "progress": progress}
			if progress == "skipped" {
				move["skip"] = map[string]any{"reason": "other"}
			}
			song = callTool[songJSON](d.nando.t, session, "music_update_song", move)
		}
		songs[title] = song
	}
	return songs
}

func TestAHuntReadsTheMixOfKeptSongsTheTasteProfileAndTheOtherSkips(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()
	callTool[settingsJSON](t, session, "music_save_settings", map[string]any{
		"mixTargets":   map[string]any{"languages": map[string]any{"en": 50, "ja": 30, "es": 20}, "classicShare": 60},
		"tasteProfile": map[string]any{"text": "Likes big made-up choruses."},
	})
	japanese := map[string]any{"language": "ja", "kind": "trending"}
	spanish := map[string]any{"language": "es"}
	phone.addSongs("learning", nil, "English Classic Kept", "Another English Classic Kept")
	phone.addSongs("chorus", japanese, "Japanese Trending Sung")
	phone.addSongs("full", spanish, "Spanish Classic Sung In Full")
	phone.addSongs("suggested", japanese, "Japanese Still Suggested")
	other := phone.addSongs("skipped", nil, "Skipped As Other")["Skipped As Other"]
	callTool[songJSON](t, session, "music_update_song", map[string]any{
		"id":   phone.addSongs("skipped", nil, "Skipped Not My Vibe")["Skipped Not My Vibe"].ID,
		"skip": map[string]any{"reason": "not_my_vibe"},
	})

	got := phone.startHunt("scheduled", at(0, 20, 5))

	if want := map[string]int{"en": 2, "ja": 1, "es": 1, "classic": 3, "trending": 1}; !reflect.DeepEqual(got.Mix.Kept, want) {
		t.Errorf("mix.kept = %v; want %v, the Learning, Chorus and Full Songs", got.Mix.Kept, want)
	}
	if want := (mixTargetsJSON{Languages: map[string]int{"en": 50, "ja": 30, "es": 20}, ClassicShare: 60}); !reflect.DeepEqual(got.Mix.Targets, want) {
		t.Errorf("mix.targets = %+v; want the settings' %+v", got.Mix.Targets, want)
	}
	if got.TasteProfile != "Likes big made-up choruses." {
		t.Errorf("tasteProfile = %q; want the settings' text", got.TasteProfile)
	}
	if want := []songRefJSON{{ID: other.ID, Title: other.Title, Artist: other.Artist}}; !reflect.DeepEqual(got.OtherSkips, want) {
		t.Errorf("otherSkips = %+v; want only the Song Skipped as other, %+v", got.OtherSkips, want)
	}
}

func TestFinishingAHuntMarksTheSongsItAskedAboutSoTheNextLeavesThemOut(t *testing.T) {
	_, phone := signedInBrowser(t)
	skipped := phone.addSongs("skipped", nil, "Asked About", "Not Asked Yet")
	asked, notAsked := skipped["Asked About"], skipped["Not Asked Yet"]
	hunt := phone.startHunt("scheduled", at(0, 20, 5))
	if got := len(hunt.OtherSkips); got != 2 {
		t.Fatalf("otherSkips = %d Songs; want both Skipped as other", got)
	}

	finished := phone.finishHunt(hunt.ID, at(0, 20, 40), asked.ID)

	if finished.FinishedAt == nil || !finished.FinishedAt.Equal(at(0, 20, 40)) || finished.Summary != "Found a few made-up songs." ||
		!slices.Equal(finished.AskedOther, []string{asked.ID}) || finished.Failed {
		t.Errorf("the finished Hunt = %+v; want it finished at 20:40 with its summary and askedOther", finished)
	}
	session := phone.tools()
	song := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": asked.ID})
	if song.Skip == nil || song.Skip.AskedAt == nil || !song.Skip.AskedAt.Equal(at(0, 20, 40)) {
		t.Errorf("the Song asked about has skip %+v; want askedAt 20:40", song.Skip)
	}
	next := phone.startHunt("asked", at(1, 10, 0))
	if want := []songRefJSON{{ID: notAsked.ID, Title: notAsked.Title, Artist: notAsked.Artist}}; !reflect.DeepEqual(next.OtherSkips, want) {
		t.Errorf("the next Hunt's otherSkips = %+v; want only the one never asked about, %+v", next.OtherSkips, want)
	}

	session = phone.tools()
	again := toolError(t, session, "music_finish_hunt", map[string]any{"id": hunt.ID, "summary": "Again."})
	if !strings.Contains(again, "finished") {
		t.Errorf("a second finish was refused with %q; want it to say the Hunt is finished", again)
	}
	for _, bad := range []string{"6650c0ffee0000000000abcd", asked.ID} {
		// No such Song, and one asked about already.
		toolError(t, session, "music_finish_hunt", map[string]any{"id": next.ID, "summary": "Done.", "askedOther": []string{notAsked.ID, bad}})
	}
	if song := callTool[songJSON](t, session, "music_get_song", map[string]any{"id": notAsked.ID}); song.Skip.AskedAt != nil {
		t.Errorf("a refused finish marked %s asked about", notAsked.Title)
	}
	callTool[huntJSON](t, session, "music_finish_hunt", map[string]any{"id": next.ID, "summary": "Done."})
}

func TestAHuntStartedWithinTwoHoursOfAnUnfinishedOneIsRefusedAndAnOlderOneClosesAsFailed(t *testing.T) {
	_, phone := signedInBrowser(t)
	stuck := phone.startHunt("scheduled", at(0, 20, 5))

	why := toolError(t, phone.at(at(0, 22, 0)), "music_start_hunt", map[string]any{"kind": "asked"})
	if !strings.Contains(why, stuck.ID) {
		t.Errorf("a start 1h55m after an unfinished Hunt was refused with %q; want it to name that Hunt", why)
	}
	next := phone.startHunt("asked", at(0, 22, 10))

	hunts := callTool[struct {
		Hunts []huntJSON `json:"hunts"`
	}](t, phone.tools(), "music_list_hunts", nil).Hunts
	if len(hunts) != 2 || hunts[0].ID != next.ID || hunts[1].ID != stuck.ID {
		t.Fatalf("music_list_hunts = %+v; want the new Hunt, then the stuck one", hunts)
	}
	closed := hunts[1]
	if !closed.Failed || closed.FinishedAt == nil || !closed.FinishedAt.Equal(at(0, 22, 10)) || len(closed.Errors) != 1 {
		t.Errorf("the stuck Hunt = %+v; want it closed as failed at 22:10, saying why", closed)
	}
	if open := hunts[0]; open.FinishedAt != nil || open.Kind != "asked" || !open.StartedAt.Equal(at(0, 22, 10)) {
		t.Errorf("the new Hunt = %+v; want it unfinished, asked, started at 22:10", open)
	}
	toolError(t, phone.tools(), "music_finish_hunt", map[string]any{"id": stuck.ID, "summary": "Too late."})
}

func TestTheHuntsAreListedNewestFirstUpToTheLimit(t *testing.T) {
	_, phone := signedInBrowser(t)
	var ids []string
	for day := range 3 {
		hunt := phone.startHunt("scheduled", at(day, 20, 5))
		phone.finishHunt(hunt.ID, at(day, 20, 30))
		ids = append(ids, hunt.ID)
	}

	session := phone.tools()
	got := callTool[struct {
		Hunts []huntJSON `json:"hunts"`
	}](t, session, "music_list_hunts", map[string]any{"limit": 2}).Hunts

	if len(got) != 2 || got[0].ID != ids[2] || got[1].ID != ids[1] {
		t.Errorf("music_list_hunts with limit 2 = %+v; want the last two Hunts, newest first", got)
	}
	for _, limit := range []int{0, 51} {
		toolError(t, session, "music_list_hunts", map[string]any{"limit": limit})
	}
}
