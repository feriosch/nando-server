package model

import (
	"context"
	"errors"
)

// ErrWordExists means a Word with the same spelling and reading is already
// stored.
var ErrWordExists = errors.New("a Word with this spelling and reading is already stored")

// Word is a Japanese word or Expression the Owner is learning.
type Word struct {
	ID string
	// Word is the kanji spelling, or the kana if there's none.
	Word string
	// Hiragana is the reading; "" when Word is already kana.
	Hiragana string
	// Spanish is the meaning, in Spanish.
	Spanish string
	// Group is the key of the Group the Word is filed in, such as "jlpt_n2".
	Group string
	// Type is the Word's parts of speech as benkyo stored them, such as
	// {"noun": 1, "suru": 1}.
	Type map[string]int
	// Tags are its Word Tags, snake_case.
	Tags []string
	// Register is nil while the Word is Unrated.
	Register *Register
	// Notes is "" when there are none.
	Notes     string
	Sentences []Sentence
	// WordLinks are its sides of its Word Links.
	WordLinks []WordLink
	Hints     []Hint
}

// Register is where a Word sits on two scales, each rated by Claude in 5
// steps from −2 to +2 with 0 neutral (ADR 0021).
type Register struct {
	// Medium is from −2 very spoken to +2 very written.
	Medium int
	// Formality is from −2 very casual to +2 very formal.
	Formality int
}

// WordLink is a Word's side of a Word Link to another Word.
type WordLink struct {
	// WordID is the other Word's ID.
	WordID string
	// Kind is "synonym", "antonym" or "related".
	Kind string
	// Note is about the other Word; "" when there's none.
	Note string
	// NuanceTags say how the other Word differs from this one, snake_case.
	NuanceTags []string
}

// Hint is a one-way, text-only pointer from a Word to an everyday word that
// isn't stored as a Word.
type Hint struct {
	Text string
	// Note is "" when there's none.
	Note string
}

// WordField is a field of the Words that a search can look in alone.
type WordField string

const (
	// SpellingField is a Word's spelling: searching it finds Words sharing a Kanji.
	SpellingField WordField = "spelling"
	// SpanishField is a Word's Spanish meaning.
	SpanishField WordField = "spanish"
)

// WordChanges are the fields of a Word to change; a nil one is left as it
// is. An empty Hiragana or Notes removes it.
type WordChanges struct {
	Word     *string
	Hiragana *string
	Spanish  *string
	Type     map[string]int
	Tags     *[]string
	// Register rates the Word; a Word is never made Unrated again.
	Register *Register
	// RemoveTags are Word Tags to take out of those stored, unless Tags
	// replaces them all.
	RemoveTags []string
	Notes      *string
	Sentences  *[]Sentence
}

// WordLinkChanges are the fields of one side of a Word Link to change; a nil
// one is left as it is.
type WordLinkChanges struct {
	Kind       *string
	Note       *string
	NuanceTags *[]string
}

// TagCount is a tag and how many times it is used.
type TagCount struct {
	Tag   string
	Count int
}

// Sentence is an example sentence using a Word, with its Spanish translation.
type Sentence struct {
	Sentence    string
	Translation string
}

// WordsRepository reads the words collection.
type WordsRepository interface {
	// GetManyBySearch returns up to limit Words that match q, best first: exact
	// matches, then shorter ones, then longer ones. Only what a search result
	// shows is filled in: ID, Word, Hiragana, Spanish and Group.
	GetManyBySearch(ctx context.Context, q string, limit int) ([]Word, error)
	// GetManyBySearchIn is GetManyBySearch over one field of the Words only.
	GetManyBySearchIn(ctx context.Context, q string, field WordField, limit int) ([]Word, error)
	// GetOneByID returns the Word with this ID, or Core's utils.ErrNotFound.
	GetOneByID(ctx context.Context, id string) (Word, error)
	// Insert stores a new Word, with no Word Links or Hints yet, and returns
	// its ID. It returns ErrWordExists if a Word with the same spelling and
	// reading is stored, checked by a unique index so that it holds when
	// several chats add at once.
	Insert(ctx context.Context, word Word) (string, error)
	// Update changes only the fields set in changes of the Word with id, or
	// returns Core's utils.ErrNotFound. It returns ErrWordExists if the new
	// spelling and reading are another Word's.
	Update(ctx context.Context, id string, changes WordChanges) error
	// AddWordLinkSide adds side to the Word with id, unless that Word already
	// has a side of a Word Link to side's other Word, checked inside the
	// write. It reports whether it added it.
	AddWordLinkSide(ctx context.Context, id string, side WordLink) (bool, error)
	// UpdateWordLinkSide changes only the fields set in changes of the Word
	// with id's side of its Word Link to the Word with otherID, or returns
	// Core's utils.ErrNotFound if it has none.
	UpdateWordLinkSide(ctx context.Context, id, otherID string, changes WordLinkChanges) error
	// RemoveWordLinkSide removes the Word with id's side of its Word Link to
	// the Word with otherID, and reports whether it had one.
	RemoveWordLinkSide(ctx context.Context, id, otherID string) (bool, error)
	// AddHint adds hint to the Word with id, unless it has a Hint with the
	// same text, checked inside the write. It reports whether it added it.
	AddHint(ctx context.Context, id string, hint Hint) (bool, error)
	// RemoveHint removes the Word with id's Hint with text, and reports
	// whether it had one.
	RemoveHint(ctx context.Context, id, text string) (bool, error)
	// SetGroup files the Word with id in group, or returns Core's
	// utils.ErrNotFound.
	SetGroup(ctx context.Context, id, group string) error
	// RemoveWordLinksTo removes every other Word's side of a Word Link to the
	// Word with id.
	RemoveWordLinksTo(ctx context.Context, id string) error
	// RepointWordLinks makes every other Word's side of a Word Link to the
	// Word with fromID a side to the Word with toID, unless that Word already
	// has a side to it: then its side to fromID is removed. The Word with
	// toID loses its side to fromID, which would be a link to itself.
	RepointWordLinks(ctx context.Context, fromID, toID string) error
	// Delete deletes the Word with id, or returns Core's utils.ErrNotFound.
	Delete(ctx context.Context, id string) error
	// GetManyBySpellingOrReading returns every Word spelled text or read as
	// text, oldest first, with all its fields.
	GetManyBySpellingOrReading(ctx context.Context, text string) ([]Word, error)
	// GetManyByIDs returns the Words with these IDs that are stored, in no
	// particular order, filled in as by GetManyBySearch.
	GetManyByIDs(ctx context.Context, ids []string) ([]Word, error)
	// GetManyUnrated returns up to limit Unrated Words, those with Cards
	// first, then the rest, each oldest first.
	GetManyUnrated(ctx context.Context, limit int) ([]Word, error)
	// CountUnrated counts the Unrated Words.
	CountUnrated(ctx context.Context) (int, error)
	// SetRegisters rates the Words, by id, and takes removeTags out of each
	// one's Word Tags, and returns how many it rated: fewer than given when
	// one was deleted meanwhile. It returns Core's utils.ErrNotFound, rating
	// none, if any id isn't a stored Word's when it starts.
	SetRegisters(ctx context.Context, registers map[string]Register, removeTags []string) (int, error)
	// GetManyByKanji returns up to limit Words whose spelling contains
	// kanji (a Kanji's character), shorter ones first, filled in as by GetManyBySearch.
	GetManyByKanji(ctx context.Context, kanji string, limit int) ([]Word, error)
	// CountTags returns each Word Tag and each Nuance Tag in use, with how many
	// times, most used first, then alphabetically. Nuance Tags are counted on
	// Word Links only.
	CountTags(ctx context.Context) (wordTags, nuanceTags []TagCount, err error)
	// GetIDsWithCards returns the IDs of every Word studied for the JLPT,
	// the Words that have Cards.
	GetIDsWithCards(ctx context.Context) ([]string, error)
	// GetOneWithCards returns the Word with id as its Cards show it, or
	// Core's utils.ErrNotFound if no Word studied for the JLPT has it.
	GetOneWithCards(ctx context.Context, id string) (CardWord, error)
}

// The JSON shapes below are what the API answers with.

// WordRowJSON is a Word as a list shows it: a search result, or a Word
// spelled with a Kanji.
type WordRowJSON struct {
	ID       string  `json:"id"`
	Word     string  `json:"word"`
	Hiragana *string `json:"hiragana"`
	Spanish  string  `json:"spanish"`
	Group    string  `json:"group"`
}

// UnratedJSON is what japanese_list_unrated_words answers: a batch of
// Unrated Words, and how many are Unrated in all, the batch included.
type UnratedJSON struct {
	Words     []UnratedWordJSON `json:"words"`
	Remaining int               `json:"remaining"`
}

// UnratedWordJSON is an Unrated Word with what rating its Register needs.
type UnratedWordJSON struct {
	ID       string   `json:"id"`
	Word     string   `json:"word"`
	Hiragana *string  `json:"hiragana"`
	Spanish  string   `json:"spanish"`
	Group    string   `json:"group"`
	Tags     []string `json:"tags"`
	Notes    *string  `json:"notes"`
	// Sentence is its first example sentence, or null.
	Sentence  *SentenceJSON     `json:"sentence"`
	WordLinks []UnratedLinkJSON `json:"wordLinks"`
}

// UnratedLinkJSON is an Unrated Word's side of a Word Link, with the other
// Word's Register.
type UnratedLinkJSON struct {
	Kind       string       `json:"kind"`
	Note       *string      `json:"note"`
	NuanceTags []string     `json:"nuanceTags"`
	Word       RatedRowJSON `json:"word"`
}

// RatedRowJSON is a Word as a row, with its Register (null while Unrated).
type RatedRowJSON struct {
	ID       string        `json:"id"`
	Word     string        `json:"word"`
	Spanish  string        `json:"spanish"`
	Register *RegisterJSON `json:"register"`
}

// RatedJSON is what japanese_rate_words answers: how many Words it rated,
// and how many are still Unrated.
type RatedJSON struct {
	Rated     int `json:"rated"`
	Remaining int `json:"remaining"`
}

// TagsJSON is the Word Tags and Nuance Tags in use, each with how many
// times, most used first.
type TagsJSON struct {
	WordTags   []TagCountJSON `json:"wordTags"`
	NuanceTags []TagCountJSON `json:"nuanceTags"`
}

// TagCountJSON is a tag and how many times it is used.
type TagCountJSON struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// WordLinkWrittenJSON is what japanese_add_word_link answers: which sides
// of the Word Link it wrote. A side is skipped when that Word already links
// to the other.
type WordLinkWrittenJSON struct {
	FromSideWritten bool `json:"fromSideWritten"`
	BackSideWritten bool `json:"backSideWritten"`
}

// WordLinkRemovedJSON is what japanese_remove_word_link answers: which sides
// of the Word Link it removed.
type WordLinkRemovedJSON struct {
	FromSideRemoved bool `json:"fromSideRemoved"`
	BackSideRemoved bool `json:"backSideRemoved"`
}

// HintWrittenJSON is what japanese_add_hint answers: whether it wrote the
// Hint, or the Word already had one with that text.
type HintWrittenJSON struct {
	Written bool `json:"written"`
}

// WordDeletedJSON is what japanese_delete_word answers: the deleted Word's id.
type WordDeletedJSON struct {
	Deleted string `json:"deleted"`
}

// WordBody is a Word's own fields as japanese_add_word and
// japanese_update_word are sent them.
type WordBody struct {
	Word      string         `json:"word"`
	Hiragana  string         `json:"hiragana"`
	Spanish   string         `json:"spanish"`
	Type      map[string]int `json:"type"`
	Group     string         `json:"group"`
	Tags      []string       `json:"tags"`
	Register  *RegisterJSON  `json:"register"`
	Notes     string         `json:"notes"`
	Sentences []SentenceJSON `json:"sentences"`
}

// WordsJSON is the Words a Tool found, such as every Word with a spelling
// or reading.
type WordsJSON struct {
	Words []WordJSON `json:"words"`
}

// WordJSON is a Word as its page shows it.
type WordJSON struct {
	ID       string         `json:"id"`
	Word     string         `json:"word"`
	Hiragana *string        `json:"hiragana"`
	Spanish  string         `json:"spanish"`
	Type     map[string]int `json:"type"`
	Group    GroupJSON      `json:"group"`
	Tags     []string       `json:"tags"`
	// Register is null while the Word is Unrated.
	Register  *RegisterJSON  `json:"register"`
	Notes     *string        `json:"notes"`
	Sentences []SentenceJSON `json:"sentences"`
	WordLinks []WordLinkJSON `json:"wordLinks"`
	Hints     []HintJSON     `json:"hints"`
	Kanji     []KanjiRowJSON `json:"kanji"`
	// Cards are its Cards, [] for a Word never studied for the JLPT.
	Cards []WordCardJSON `json:"cards"`
}

// RegisterJSON is a Word's Register as the Word page, its Cards and the
// Tools show and take it. A pointer field is one a Tool may leave out, to be
// refused.
type RegisterJSON struct {
	Medium    *int `json:"medium"`
	Formality *int `json:"formality"`
}

// ToRegisterJSON is register as JSON, or nil while Unrated.
func ToRegisterJSON(register *Register) *RegisterJSON {
	if register == nil {
		return nil
	}
	return &RegisterJSON{Medium: &register.Medium, Formality: &register.Formality}
}

// SentenceJSON is an example sentence as the Word page shows it.
type SentenceJSON struct {
	Sentence    string `json:"sentence"`
	Translation string `json:"translation"`
}

// WordLinkJSON is a Word's side of a Word Link as its page shows it, with
// the other Word as a row.
type WordLinkJSON struct {
	Kind       string      `json:"kind"`
	Note       *string     `json:"note"`
	NuanceTags []string    `json:"nuanceTags"`
	Word       WordRowJSON `json:"word"`
}

// HintJSON is a Hint as the Word page shows it.
type HintJSON struct {
	Text string  `json:"text"`
	Note *string `json:"note"`
}
