package model

// HomeCardJSON is the Japanese Home Card: how each Deck stands this Review Day.
type HomeCardJSON struct {
	ReviewDay string                    `json:"reviewDay"`
	Decks     map[Deck]HomeCardDeckJSON `json:"decks"`
}

// HomeCardDeckJSON is one Deck on the Home Card, counted as its next Card's
// DeckJSON counts it.
type HomeCardDeckJSON struct {
	Due      int `json:"due"`
	NewLeft  int `json:"newLeft"`
	Reviewed int `json:"reviewed"`
}
