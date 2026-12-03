package tests

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
)

// assistantSkill is the Music Assistant's skill (ADR 0022).
const assistantSkill = "../../../skills/assistants/music/SKILL.md"

// skillToolName is how a skill names a Music Tool.
var skillToolName = regexp.MustCompile(`music_[a-z_]+`)

// readAssistantSkill is the Music Assistant's skill, which must start with
// frontmatter naming and describing it.
func readAssistantSkill(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(assistantSkill)
	if err != nil {
		t.Fatalf("read the Music Assistant's skill: %v", err)
	}
	text := string(b)
	if !strings.HasPrefix(text, "---\nname: assistant-music\ndescription:") {
		t.Error("the skill must start with frontmatter naming it assistant-music and describing it")
	}
	return text
}

// TestTheMusicAssistantUsesOnlyServedToolsAndAsksBeforeDestructiveOnes keeps
// the skill in step with the Tools: every Music Tool it names is served, and
// any Music Tool Nando marks destructive, once one is added, is named in an
// "ask the Owner first" sentence.
func TestTheMusicAssistantUsesOnlyServedToolsAndAsksBeforeDestructiveOnes(t *testing.T) {
	_, phone := signedInBrowser(t)
	listed, err := phone.tools().ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	served := map[string]bool{}
	var destructive []string
	for _, tool := range listed.Tools {
		served[tool.Name] = true
		if strings.HasPrefix(tool.Name, "music_") && tool.Annotations != nil &&
			tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint {
			destructive = append(destructive, tool.Name)
		}
	}

	text := readAssistantSkill(t)
	for _, name := range skillToolName.FindAllString(text, -1) {
		if !served[name] {
			t.Errorf("the Music Assistant's skill names %s, which Nando doesn't serve", name)
		}
	}
	if len(destructive) == 0 {
		return
	}
	var ask string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.Contains(line, "ask the Owner first") {
			ask = line
		}
	}
	if ask == "" {
		t.Fatalf("the skill has no \"ask the Owner first\" sentence for the destructive Tools %v", destructive)
	}
	for _, name := range destructive {
		if !strings.Contains(ask, "`"+name+"`") {
			t.Errorf("the \"ask the Owner first\" sentence doesn't name %s", name)
		}
	}
}

// TestTheMusicAssistantNeverWritesOutLyrics checks the skill holds ADR 0022's
// rule up front: Nando never holds a song's lyrics, and Song Notes quote only a
// few words of a line and explain it in Claude's own words.
func TestTheMusicAssistantNeverWritesOutLyrics(t *testing.T) {
	text := readAssistantSkill(t)
	rule := strings.Index(text, "## Never write out lyrics")
	if rule < 0 {
		t.Fatal("the skill has no \"## Never write out lyrics\" section")
	}
	if first := strings.Index(text, "\n## "); first != rule-1 {
		t.Error("\"## Never write out lyrics\" must be the skill's first section, where every run reads it")
	}
	for _, want := range []string{
		"Never write out a song's lyrics",
		"spread across several quotes", // not a whole chorus in pieces
		"at most 40 characters",        // Nando refuses a longer quote
		"your own words",
		"Spotify's synced lyrics", // where the Owner reads them
		"`gist`", "`chorus`", "`verse`", "`japanese`",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the Music Assistant's skill never says %s", want)
		}
	}
}

// TestTheMusicAssistantDoesWhatTheOwnerAsksInTheChat checks the skill holds
// what the Owner can ask the Music Assistant for beyond a Song Hunt: a Song
// they heard, what to sing tonight, the Taste Profile, Music's settings and a
// Song's Progress.
func TestTheMusicAssistantDoesWhatTheOwnerAsksInTheChat(t *testing.T) {
	text := readAssistantSkill(t)
	for _, want := range []string{
		"## Adding Songs the Owner heard",
		"`messenger_get_photo`", "Shazam", "`progress: learning`",
		"## Karaoke night",
		"Karaoke List", "`[\"chorus\", \"full\"]`", "Full Songs first",
		"## The Taste Profile",
		"`music_save_settings`", "short plain sentences", "never a list of Songs",
		"## Settings by chat",
		"`songHunt`", "`learningLimit`", "`mixTargets`",
		"offer to run the Starter Hunt now",
		"## Progress by chat",
		"`music_update_song`", "`skip.reason`",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the Music Assistant's skill never says %s", want)
		}
	}
}

// TestTheMusicAssistantKeepsToItsLane checks the skill holds ADR 0022's
// limits: Japanese words go to the Japanese Assistant, never into Word
// Requests, and the Spotify connector only finds tracks, Nando doing the
// Playlist Sync.
func TestTheMusicAssistantKeepsToItsLane(t *testing.T) {
	text := readAssistantSkill(t)
	for _, want := range []string{
		"## Your lane", "## What you never do",
		"never into Word Requests",
		"Play music",
		"only to find a track with `search`",
		"Nando does the Playlist Sync",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the Music Assistant's skill never says %s", want)
		}
	}
}

// TestTheMusicAssistantRunsSongHunts checks the skill holds ADR 0022's Song
// Hunt: the ask as Nando sends it, the Tools a Hunt runs through in order, how
// it picks Songs, its sources, and the one message it ends with.
func TestTheMusicAssistantRunsSongHunts(t *testing.T) {
	text := readAssistantSkill(t)
	for _, want := range []string{
		"## Song Hunts",
		"🎤 Song Hunt", // the ask, as Nando sends it
		"`music_start_hunt`", "`music_add_song`", "`music_finish_hunt`", "`music_list_hunts`",
		"`huntId`", "`otherSkips`", "`askedOther`", "`onlyBothClassics`",
		"Starter Hunt", "Learning Limit", "Mix Targets", "biggest shortfall",
		"`music_list_songs`", // never suggest a Song Nando holds
		"DAM", "JOYSOUND", "Billboard Japan", "Oricon", "Spotify's charts",
		"rock en español", "Latin party", // the Spanish share
		"Karaoke Availability", "original recording",
		"Nando Inbox", "**Keep** to learn it", "**Already know it**", "**Skip**", // the message and the Starter's how-to
		"🇯🇵", "🌍", "🤝", // language and Crowd as flags
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the Music Assistant's skill never says %s", want)
		}
	}
	if strings.Contains(text, "Song Hunts come later") {
		t.Error("the skill still says Song Hunts come later")
	}
}
