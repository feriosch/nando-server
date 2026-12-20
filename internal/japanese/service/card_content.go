package service

import (
	"regexp"
	"slices"
	"strings"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/japanese/model"
)

// What a Word's Cards show, as the Owner's Benkyo cards in Anki showed it (ADR 0018).

// flagTags are in the order a Card shows them, whatever the stored one.
var flagTags = []string{"common", "jlpt_n1", "expression", "onomatopoeic", "transitive", "intransitive"}

// shownSpelling is in kana, with no reading, for a Word usually written in kana.
func shownSpelling(word model.CardWord) (spelling, reading string) {
	if slices.Contains(word.Tags, "usually_kana") && word.Hiragana != "" {
		return word.Hiragana, ""
	}
	return word.Word, word.Hiragana
}

var partOfSpeechLabels = map[string]string{
	"noun":     "名",
	"suru":     "する",
	"no_adj":   "の形",
	"na_adj":   "な形",
	"i_adj":    "い形",
	"adv":      "副",
	"verb":     "動",
	"adj_noun": "名形",
	"adv_noun": "副名",
	"counter":  "回",
}

var formSuffixes = map[model.Form]string{model.PlainForm: "", model.ToForm: "と", model.TekiForm: "的"}

// typeLabel is such as "名、する". It leaves out unknown parts of speech and those with no form.
func typeLabel(partsOfSpeech []model.PartOfSpeech) string {
	var labels []string
	for _, partOfSpeech := range partsOfSpeech {
		label, known := partOfSpeechLabels[partOfSpeech.Key]
		suffix, hasForm := formSuffixes[partOfSpeech.Form]
		if known && hasForm {
			labels = append(labels, label+suffix)
		}
	}
	return strings.Join(labels, "、")
}

// pythonSpace is the Unicode whitespace Python's \s matches, which Go's misses.
const pythonSpace = `\t\n\v\f\r \x{1c}-\x{1f}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

var (
	// legacyWordLinkText is how benkyo wrote Word Links into notes before storing them, such as "rel: なおさら;".
	// They are removed in this order, as benkyo did.
	legacyWordLinkText = []*regexp.Regexp{
		regexp.MustCompile(`(?i)rel:[` + pythonSpace + `]*[^;]+(?:;|$)`),
		regexp.MustCompile(`(?i)sinonimo:[` + pythonSpace + `]*[^;]+(?:;|$)`),
		regexp.MustCompile(`(?i)antonimo:[` + pythonSpace + `]*[^;]+(?:;|$)`),
	}
	notesEdges = regexp.MustCompile(`^[;,` + pythonSpace + `]+|[;,` + pythonSpace + `]+$`)
)

// cleanNotes takes out legacy Word Link text, which the Related entries now show.
func cleanNotes(notes string) string {
	for _, text := range legacyWordLinkText {
		notes = text.ReplaceAllString(notes, "")
	}
	return notesEdges.ReplaceAllString(notes, "")
}

const maskChar = "■"

func maskSharedKanji(word, target string) string {
	var masked strings.Builder
	for _, r := range word {
		if isKanji(r) && strings.ContainsRune(target, r) {
			masked.WriteString(maskChar)
		} else {
			masked.WriteRune(r)
		}
	}
	return masked.String()
}

// isKanji counts as benkyo did: the unified block and extensions A and B.
func isKanji(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF) || (r >= 0x20000 && r <= 0x2A6DF)
}

type relatedEntry struct {
	item model.CardRelated
	// word is the other Word's spelling or the Hint's text.
	word  string
	level string
}

// relatedEntries leave out a Word Link to a Word no longer stored, or with neither spelling nor reading.
func relatedEntries(related []model.CardRelated) []relatedEntry {
	var entries []relatedEntry
	for _, item := range related {
		word, level := item.Text, ""
		if other, ok := item.Other.Get(); ok {
			word, level = other.Spelling, other.JLPTLevel()
		}
		if word == "" {
			continue
		}
		entries = append(entries, relatedEntry{item: item, word: word, level: level})
	}
	return entries
}

// cardSides: the Recognition front shows the Word, the Production front its meaning with the Kanji the Related
// entries share with it masked, and both backs everything.
func cardSides(word model.CardWord, deck model.Deck) (front, back model.CardSideJSON) {
	spelling, reading := shownSpelling(word)
	flags, usage := []string{}, []string{}
	for _, tag := range flagTags {
		if slices.Contains(word.Tags, tag) {
			flags = append(flags, tag)
		}
	}
	for _, tag := range word.Tags {
		if !slices.Contains(flagTags, tag) && tag != "usually_kana" {
			usage = append(usage, tag)
		}
	}
	entries := relatedEntries(word.Related)
	back = model.CardSideJSON{
		Word: mo.EmptyableToOption(spelling), Reading: mo.EmptyableToOption(reading),
		Definition: mo.EmptyableToOption(word.Spanish), Type: mo.EmptyableToOption(typeLabel(word.PartsOfSpeech)),
		Flags: flags, Usage: usage,
		Sentence: mo.EmptyableToOption(word.Sentence), Translation: mo.EmptyableToOption(word.Translation),
		Notes: mo.EmptyableToOption(cleanNotes(word.Notes)), Related: relatedJSON(entries, "", true),
		Level: mo.EmptyableToOption(word.JLPTLevel()), Register: model.ToRegisterJSON(word.Register),
	}
	if deck == model.Recognition {
		return model.CardSideJSON{Word: back.Word, Flags: []string{}, Usage: []string{}, Related: []model.RelatedJSON{}}, back
	}
	return model.CardSideJSON{
		Definition: back.Definition, Type: back.Type, Flags: flags, Usage: usage, Notes: back.Notes,
		Related: relatedJSON(entries, spelling, false), Register: back.Register,
	}, back
}

// relatedJSON masks the Kanji the entries share with mask, unless it is "".
func relatedJSON(entries []relatedEntry, mask string, withNotes bool) []model.RelatedJSON {
	list := []model.RelatedJSON{}
	for _, entry := range entries {
		word := entry.word
		if mask != "" {
			word = maskSharedKanji(word, mask)
		}
		var note mo.Option[string]
		if withNotes {
			note = mo.EmptyableToOption(entry.item.Note)
		}
		nuanceTags := entry.item.NuanceTags
		if nuanceTags == nil {
			nuanceTags = []string{}
		}
		list = append(list, model.RelatedJSON{
			Kind: entry.item.Kind, Word: word, Level: mo.EmptyableToOption(entry.level), NuanceTags: nuanceTags, Note: note,
		})
	}
	return list
}
