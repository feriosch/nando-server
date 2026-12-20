package model

import (
	"context"
	"errors"

	"github.com/samber/mo"
)

// ErrWordExists means a Word with the same spelling and reading is already stored.
var ErrWordExists = errors.New("a Word with this spelling and reading is already stored")

// Word is a Japanese word or Expression the Owner is learning.
type Word struct {
	ID string
	// Word is the kanji spelling, or the kana if there's none.
	Word string
	// Hiragana is "" when Word is already kana.
	Hiragana string
	Spanish  string
	Group    string
	// Type is its parts of speech as benkyo stored them, such as {"noun": 1, "suru": 1}.
	Type map[string]int
	Tags []string
	// Register is None while the Word is Unrated.
	Register  mo.Option[Register]
	Notes     string
	Sentences []Sentence
	WordLinks []WordLink
	Hints     []Hint
}

// Register is where a Word sits on two scales, each rated by Claude from −2 to +2 (ADR 0021).
type Register struct {
	// Medium is from −2 very spoken to +2 very written.
	Medium int
	// Formality is from −2 very casual to +2 very formal.
	Formality int
}

// WordLink is a Word's side of a Word Link to another Word.
type WordLink struct {
	WordID string
	// Kind is "synonym", "antonym" or "related".
	Kind string
	// Note is about the other Word.
	Note string
	// NuanceTags say how the other Word differs from this one.
	NuanceTags []string
}

// Hint is a one-way pointer to an everyday word that isn't stored as a Word.
type Hint struct {
	Text string
	Note string
}

// WordField is a field a search can look in alone.
type WordField string

const (
	// SpellingField finds Words sharing a Kanji.
	SpellingField WordField = "spelling"
	SpanishField  WordField = "spanish"
)

// WordChanges leave a None or nil field as it is. An empty Hiragana or Notes removes it.
type WordChanges struct {
	Word     mo.Option[string]
	Hiragana mo.Option[string]
	Spanish  mo.Option[string]
	Type     map[string]int
	Tags     mo.Option[[]string]
	// Register rates the Word; a Word is never made Unrated again.
	Register mo.Option[Register]
	// RemoveTags are taken out of the Word Tags stored, unless Tags replaces them all.
	RemoveTags []string
	Notes      mo.Option[string]
	Sentences  mo.Option[[]Sentence]
}

// WordLinkChanges leave a None field as it is.
type WordLinkChanges struct {
	Kind       mo.Option[string]
	Note       mo.Option[string]
	NuanceTags mo.Option[[]string]
}

type TagCount struct {
	Tag   string
	Count int
}

// TagCounts are most used first, then alphabetical. Nuance Tags are counted on Word Links only.
type TagCounts struct {
	WordTags   []TagCount
	NuanceTags []TagCount
}

type Sentence struct {
	Sentence    string
	Translation string
}

type WordsRepository interface {
	// GetManyBySearch returns up to limit Words that match q: exact matches, then shorter ones, then longer ones.
	// Only ID, Word, Hiragana, Spanish and Group are filled in.
	GetManyBySearch(ctx context.Context, q string, limit int) mo.Result[[]Word]
	GetManyBySearchIn(ctx context.Context, q string, field WordField, limit int) mo.Result[[]Word]
	GetOneByID(ctx context.Context, id string) mo.Result[Word]
	// Insert stores a Word with no Word Links or Hints yet. It returns ErrWordExists by a unique index, so that it
	// holds when several chats add at once.
	Insert(ctx context.Context, word Word) mo.Result[string]
	// Update returns ErrWordExists if the new spelling and reading are another Word's.
	Update(ctx context.Context, id string, changes WordChanges) mo.Result[bool]
	// AddWordLinkSide is whether it added side: not if the Word already has a side to side's other Word, checked
	// inside the write.
	AddWordLinkSide(ctx context.Context, id string, side WordLink) mo.Result[bool]
	// UpdateWordLinkSide returns Core's utils.ErrNotFound if the Word has no side to the Word with otherID.
	UpdateWordLinkSide(ctx context.Context, id, otherID string, changes WordLinkChanges) mo.Result[bool]
	// RemoveWordLinkSide is whether the Word had a side to the Word with otherID.
	RemoveWordLinkSide(ctx context.Context, id, otherID string) mo.Result[bool]
	// AddHint is whether it added hint: not if the Word has one with its text, checked inside the write.
	AddHint(ctx context.Context, id string, hint Hint) mo.Result[bool]
	// RemoveHint is whether the Word had a Hint with text.
	RemoveHint(ctx context.Context, id, text string) mo.Result[bool]
	SetGroup(ctx context.Context, id, group string) mo.Result[bool]
	// RemoveWordLinksTo removes every other Word's side of a Word Link to the Word with id.
	RemoveWordLinksTo(ctx context.Context, id string) mo.Result[bool]
	// RepointWordLinks makes every side of a Word Link to fromID a side to toID, or removes it if that Word already
	// has one. toID loses its side to fromID, which would link it to itself.
	RepointWordLinks(ctx context.Context, fromID, toID string) mo.Result[bool]
	Delete(ctx context.Context, id string) mo.Result[bool]
	// GetManyBySpellingOrReading returns every Word spelled or read as text, oldest first.
	GetManyBySpellingOrReading(ctx context.Context, text string) mo.Result[[]Word]
	// GetManyByIDs returns them in no particular order, filled in as by GetManyBySearch.
	GetManyByIDs(ctx context.Context, ids []string) mo.Result[[]Word]
	// GetManyUnrated returns up to limit, those with Cards first, then the rest, each oldest first.
	GetManyUnrated(ctx context.Context, limit int) mo.Result[[]Word]
	CountUnrated(ctx context.Context) mo.Result[int]
	// SetRegisters rates the Words by id and takes removeTags out of their Word Tags. It returns how many it rated,
	// fewer if one was deleted meanwhile, or Core's utils.ErrNotFound, rating none, if an id isn't stored.
	SetRegisters(ctx context.Context, registers map[string]Register, removeTags []string) mo.Result[int]
	// GetManyByKanji returns up to limit Words spelled with kanji, shorter first, filled in as by GetManyBySearch.
	GetManyByKanji(ctx context.Context, kanji string, limit int) mo.Result[[]Word]
	CountTags(ctx context.Context) mo.Result[TagCounts]
	// GetIDsWithCards returns the Words studied for the JLPT.
	GetIDsWithCards(ctx context.Context) mo.Result[[]string]
	// GetOneWithCards returns Core's utils.ErrNotFound if no Word studied for the JLPT has id.
	GetOneWithCards(ctx context.Context, id string) mo.Result[CardWord]
}

// WordRowJSON is a Word as a list shows it.
type WordRowJSON struct {
	ID   string `json:"id"`
	Word string `json:"word"`
	// A pointer, as a mo.Option would write "&" as & in a Tool's answer.
	Hiragana *string `json:"hiragana"`
	Spanish  string  `json:"spanish"`
	Group    string  `json:"group"`
}

// UnratedJSON is what japanese_list_unrated_words answers: a batch of Unrated Words, and how many are Unrated in all,
// the batch included.
type UnratedJSON struct {
	Words     []UnratedWordJSON `json:"words"`
	Remaining int               `json:"remaining"`
}

type UnratedWordJSON struct {
	ID   string `json:"id"`
	Word string `json:"word"`
	// Pointers, as a mo.Option would write "&" as & in a Tool's answer.
	Hiragana *string  `json:"hiragana"`
	Spanish  string   `json:"spanish"`
	Group    string   `json:"group"`
	Tags     []string `json:"tags"`
	Notes    *string  `json:"notes"`
	// Sentence is its first example sentence.
	Sentence  *SentenceJSON     `json:"sentence"`
	WordLinks []UnratedLinkJSON `json:"wordLinks"`
}

type UnratedLinkJSON struct {
	Kind string `json:"kind"`
	// A pointer, as a mo.Option would write "&" as & in a Tool's answer.
	Note       *string      `json:"note"`
	NuanceTags []string     `json:"nuanceTags"`
	Word       RatedRowJSON `json:"word"`
}

type RatedRowJSON struct {
	ID       string                  `json:"id"`
	Word     string                  `json:"word"`
	Spanish  string                  `json:"spanish"`
	Register mo.Option[RegisterJSON] `json:"register"`
}

// RatedJSON is what japanese_rate_words answers.
type RatedJSON struct {
	Rated     int `json:"rated"`
	Remaining int `json:"remaining"`
}

// TagsJSON is most used first.
type TagsJSON struct {
	WordTags   []TagCountJSON `json:"wordTags"`
	NuanceTags []TagCountJSON `json:"nuanceTags"`
}

type TagCountJSON struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// WordLinkWrittenJSON is what japanese_add_word_link answers. A side is skipped when that Word already links to the
// other.
type WordLinkWrittenJSON struct {
	FromSideWritten bool `json:"fromSideWritten"`
	BackSideWritten bool `json:"backSideWritten"`
}

// WordLinkRemovedJSON is what japanese_remove_word_link answers.
type WordLinkRemovedJSON struct {
	FromSideRemoved bool `json:"fromSideRemoved"`
	BackSideRemoved bool `json:"backSideRemoved"`
}

// HintWrittenJSON is what japanese_add_hint answers: false if the Word already had one with that text.
type HintWrittenJSON struct {
	Written bool `json:"written"`
}

// WordDeletedJSON is what japanese_delete_word answers.
type WordDeletedJSON struct {
	Deleted string `json:"deleted"`
}

// WordBody is what japanese_add_word and japanese_update_word are sent.
type WordBody struct {
	Word      string                  `json:"word"`
	Hiragana  string                  `json:"hiragana"`
	Spanish   string                  `json:"spanish"`
	Type      map[string]int          `json:"type"`
	Group     string                  `json:"group"`
	Tags      []string                `json:"tags"`
	Register  mo.Option[RegisterJSON] `json:"register"`
	Notes     string                  `json:"notes"`
	Sentences []SentenceJSON          `json:"sentences"`
}

type WordsJSON struct {
	Words []WordJSON `json:"words"`
}

// WordJSON is a Word as its page and japanese_get_word show it.
type WordJSON struct {
	ID   string `json:"id"`
	Word string `json:"word"`
	// Pointers, as a mo.Option would write "&" as & in a Tool's answer.
	Hiragana *string        `json:"hiragana"`
	Spanish  string         `json:"spanish"`
	Type     map[string]int `json:"type"`
	Group    GroupJSON      `json:"group"`
	Tags     []string       `json:"tags"`
	// Register is null while the Word is Unrated.
	Register  mo.Option[RegisterJSON] `json:"register"`
	Notes     *string                 `json:"notes"`
	Sentences []SentenceJSON          `json:"sentences"`
	WordLinks []WordLinkJSON          `json:"wordLinks"`
	Hints     []HintJSON              `json:"hints"`
	Kanji     []KanjiRowJSON          `json:"kanji"`
	// Cards are [] for a Word never studied for the JLPT.
	Cards []WordCardJSON `json:"cards"`
}

// RegisterJSON is a Register as shown and as the Tools take it: a Tool may leave either scale out, to be refused.
type RegisterJSON struct {
	Medium    mo.Option[int] `json:"medium"`
	Formality mo.Option[int] `json:"formality"`
}

func ToRegisterJSON(register mo.Option[Register]) mo.Option[RegisterJSON] {
	r, ok := register.Get()
	if !ok {
		return mo.None[RegisterJSON]()
	}
	return mo.Some(RegisterJSON{Medium: mo.Some(r.Medium), Formality: mo.Some(r.Formality)})
}

type SentenceJSON struct {
	Sentence    string `json:"sentence"`
	Translation string `json:"translation"`
}

// WordLinkJSON is a Word's side of a Word Link, with the other Word as a row.
type WordLinkJSON struct {
	Kind string `json:"kind"`
	// A pointer, as a mo.Option would write "&" as & in a Tool's answer.
	Note       *string     `json:"note"`
	NuanceTags []string    `json:"nuanceTags"`
	Word       WordRowJSON `json:"word"`
}

type HintJSON struct {
	Text string `json:"text"`
	// A pointer, as a mo.Option would write "&" as & in a Tool's answer.
	Note *string `json:"note"`
}
