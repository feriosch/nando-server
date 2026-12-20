package model

type SearchJSON struct {
	Words []WordRowJSON  `json:"words"`
	Kanji []KanjiRowJSON `json:"kanji"`
}
