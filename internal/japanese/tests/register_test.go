package tests

import (
	"reflect"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// A Word's Register: its Medium and its Formality, each rated by Claude in 5
// steps from −2 to +2, or Unrated (ADR 0021).

func TestAConnectorAddsAWordWithItsRegister(t *testing.T) {
	n, phone := signedInBrowser(t)
	n.store("groups", group("jlpt_n2", "JLPT N2", n2Picture))
	session := phone.connect()

	added := callTool[createdJSON](t, session, "japanese_add_word",
		with(whisper(), "register", map[string]any{"medium": -1, "formality": 0}))

	want := &registerJSON{Medium: -1, Formality: 0}
	if got := get[wordJSON](phone, "/api/japanese/words/"+added.ID).Register; !reflect.DeepEqual(got, want) {
		t.Errorf("register = %+v, want %+v", got, want)
	}
	found := callTool[wordsJSON](t, session, "japanese_get_word", map[string]any{"id": added.ID})
	if len(found.Words) != 1 || !reflect.DeepEqual(found.Words[0].Register, want) {
		t.Errorf("japanese_get_word = %+v, want the Word with register %+v", found.Words, want)
	}
}

func TestAWordAddedWithoutARegisterIsUnrated(t *testing.T) {
	n, phone := signedInBrowser(t)
	n.store("groups", group("jlpt_n2", "JLPT N2", n2Picture))
	session := phone.connect()

	added := callTool[createdJSON](t, session, "japanese_add_word", whisper())

	if got := get[wordJSON](phone, "/api/japanese/words/"+added.ID).Register; got != nil {
		t.Errorf("register = %+v, want null", got)
	}
}

func TestAConnectorRatesAStoredWordAndOtherUpdatesKeepItsRegister(t *testing.T) {
	n, phone := signedInBrowser(t)
	n.store("groups", group("jlpt_n2", "JLPT N2", n2Picture))
	whispering := word("囁く", "ささやく", "susurrar", "jlpt_n2")
	whispering["tags"] = bson.A{"common"}
	n.store("words", whispering)
	session := phone.connect()
	before := get[wordJSON](phone, "/api/japanese/words/"+id(whispering))

	callTool[map[string]any](t, session, "japanese_update_word", map[string]any{
		"id": id(whispering), "register": map[string]any{"medium": 1, "formality": -2},
	})

	want := before
	want.Register = &registerJSON{Medium: 1, Formality: -2}
	if got := get[wordJSON](phone, "/api/japanese/words/"+id(whispering)); !reflect.DeepEqual(got, want) {
		t.Errorf("after rating, the Word = %+v,\nwant %+v", got, want)
	}

	callTool[map[string]any](t, session, "japanese_update_word", map[string]any{"id": id(whispering), "spanish": "susurrar (en voz baja)"})

	if got := get[wordJSON](phone, "/api/japanese/words/"+id(whispering)).Register; !reflect.DeepEqual(got, want.Register) {
		t.Errorf("after updating spanish, register = %+v, want %+v", got, want.Register)
	}

	callTool[map[string]any](t, session, "japanese_update_word", map[string]any{
		"id": id(whispering), "register": map[string]any{"medium": 0, "formality": 2},
	})

	if got := get[wordJSON](phone, "/api/japanese/words/"+id(whispering)).Register; !reflect.DeepEqual(got, &registerJSON{Medium: 0, Formality: 2}) {
		t.Errorf("after re-rating, register = %+v, want {0 2}", got)
	}
}

func TestARegisterThatIsntTwoStepsFromMinus2To2IsRefused(t *testing.T) {
	n, phone := signedInBrowser(t)
	n.store("groups", group("jlpt_n2", "JLPT N2", n2Picture))
	// Not whisper()'s Word, so japanese_add_word is refused for its register
	// alone, not as a duplicate.
	murmuring := word("呟く", "つぶやく", "murmurar", "jlpt_n2")
	n.store("words", murmuring)
	session := phone.connect()

	for name, register := range map[string]any{
		"no formality":       map[string]any{"medium": 1},
		"no medium":          map[string]any{"formality": 1},
		"a medium of 3":      map[string]any{"medium": 3, "formality": 0},
		"a formality of -3":  map[string]any{"medium": 0, "formality": -3},
		"null":               nil,
		"a step that's half": map[string]any{"medium": 0.5, "formality": 0},
	} {
		t.Run(name, func(t *testing.T) {
			// No Tool turns a rated Word back to Unrated, so null is refused too.
			toolFails(t, session, "japanese_update_word", map[string]any{"id": id(murmuring), "register": register})
			if register != nil {
				toolFails(t, session, "japanese_add_word", with(whisper(), "register", register))
			}
		})
	}
	if got := get[wordJSON](phone, "/api/japanese/words/"+id(murmuring)).Register; got != nil {
		t.Errorf("after only refused ratings, register = %+v, want null", got)
	}
	if found := callTool[wordsJSON](t, session, "japanese_get_word", map[string]any{"word": "囁く"}); len(found.Words) != 0 {
		t.Errorf("after only refused ratings, japanese_get_word 囁く = %+v, want no Word", found.Words)
	}
}

func TestTheRegistersFourWordTagsAreRefused(t *testing.T) {
	n, phone := signedInBrowser(t)
	n.store("groups", group("jlpt_n2", "JLPT N2", n2Picture))
	whispering := word("囁く", "ささやく", "susurrar", "jlpt_n2")
	n.store("words", whispering)
	session := phone.connect()

	for _, tag := range []string{"written", "spoken", "casual", "formal"} {
		tags := []string{"common", tag}
		if msg := toolError(t, session, "japanese_add_word", with(whisper(), "tags", tags)); !strings.Contains(msg, "register") {
			t.Errorf("japanese_add_word with Word Tag %s says %q, want it to point at the register", tag, msg)
		}
		if msg := toolError(t, session, "japanese_update_word", map[string]any{"id": id(whispering), "tags": tags}); !strings.Contains(msg, "register") {
			t.Errorf("japanese_update_word with Word Tag %s says %q, want it to point at the register", tag, msg)
		}
	}
	// The tags that say more than a step stay Word Tags.
	callTool[map[string]any](t, session, "japanese_update_word", map[string]any{"id": id(whispering), "tags": []string{"literary", "slang", "honorific"}})
}

func TestNuanceTagsKeepTheRegistersFourTags(t *testing.T) {
	n, phone := signedInBrowser(t)
	n.store("groups", group("jlpt_n2", "JLPT N2", n2Picture))
	whispering, murmuring := word("囁く", "ささやく", "susurrar", "jlpt_n2"), word("呟く", "つぶやく", "murmurar", "jlpt_n2")
	n.store("words", whispering, murmuring)
	session := phone.connect()

	callTool[map[string]any](t, session, "japanese_add_word_link", map[string]any{
		"from": id(whispering), "to": id(murmuring), "kind": "related", "nuanceTags": []string{"written", "formal"},
	})

	if got := wordLinksOf(phone, id(murmuring)); len(got) != 1 || !equalStrings(got[0].NuanceTags, []string{"spoken", "casual"}) {
		t.Errorf("the way back = %+v, want Nuance Tags spoken and casual", got)
	}
}

func TestRatingAWordRemovesTheWordTagsItsRegisterReplaced(t *testing.T) {
	n, phone := signedInBrowser(t)
	n.store("groups", group("jlpt_n2", "JLPT N2", n2Picture))
	// Stored before the Register, as some Words still are.
	extremely := word("甚だ", "はなはだ", "sumamente", "jlpt_n2")
	extremely["tags"] = bson.A{"common", "written", "literary", "formal"}
	n.store("words", extremely)
	session := phone.connect()

	callTool[map[string]any](t, session, "japanese_update_word", map[string]any{
		"id": id(extremely), "register": map[string]any{"medium": 2, "formality": 2},
	})

	if got := get[wordJSON](phone, "/api/japanese/words/"+id(extremely)).Tags; !equalStrings(got, []string{"common", "literary"}) {
		t.Errorf("Word Tags after rating = %v, want [common literary]", got)
	}
}

func TestACardShowsTheRegisterEverywhereButTheRecognitionFront(t *testing.T) {
	n, phone := reviewing(t)
	rated := word("甚だ", "はなはだ", "sumamente", "jlpt_n1")
	rated["register"] = bson.M{"medium": 2, "formality": 1}
	unrated := word("一層", "いっそう", "aún más", "jlpt_n2")
	n.store("words", rated, unrated)
	want := &registerJSON{Medium: 2, Formality: 1}

	recognition := allCards(phone, "recognition")
	production := allCards(phone, "production")

	sides := map[string]*cardSideJSON{
		"the Recognition back": &recognition[id(rated)].Back,
		"the Production front": &production[id(rated)].Front,
		"the Production back":  &production[id(rated)].Back,
	}
	for name, side := range sides {
		if !reflect.DeepEqual(side.Register, want) {
			t.Errorf("%s: register = %+v, want %+v", name, side.Register, want)
		}
	}
	// The Recognition front is the Word alone.
	if got := recognition[id(rated)].Front.Register; got != nil {
		t.Errorf("the Recognition front: register = %+v, want null", got)
	}
	for deck, card := range map[string]*cardJSON{"recognition": recognition[id(unrated)], "production": production[id(unrated)]} {
		if card.Front.Register != nil || card.Back.Register != nil {
			t.Errorf("an Unrated Word's %s Card: registers %+v and %+v, want null and null", deck, card.Front.Register, card.Back.Register)
		}
	}
}
