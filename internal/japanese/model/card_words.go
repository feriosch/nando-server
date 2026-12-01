package model

import (
	"maps"
	"slices"
)

// CardWord is a Word as its Cards show it, read as benkyo's JLPT deck export
// read it (ADR 0018). It is its own shape, not a Word: the Cards depend on
// details of how benkyo stored Words that nothing else shows.
type CardWord struct {
	ID string
	// Word is the kanji spelling, or the kana if there's none.
	Word string
	// Hiragana is the reading; "" when Word is already kana.
	Hiragana string
	Spanish  string
	// Group is the key of its Group, such as "jlpt_n2".
	Group string
	// PartsOfSpeech are in their stored order, which is the order a Card
	// lists them in.
	PartsOfSpeech []PartOfSpeech
	// Tags are its Word Tags, snake_case, in stored order.
	Tags []string
	// Register is nil while the Word is Unrated.
	Register *Register
	// Notes is "" when there are none.
	Notes string
	// Sentence and Translation are the first stored sentence and the first
	// stored translation among its example sentences, as benkyo took them, or "".
	Sentence    string
	Translation string
	// Related are its sides of its Word Links and its Hints, together in the
	// order they are stored.
	Related []CardRelated
}

// PartOfSpeech is one of a Word's parts of speech as benkyo stored it.
type PartOfSpeech struct {
	// Key is "noun", "suru", "no_adj", "na_adj", "i_adj", "adv", "verb",
	// "adj_noun", "adv_noun" or "counter", or anything else benkyo stored.
	Key  string
	Form Form
}

// Form is which form of a part of speech a Word has.
type Form int

// The forms benkyo stored. Any other stored value is no form at all.
const (
	NoForm    Form = 0
	PlainForm Form = 1
	// ToForm is the part of speech with と, such as 副と.
	ToForm Form = 4
	// TekiForm is the part of speech with 的, such as な形的.
	TekiForm Form = 5
)

// CardRelated is one of a Word's sides of its Word Links, or one of its
// Hints, as benkyo stored them. benkyo stored a Hint with a kind and Nuance
// Tags like a Word Link's, and the Cards show them.
type CardRelated struct {
	// Other is the other Word of a Word Link, or nil for a Hint or for a Word
	// Link to a Word that is no longer stored.
	Other *CardOtherWord
	// Text is a Hint's text, or "".
	Text string
	// Kind is "synonym", "antonym" or "related" as stored, and "related" when
	// none is stored.
	Kind string
	// Note is "" when there's none.
	Note       string
	NuanceTags []string
}

// CardOtherWord is the other Word of a Word Link, as a Card shows it.
type CardOtherWord struct {
	// Spelling is its kanji spelling, or its kana if it has none, as stored:
	// never turned to kana for the usually_kana Word Tag.
	Spelling string
	Group    string
	Tags     []string
}

// jlptLevels are the JLPT Groups' keys and the level each is for.
var jlptLevels = map[string]string{"jlpt_n3": "N3", "jlpt_n2": "N2", "jlpt_n1": "N1"}

// StudiedForJLPT reports whether a Word in group with tags is studied for
// the JLPT, and so has Cards: in a JLPT Group, or with the jlpt_n1 Word Tag.
// It is the same rule as the words repository's studiedFilter and
// GetManyUnrated's _studied; change all three.
func StudiedForJLPT(group string, tags []string) bool {
	_, jlpt := jlptLevels[group]
	return jlpt || slices.Contains(tags, "jlpt_n1")
}

// JLPTGroups are the keys of the JLPT Groups.
func JLPTGroups() []string {
	return slices.Sorted(maps.Keys(jlptLevels))
}

// JLPTLevel is the JLPT level the Word is studied for, such as "N2", or "".
func (w CardWord) JLPTLevel() string {
	return jlptLevel(w.Group, w.Tags)
}

// JLPTLevel is the JLPT level the Word is studied for, such as "N2", or "".
func (w CardOtherWord) JLPTLevel() string {
	return jlptLevel(w.Group, w.Tags)
}

// jlptLevel is the JLPT level a Word in group with tags is studied for: its
// JLPT Group's, or N1 for a Word with the jlpt_n1 Word Tag in another Group,
// as an N1 Word found while doing something else is filed. "" for none.
func jlptLevel(group string, tags []string) string {
	if level, ok := jlptLevels[group]; ok {
		return level
	}
	if slices.Contains(tags, "jlpt_n1") {
		return "N1"
	}
	return ""
}
