package model

import (
	"maps"
	"slices"

	"github.com/samber/mo"
)

// CardWord is a Word as its Cards show it, read as benkyo's JLPT deck export read it (ADR 0018).
type CardWord struct {
	ID string
	// Word is the kanji spelling, or the kana if there's none.
	Word string
	// Hiragana is "" when Word is already kana.
	Hiragana string
	Spanish  string
	Group    string
	// PartsOfSpeech are in the order a Card lists them.
	PartsOfSpeech []PartOfSpeech
	Tags          []string
	// Register is None while the Word is Unrated.
	Register mo.Option[Register]
	Notes    string
	// Sentence and Translation are the first stored of each, or "".
	Sentence    string
	Translation string
	// Related are its sides of its Word Links and its Hints, in stored order.
	Related []CardRelated
}

// PartOfSpeech is one of a Word's parts of speech as benkyo stored it.
type PartOfSpeech struct {
	// Key is such as "noun", "suru" or "na_adj", or anything else benkyo stored.
	Key  string
	Form Form
}

type Form int

// The forms benkyo stored. Any other stored value is no form at all.
const (
	NoForm    Form = 0
	PlainForm Form = 1
	// ToForm is with と, such as 副と.
	ToForm Form = 4
	// TekiForm is with 的, such as な形的.
	TekiForm Form = 5
)

// CardRelated is a side of a Word Link, or a Hint, which benkyo stored with a kind and Nuance Tags too.
type CardRelated struct {
	// Other is None for a Hint, and for a Word Link to a Word no longer stored.
	Other mo.Option[CardOtherWord]
	// Text is a Hint's text, or "".
	Text string
	// Kind is "synonym", "antonym" or "related", which is also the default.
	Kind       string
	Note       string
	NuanceTags []string
}

// CardOtherWord is the other Word of a Word Link, as a Card shows it.
type CardOtherWord struct {
	// Spelling is as stored, never turned to kana for usually_kana.
	Spelling string
	Group    string
	Tags     []string
}

var jlptLevels = map[string]string{"jlpt_n3": "N3", "jlpt_n2": "N2", "jlpt_n1": "N1"}

// StudiedForJLPT is whether a Word has Cards. The words repository's studiedFilter and GetManyUnrated's _studied
// repeat this rule: change all three.
func StudiedForJLPT(group string, tags []string) bool {
	_, jlpt := jlptLevels[group]
	return jlpt || slices.Contains(tags, "jlpt_n1")
}

func JLPTGroups() []string {
	return slices.Sorted(maps.Keys(jlptLevels))
}

// JLPTLevel is such as "N2", or "".
func (w CardWord) JLPTLevel() string {
	return jlptLevel(w.Group, w.Tags)
}

// JLPTLevel is such as "N2", or "".
func (w CardOtherWord) JLPTLevel() string {
	return jlptLevel(w.Group, w.Tags)
}

// jlptLevel is N1 for a Word with the jlpt_n1 Word Tag in another Group, as an N1 Word found while doing something
// else is filed.
func jlptLevel(group string, tags []string) string {
	if level, ok := jlptLevels[group]; ok {
		return level
	}
	if slices.Contains(tags, "jlpt_n1") {
		return "N1"
	}
	return ""
}
