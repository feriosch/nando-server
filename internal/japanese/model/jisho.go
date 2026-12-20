package model

// JishoJSON is what japanese_lookup_jisho answers: jisho.org's entries for a keyword, best match first, trimmed to
// what storing a Word needs.
type JishoJSON struct {
	Entries []JishoEntryJSON `json:"entries"`
}

type JishoEntryJSON struct {
	Slug     string `json:"slug"`
	IsCommon bool   `json:"isCommon"`
	// JLPT is such as ["jlpt-n2"].
	JLPT []string `json:"jlpt"`
	// Japanese is each spelling with its reading, the usual one first.
	Japanese []JishoJapaneseJSON `json:"japanese"`
	Senses   []JishoSenseJSON    `json:"senses"`
}

// JishoJapaneseJSON has Word "" when the entry has only kana.
type JishoJapaneseJSON struct {
	Word    string `json:"word"`
	Reading string `json:"reading"`
}

type JishoSenseJSON struct {
	English       []string `json:"english"`
	PartsOfSpeech []string `json:"partsOfSpeech"`
	// Tags are such as "Usually written using kana alone" or "Archaic".
	Tags     []string `json:"tags"`
	SeeAlso  []string `json:"seeAlso"`
	Antonyms []string `json:"antonyms"`
}
