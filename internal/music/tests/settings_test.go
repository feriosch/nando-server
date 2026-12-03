package tests

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// mixTargetsJSON is the shares Song Hunts aim for.
type mixTargetsJSON struct {
	Languages    map[string]int `json:"languages"`
	ClassicShare int            `json:"classicShare"`
}

// tasteProfileJSON is Claude's summary of the Owner's taste, and when its
// text last changed.
type tasteProfileJSON struct {
	Text      string     `json:"text"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

// settingsJSON is Music's settings, as the Tools and the web app read them.
type settingsJSON struct {
	LearningLimit int              `json:"learningLimit"`
	MixTargets    mixTargetsJSON   `json:"mixTargets"`
	TasteProfile  tasteProfileJSON `json:"tasteProfile"`
}

// defaultSettings are Music's settings until the Owner first changes them
// (ADR 0022).
func defaultSettings() settingsJSON {
	return settingsJSON{
		LearningLimit: 15,
		MixTargets:    mixTargetsJSON{Languages: map[string]int{"en": 40, "ja": 40, "es": 20}, ClassicShare: 70},
		TasteProfile:  tasteProfileJSON{Text: "", UpdatedAt: nil},
	}
}

func TestMusicSettingsStartAtTheirDefaults(t *testing.T) {
	_, phone := signedInBrowser(t)

	got := callTool[settingsJSON](t, phone.tools(), "music_get_settings", nil)

	if want := defaultSettings(); !reflect.DeepEqual(got, want) {
		t.Errorf("music_get_settings = %+v, want the defaults %+v", got, want)
	}
}

func TestTheAssistantChangesOnlyTheMusicSettingsItSends(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()

	got := callTool[settingsJSON](t, session, "music_save_settings", map[string]any{"learningLimit": 10})
	want := defaultSettings()
	want.LearningLimit = 10
	if !reflect.DeepEqual(got, want) {
		t.Errorf("after setting the Learning Limit: %+v, want %+v", got, want)
	}

	// Within the Mix Targets, only the fields sent change.
	got = callTool[settingsJSON](t, session, "music_save_settings", map[string]any{
		"mixTargets": map[string]any{"classicShare": 60},
	})
	want.MixTargets.ClassicShare = 60
	if !reflect.DeepEqual(got, want) {
		t.Errorf("after changing the Classic share: %+v, want %+v", got, want)
	}

	got = callTool[settingsJSON](t, session, "music_save_settings", map[string]any{
		"mixTargets": map[string]any{"languages": map[string]int{"en": 30, "ja": 50, "es": 20}},
	})
	want.MixTargets.Languages = map[string]int{"en": 30, "ja": 50, "es": 20}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("after changing the languages: %+v, want %+v", got, want)
	}

	// A language left out is 0.
	got = callTool[settingsJSON](t, session, "music_save_settings", map[string]any{
		"mixTargets": map[string]any{"languages": map[string]int{"en": 50, "ja": 50}},
	})
	want.MixTargets.Languages = map[string]int{"en": 50, "ja": 50, "es": 0}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("after leaving Spanish out: %+v, want %+v", got, want)
	}
	if got := callTool[settingsJSON](t, session, "music_get_settings", nil); !reflect.DeepEqual(got, want) {
		t.Errorf("music_get_settings = %+v, want what was saved %+v", got, want)
	}
}

func TestTheTasteProfilesUpdatedAtMovesOnlyWhenItsTextChanges(t *testing.T) {
	n, phone := signedInBrowser(t)
	session := phone.tools()

	got := callTool[settingsJSON](t, session, "music_save_settings", map[string]any{
		"tasteProfile": map[string]any{"text": "Likes big choruses; skips slow ballads."},
	})
	if got.TasteProfile.Text != "Likes big choruses; skips slow ballads." || got.TasteProfile.UpdatedAt == nil ||
		!got.TasteProfile.UpdatedAt.Equal(today) {
		t.Fatalf("after the first Taste Profile: %+v, want its text, updated now (%s)", got.TasteProfile, today)
	}

	// The same text, or another field, leaves updatedAt where it was.
	n.clock.Set(today.Add(48 * time.Hour))
	// The Connector's access expires meanwhile: a later run approves its own.
	session = phone.tools()
	got = callTool[settingsJSON](t, session, "music_save_settings", map[string]any{
		"tasteProfile":  map[string]any{"text": "Likes big choruses; skips slow ballads."},
		"learningLimit": 12,
	})
	if got.TasteProfile.UpdatedAt == nil || !got.TasteProfile.UpdatedAt.Equal(today) {
		t.Errorf("after saving the same text: updatedAt = %v, want still %s", got.TasteProfile.UpdatedAt, today)
	}
	got = callTool[settingsJSON](t, session, "music_save_settings", map[string]any{"learningLimit": 13})
	if got.TasteProfile.UpdatedAt == nil || !got.TasteProfile.UpdatedAt.Equal(today) {
		t.Errorf("after saving only the Learning Limit: updatedAt = %v, want still %s", got.TasteProfile.UpdatedAt, today)
	}

	later := today.Add(72 * time.Hour)
	n.clock.Set(later)
	session = phone.tools()
	got = callTool[settingsJSON](t, session, "music_save_settings", map[string]any{
		"tasteProfile": map[string]any{"text": "Likes big choruses and city pop."},
	})
	if got.TasteProfile.Text != "Likes big choruses and city pop." || got.TasteProfile.UpdatedAt == nil ||
		!got.TasteProfile.UpdatedAt.Equal(later) {
		t.Errorf("after new text: %+v, want it updated at %s", got.TasteProfile, later)
	}
	if got := callTool[settingsJSON](t, session, "music_get_settings", nil); got.TasteProfile.UpdatedAt == nil ||
		!got.TasteProfile.UpdatedAt.Equal(later) {
		t.Errorf("music_get_settings' Taste Profile = %+v, want what was saved, updated at %s", got.TasteProfile, later)
	}
}

func TestInvalidMusicSettingsAreRefusedAndChangeNothing(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()

	for _, tc := range []struct {
		args map[string]any
		// says is a word of the refusal, naming what's wrong.
		says string
	}{
		{map[string]any{}, "learningLimit"},
		{map[string]any{"learningLimit": 0}, "learningLimit"},
		{map[string]any{"learningLimit": 101}, "learningLimit"},
		{map[string]any{"learningLimit": "lots"}, "learningLimit"},
		{map[string]any{"mixTargets": map[string]any{}}, "mixTargets"},
		{map[string]any{"mixTargets": map[string]any{"languages": map[string]int{"en": 40, "ja": 40, "es": 10}}}, "100"},
		{map[string]any{"mixTargets": map[string]any{"languages": map[string]int{"en": 60, "ja": 60, "es": -20}}}, "es"},
		{map[string]any{"mixTargets": map[string]any{"languages": map[string]int{"en": 40, "ja": 40, "fr": 20}}}, "fr"},
		{map[string]any{"mixTargets": map[string]any{"classicShare": -1}}, "classicShare"},
		{map[string]any{"mixTargets": map[string]any{"classicShare": 101}}, "classicShare"},
		{map[string]any{"tasteProfile": map[string]any{}}, "tasteProfile"},
		{map[string]any{"tasteProfile": map[string]any{"text": strings.Repeat("あ", 4001)}}, "4000"},
		// A misplaced field is refused, not dropped while the rest saves.
		{map[string]any{"learningLimit": 20, "classicShare": 60}, "classicShare"},
		{map[string]any{"mixTargets": map[string]any{"classicShare": 60, "spanish": 30}}, "spanish"},
		// A good field doesn't save when another is refused.
		{map[string]any{"learningLimit": 20, "mixTargets": map[string]any{"classicShare": -5}}, "classicShare"},
	} {
		if why := toolError(t, session, "music_save_settings", tc.args); !strings.Contains(why, tc.says) {
			t.Errorf("music_save_settings with %v refused with %q; want it to say %s", tc.args, why, tc.says)
		}
	}

	if got := callTool[settingsJSON](t, session, "music_get_settings", nil); !reflect.DeepEqual(got, defaultSettings()) {
		t.Errorf("after only refused saves: %+v, want the defaults %+v", got, defaultSettings())
	}
	// 4000 characters is the most, however many bytes they take.
	text := strings.Repeat("あ", 4000)
	if got := callTool[settingsJSON](t, session, "music_save_settings", map[string]any{"tasteProfile": map[string]any{"text": text}}); got.TasteProfile.Text != text {
		t.Errorf("a Taste Profile of 4000 characters wasn't kept whole: %d characters", len([]rune(got.TasteProfile.Text)))
	}
}
