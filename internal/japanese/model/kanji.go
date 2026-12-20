package model

import (
	"context"

	"github.com/samber/mo"
)

// Kanji is one character the Owner studies.
type Kanji struct {
	ID    string
	Kanji string
	// Spanish is its meaning, and its Heisig keyword.
	Spanish string
	// On and Kun are "" when not stored.
	On  string
	Kun string
	// V1 and V2 are its numbers in Heisig's Remembering the Kanji volumes 1 and 2; V2 is 0 if it isn't in volume 2.
	V1    int
	V2    int
	Story string
	// Components are their keywords: a Kanji's Spanish, or an irregular shape's name.
	Components []string
}

type KanjiRepository interface {
	// GetManyBySearch returns up to limit Kanji that match q, best first, with only ID, Kanji and Spanish.
	GetManyBySearch(ctx context.Context, q string, limit int) mo.Result[[]Kanji]
	// GetManyBySpelling returns each stored Kanji in spelling once, in order, with ID, Kanji, Spanish and V1.
	GetManyBySpelling(ctx context.Context, spelling string) mo.Result[[]Kanji]
	GetOneByID(ctx context.Context, id string) mo.Result[Kanji]
	GetOneByCharacter(ctx context.Context, character string) mo.Result[Kanji]
	// GetManyByKeywords returns them in no particular order, filled in as by GetManyBySearch.
	GetManyByKeywords(ctx context.Context, keywords []string) mo.Result[[]Kanji]
}

type KanjiRowJSON struct {
	ID      string `json:"id"`
	Kanji   string `json:"kanji"`
	Spanish string `json:"spanish"`
}

// CandidateKanjiJSON is a stored Kanji that one of a Drawing's Candidates turned out to be.
type CandidateKanjiJSON struct {
	ID      string `json:"id"`
	Kanji   string `json:"kanji"`
	Spanish string `json:"spanish"`
	V1      int    `json:"v1"`
}

// KanjiJSON is a Kanji as its page and japanese_get_kanji show it.
type KanjiJSON struct {
	ID      string `json:"id"`
	Kanji   string `json:"kanji"`
	Spanish string `json:"spanish"`
	// Pointers, as a mo.Option would write "&" as & in a Tool's answer.
	On         *string         `json:"on"`
	Kun        *string         `json:"kun"`
	V1         int             `json:"v1"`
	V2         mo.Option[int]  `json:"v2"`
	Story      *string         `json:"story"`
	Components []ComponentJSON `json:"components"`
	Words      []WordRowJSON   `json:"words"`
}

// ComponentJSON is a Component's keyword, and the Kanji it is.
type ComponentJSON struct {
	Name string `json:"name"`
	// Kanji is null for an irregular shape. A pointer, as a mo.Option would write "&" as & in a Tool's answer.
	Kanji *KanjiRowJSON `json:"kanji"`
}

// JoyoJSON is what japanese_check_joyo answers: each Kanji in a text, once, in order.
type JoyoJSON struct {
	Kanji []KanjiJoyoJSON `json:"kanji"`
}

// KanjiJoyoJSON is whether a Kanji is stored, and whether kanjiapi.dev grades it jōyō.
type KanjiJoyoJSON struct {
	Kanji  string `json:"kanji"`
	Stored bool   `json:"stored"`
	// Joyo is null when kanjiapi.dev couldn't tell, as when it rate-limits: never false then.
	Joyo  mo.Option[bool] `json:"joyo"`
	Grade mo.Option[int]  `json:"grade"`
}

// KanjiLookupJSON is what kanjiapi.dev and jisho.org say about a kanji the Owner hasn't stored.
type KanjiLookupJSON struct {
	Kanji    string           `json:"kanji"`
	Meanings []string         `json:"meanings"`
	On       []string         `json:"on"`
	Kun      []string         `json:"kun"`
	Strokes  int              `json:"strokes"`
	Grade    mo.Option[int]   `json:"grade"`
	Joyo     bool             `json:"joyo"`
	JLPT     mo.Option[int]   `json:"jlpt"`
	Words    []LookupWordJSON `json:"words"`
}

// LookupWordJSON is a common word with the kanji, from jisho.org: its first reading and first sense.
type LookupWordJSON struct {
	Word     string   `json:"word"`
	Reading  string   `json:"reading"`
	Meanings []string `json:"meanings"`
}

// StoredKanjiJSON is what a Kanji Lookup answers (409) for a kanji the Owner has stored, to open instead.
type StoredKanjiJSON struct {
	ID string `json:"id"`
}
