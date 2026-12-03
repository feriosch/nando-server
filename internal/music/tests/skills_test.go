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
// rule: Nando never holds a song's lyrics.
func TestTheMusicAssistantNeverWritesOutLyrics(t *testing.T) {
	if text := readAssistantSkill(t); !strings.Contains(text, "Never write out a song's lyrics") {
		t.Error("the skill never says not to write out a song's lyrics")
	}
}
