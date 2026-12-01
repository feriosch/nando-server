package service

import (
	"regexp"
	"slices"
	"strings"

	"github.com/feriosch/nando-server/internal/japanese/model"
)

// The rules for what a Word's Cards show (ADR 0018), as the Owner's Benkyo
// cards in Anki showed them: which spelling, the Type, the notes, the Related
// entries and the Kanji masked on a front.

// flagTags are the Word Tags a Card shows on their own, as its flags, in this
// order, whatever the stored one.
var flagTags = []string{"common", "jlpt_n1", "expression", "onomatopoeic", "transitive", "intransitive"}

// shownSpelling is the spelling and reading a Card shows: a Word usually
// written in kana is shown in kana, with no reading. A kana Word has no
// reading, so it is shown as spelled.
func shownSpelling(word model.CardWord) (spelling, reading string) {
	if slices.Contains(word.Tags, "usually_kana") && word.Hiragana != "" {
		return word.Hiragana, ""
	}
	return word.Word, word.Hiragana
}

// partOfSpeechLabels are how a Card writes each part of speech.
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

// formSuffixes follow a part of speech's label for each Form.
var formSuffixes = map[model.Form]string{model.PlainForm: "", model.ToForm: "と", model.TekiForm: "的"}

// typeLabel is a Card's Type: the Word's parts of speech in their stored
// order, joined by 、, each followed by と or 的 for those forms. Unknown parts
// of speech and parts of speech with no form are left out.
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

// pythonSpace is what Python's \s matches in a string: the Unicode
// whitespace, which Go's \s, ASCII only, misses.
const pythonSpace = `\t\n\v\f\r \x{1c}-\x{1f}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

var (
	// legacyWordLinkText is how benkyo wrote Word Links into notes before it
	// stored them: "rel: なおさら;", "sinonimo: 更に" or "antonimo: 少し". Each
	// is removed in turn, in this order, as benkyo did.
	legacyWordLinkText = []*regexp.Regexp{
		regexp.MustCompile(`(?i)rel:[` + pythonSpace + `]*[^;]+(?:;|$)`),
		regexp.MustCompile(`(?i)sinonimo:[` + pythonSpace + `]*[^;]+(?:;|$)`),
		regexp.MustCompile(`(?i)antonimo:[` + pythonSpace + `]*[^;]+(?:;|$)`),
	}
	// notesEdges are separators and spaces left at either end.
	notesEdges = regexp.MustCompile(`^[;,` + pythonSpace + `]+|[;,` + pythonSpace + `]+$`)
)

// cleanNotes is a Card's notes: notes without legacy Word Link text, which
// its Related entries now show, or the separators it leaves at either end.
func cleanNotes(notes string) string {
	for _, text := range legacyWordLinkText {
		notes = text.ReplaceAllString(notes, "")
	}
	return notesEdges.ReplaceAllString(notes, "")
}

// maskChar hides, on the front, a Kanji the other Word shares with this one.
const maskChar = "■"

// maskSharedKanji is word with each Kanji that is also in target replaced by
// maskChar.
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

// isKanji reports whether r is a CJK ideograph, as benkyo counted them: the
// unified block and extensions A and B.
func isKanji(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF) || (r >= 0x20000 && r <= 0x2A6DF)
}

// relatedEntry is one of a Word's Word Links or Hints, as a Related list
// shows it: the other Word's spelling or the Hint's text, and the other
// Word's JLPT level, or "".
type relatedEntry struct {
	item  model.CardRelated
	word  string
	level string
}

// relatedEntries are a Word's Word Links to stored Words and its Hints, in
// stored order. A Word Link to a Word no longer stored is left out, and so
// is one whose Word has neither spelling nor reading.
func relatedEntries(related []model.CardRelated) []relatedEntry {
	var entries []relatedEntry
	for _, item := range related {
		word, level := item.Text, ""
		if item.Other != nil {
			word, level = item.Other.Spelling, item.Other.JLPTLevel()
		}
		if word == "" {
			continue
		}
		entries = append(entries, relatedEntry{item: item, word: word, level: level})
	}
	return entries
}

// cardSides are what word's Card in deck shows on its front and its back.
// The Recognition front shows the Word; the Production front its meaning,
// Type, Word Tags, Register, notes and Related entries, with the Kanji they share with
// the Word masked and no notes. Both backs show everything, the Related
// entries whole, and the Word's JLPT level.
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
		Word: optional(spelling), Reading: optional(reading), Definition: optional(word.Spanish),
		Type: optional(typeLabel(word.PartsOfSpeech)), Flags: flags, Usage: usage,
		Sentence: optional(word.Sentence), Translation: optional(word.Translation),
		Notes: optional(cleanNotes(word.Notes)), Related: relatedJSON(entries, "", true),
		Level: optional(word.JLPTLevel()), Register: model.ToRegisterJSON(word.Register),
	}
	if deck == model.Recognition {
		return model.CardSideJSON{Word: back.Word, Flags: []string{}, Usage: []string{}, Related: []model.RelatedJSON{}}, back
	}
	return model.CardSideJSON{
		Definition: back.Definition, Type: back.Type, Flags: flags, Usage: usage, Notes: back.Notes,
		Related: relatedJSON(entries, spelling, false), Register: back.Register,
	}, back
}

// relatedJSON is entries as a Card shows them: with the Kanji they share with
// mask masked, unless mask is "", and with their notes if withNotes.
func relatedJSON(entries []relatedEntry, mask string, withNotes bool) []model.RelatedJSON {
	list := []model.RelatedJSON{}
	for _, entry := range entries {
		word := entry.word
		if mask != "" {
			word = maskSharedKanji(word, mask)
		}
		var note *string
		if withNotes {
			note = optional(entry.item.Note)
		}
		nuanceTags := entry.item.NuanceTags
		if nuanceTags == nil {
			nuanceTags = []string{}
		}
		list = append(list, model.RelatedJSON{
			Kind: entry.item.Kind, Word: word, Level: optional(entry.level), NuanceTags: nuanceTags, Note: note,
		})
	}
	return list
}

// optional is s, or nil for "".
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
