package tests

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	coremodel "github.com/feriosch/nando-server/internal/core/model"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// songHuntSettingJSON is when Nando asks for a Song Hunt.
type songHuntSettingJSON struct {
	Enabled bool   `json:"enabled"`
	Cadence string `json:"cadence"`
	Weekday string `json:"weekday"`
	Time    string `json:"time"`
}

// songHuntSettingsJSON is the part of Music's settings about Song Hunts.
type songHuntSettingsJSON struct {
	SongHunt songHuntSettingJSON `json:"songHunt"`
}

func TestSongHuntsAreOffUntilTheOwnerTurnsThemOn(t *testing.T) {
	_, phone := signedInBrowser(t)

	got := callTool[songHuntSettingsJSON](t, phone.tools(), "music_get_settings", nil)

	want := songHuntSettingJSON{Enabled: false, Cadence: "weekly", Weekday: "thursday", Time: "20:00"}
	if got.SongHunt != want {
		t.Errorf("songHunt = %+v, want %+v", got.SongHunt, want)
	}
}

func TestTheAssistantMovesTheSongHuntAndBadOnesAreRefused(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()

	got := callTool[songHuntSettingsJSON](t, session, "music_save_settings", map[string]any{
		"songHunt": map[string]any{"enabled": true, "cadence": "fortnightly", "weekday": "saturday"},
	})
	want := songHuntSettingJSON{Enabled: true, Cadence: "fortnightly", Weekday: "saturday", Time: "20:00"}
	if got.SongHunt != want {
		t.Errorf("after turning it on, fortnightly on Saturday: %+v, want %+v", got.SongHunt, want)
	}
	got = callTool[songHuntSettingsJSON](t, session, "music_save_settings", map[string]any{
		"songHunt": map[string]any{"time": "21:30"},
	})
	if want.Time = "21:30"; got.SongHunt != want {
		t.Errorf("after moving it to 21:30: %+v, want %+v", got.SongHunt, want)
	}
	for _, args := range []map[string]any{
		{"songHunt": map[string]any{}},
		{"songHunt": map[string]any{"weekday": "funday"}},
		{"songHunt": map[string]any{"weekday": "Thursday"}},
		{"songHunt": map[string]any{"cadence": "monthly"}},
		{"songHunt": map[string]any{"time": "20:15"}},
		{"songHunt": map[string]any{"time": "24:00"}},
		{"songHunt": map[string]any{"when": "often"}},
	} {
		toolError(t, session, "music_save_settings", args)
	}
	got = callTool[songHuntSettingsJSON](t, session, "music_get_settings", nil)
	if got.SongHunt != want {
		t.Errorf("after the refused saves: %+v, want %+v unchanged", got.SongHunt, want)
	}
}

// Settings saved before Song Hunts came have no songHunt: it reads as its
// default, and the rest as saved.
func TestSettingsSavedBeforeSongHuntsReadTheSongHuntsDefault(t *testing.T) {
	n, phone := signedInBrowser(t)
	client, err := mongo.Connect(options.Client().ApplyURI(n.mongoURI))
	if err != nil {
		t.Fatalf("connect MongoDB: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	if _, err := client.Database("music").Collection("settings").InsertOne(context.Background(), bson.D{
		{Key: "_id", Value: "settings"}, {Key: "learningLimit", Value: 12},
		{Key: "mixTargets", Value: bson.D{{Key: "languages", Value: bson.D{{Key: "en", Value: 40}, {Key: "ja", Value: 40}, {Key: "es", Value: 20}}}, {Key: "classicShare", Value: 70}}},
		{Key: "tasteProfile", Value: bson.D{{Key: "text", Value: ""}, {Key: "updatedAt", Value: nil}}},
	}); err != nil {
		t.Fatalf("insert the old settings: %v", err)
	}

	got := callTool[struct {
		LearningLimit int                 `json:"learningLimit"`
		SongHunt      songHuntSettingJSON `json:"songHunt"`
	}](t, phone.tools(), "music_get_settings", nil)

	want := songHuntSettingJSON{Enabled: false, Cadence: "weekly", Weekday: "thursday", Time: "20:00"}
	if got.LearningLimit != 12 || got.SongHunt != want {
		t.Errorf("settings = %+v; want learningLimit 12 as saved and songHunt %+v", got, want)
	}
}

// at is the time hh:mm days after today, in UTC, the Owner Time Zone until
// set.
func at(days, hh, mm int) time.Time {
	return time.Date(today.Year(), today.Month(), today.Day()+days, hh, mm, 0, 0, time.UTC)
}

// tickAt runs Core's tick, as Cloud Scheduler does, with the clock at now.
func (n *nando) tickAt(now time.Time) {
	n.t.Helper()
	n.clock.Set(now)
	n.tick()
}

// asks are the first lines of the Music bot's messages that ask for a Song
// Hunt, so far.
func (n *nando) asks() []string {
	var got []string
	for _, c := range n.telegram.CallsTo("sendMessage") {
		if text := c.Params["text"].(string); c.Token == musicBotToken && strings.Contains(text, "Song Hunt") {
			got = append(got, strings.SplitN(text, "\n", 2)[0])
		}
	}
	return got
}

// turnOnSongHunts has the Music Assistant turn Song Hunts on, with the rest
// of songHunt as given.
func turnOnSongHunts(t *testing.T, phone *browser, songHunt map[string]any) {
	t.Helper()
	songHunt["enabled"] = true
	callTool[songHuntSettingsJSON](t, phone.tools(), "music_save_settings", map[string]any{"songHunt": songHunt})
}

func TestTheSongHuntIsAskedForOnceAtItsSlotInTheMusicChat(t *testing.T) {
	n, phone := signedInBrowser(t)
	turnOnSongHunts(t, phone, map[string]any{})

	n.tickAt(at(0, 19, 30)) // Thursday, before 20:00
	if got := n.asks(); len(got) != 0 {
		t.Fatalf("asks before 20:00 = %v, want none", got)
	}
	n.tickAt(at(0, 20, 0))
	n.tickAt(at(0, 20, 5)) // the next tick in the same half hour
	if got := len(n.trigger.Received()); got != 1 {
		t.Errorf("the scheduled task was woken %d times; want once, for the ask", got)
	}
	n.tickAt(at(1, 20, 0)) // Friday

	if got, want := n.asks(), []string{"🎤 Song Hunt"}; !reflect.DeepEqual(got, want) {
		t.Errorf("asks = %v, want %v once, by the Music bot", got, want)
	}
	talk, err := n.core.Talk(context.Background(), "music")
	if err != nil {
		t.Fatalf("Talk(music): %v", err)
	}
	if got := talk.Messages; len(got) != 1 || got[0].From != coremodel.FromNando || got[0].State != coremodel.MessageWaiting {
		t.Errorf("the Music Talk = %+v; want the ask, waiting for a run", got)
	}

	n.tickAt(at(7, 20, 0)) // the next Thursday
	if got := len(n.asks()); got != 2 {
		t.Errorf("asks after a week = %d, want 2: weekly", got)
	}
}

func TestNoSongHuntIsAskedForWhileTheyAreOff(t *testing.T) {
	n, _ := signedInBrowser(t)

	n.tickAt(at(0, 20, 0))

	if got := n.asks(); len(got) != 0 {
		t.Errorf("asks while off = %v, want none", got)
	}
}

func TestTheSongHuntIsAskedForAtTheWeekdayAndTimeSet(t *testing.T) {
	n, phone := signedInBrowser(t)
	turnOnSongHunts(t, phone, map[string]any{"weekday": "saturday", "time": "09:30"})

	n.tickAt(at(0, 20, 0)) // Thursday
	n.tickAt(at(2, 9, 0))  // Saturday
	n.tickAt(at(2, 9, 30))

	if got, want := n.asks(), []string{"🎤 Song Hunt"}; !reflect.DeepEqual(got, want) {
		t.Errorf("asks = %v, want %v on Saturday at 09:30 only", got, want)
	}
}

// nextHuntCardJSON is the part of the Music Home Card about Song Hunts.
type nextHuntCardJSON struct {
	NextHunt *time.Time `json:"nextHunt"`
}

// nextHunt is the Home Card's nextHunt, read at now.
func (d *browser) nextHunt(now time.Time) *time.Time {
	d.nando.t.Helper()
	d.nando.clock.Set(now)
	return get[nextHuntCardJSON](d, "/api/music/home-card", 200).NextHunt
}

// wantNextHunt fails the test unless the Home Card's nextHunt at now is
// want, or null for nil.
func (d *browser) wantNextHunt(now time.Time, want *time.Time, why string) {
	d.nando.t.Helper()
	got := d.nextHunt(now)
	if (got == nil) != (want == nil) || (got != nil && !got.Equal(*want)) {
		d.nando.t.Errorf("nextHunt at %s = %v; want %v: %s", now.Format(time.RFC3339), got, want, why)
	}
}

func TestTheHomeCardsNextHuntIsTheNextAsk(t *testing.T) {
	_, phone := signedInBrowser(t)

	phone.wantNextHunt(at(0, 12, 0), nil, "Song Hunts are off")
	turnOnSongHunts(t, phone, map[string]any{})
	thisThursday, nextThursday := at(0, 20, 0), at(7, 20, 0)
	phone.wantNextHunt(at(0, 12, 0), &thisThursday, "today's, at 20:00")
	phone.wantNextHunt(at(0, 20, 30), &nextThursday, "today's is past")
	phone.wantNextHunt(at(2, 9, 0), &nextThursday, "on Saturday, next Thursday's")
}

func TestAFortnightlySongHuntSkipsTheWeekAfterAFinishedHunt(t *testing.T) {
	n, phone := signedInBrowser(t)
	turnOnSongHunts(t, phone, map[string]any{"cadence": "fortnightly"})

	n.tickAt(at(0, 20, 0))
	hunt := phone.startHunt("scheduled", at(0, 20, 5))
	phone.finishHunt(hunt.ID, at(0, 20, 45))
	inTwoWeeks := at(14, 20, 0)
	phone.wantNextHunt(at(1, 12, 0), &inTwoWeeks, "next week's is skipped")
	n.tickAt(at(7, 20, 0))
	if got := len(n.asks()); got != 1 {
		t.Errorf("asks by the week after the finished Hunt = %d, want 1: it is skipped", got)
	}
	n.tickAt(at(14, 20, 0))
	if got := len(n.asks()); got != 2 {
		t.Errorf("asks two weeks after = %d, want 2", got)
	}
}

func TestAFortnightlyHuntFinishedMidweekHoldsBackTwoAsks(t *testing.T) {
	_, phone := signedInBrowser(t)
	turnOnSongHunts(t, phone, map[string]any{"cadence": "fortnightly"})
	// Monday: 3 and 10 days before the next two Thursdays, both held back.
	hunt := phone.startHunt("asked", at(4, 10, 0))
	phone.finishHunt(hunt.ID, at(4, 10, 30))

	inThreeWeeks := at(21, 20, 0)
	phone.wantNextHunt(at(5, 12, 0), &inThreeWeeks, "the next two Thursdays are within 13 days of the Hunt")
}

func TestAWeeklySongHuntIsAskedForTheWeekAfterAFinishedHunt(t *testing.T) {
	n, phone := signedInBrowser(t)
	turnOnSongHunts(t, phone, map[string]any{})
	hunt := phone.startHunt("asked", at(1, 10, 0))
	phone.finishHunt(hunt.ID, at(1, 10, 30))

	n.tickAt(at(7, 20, 0))

	if got := len(n.asks()); got != 1 {
		t.Errorf("asks the week after a finished Hunt = %d, want 1: weekly", got)
	}
}

func TestNoSongHuntIsAskedForAtOneAndAHalfTimesTheLearningLimit(t *testing.T) {
	n, phone := signedInBrowser(t)
	turnOnSongHunts(t, phone, map[string]any{})
	callTool[settingsJSON](t, phone.tools(), "music_save_settings", map[string]any{"learningLimit": 3})
	// 1.5 times 3 is 4.5, rounded up to 5.
	phone.learningSongs("Kept One", "Kept Two", "Kept Three", "Kept Four")

	thisThursday := at(0, 20, 0)
	phone.wantNextHunt(at(0, 12, 0), &thisThursday, "4 at Learning is under 5")
	n.tickAt(at(0, 20, 0))
	if got := len(n.asks()); got != 1 {
		t.Fatalf("asks at 4 Songs at Learning = %d, want 1", got)
	}

	phone.nando.clock.Set(at(1, 12, 0))
	phone.learningSongs("Kept Five")
	phone.wantNextHunt(at(1, 12, 0), nil, "5 at Learning holds the Hunts back")
	n.tickAt(at(7, 20, 0))
	if got := len(n.asks()); got != 1 {
		t.Errorf("asks at 5 Songs at Learning = %d, want still 1", got)
	}
}
