# Japanese' model

The Module's types, the interfaces of its repositories (one per MongoDB collection) and its JSON shapes. The JSON tags are the API: see [API.md](../API.md) and the README's "JSON shapes are the API".

## Words

- **Word**: a word or Expression, spelled in kanji, or in kana if it has none. `Hiragana` is its reading, `""` when the spelling is already kana. `Type` is its parts of speech as benkyo stored them, such as `{"noun": 1, "suru": 1}`.
- **Group**: the one place a Word is filed, such as `jlpt_n2`.
- **Register** (ADR 0021): where a Word sits on two scales Claude rates in 5 steps, from −2 to +2 with 0 neutral. Medium goes from very spoken to very written, Formality from very casual to very formal. A Word with none is Unrated, and is never made Unrated again.
- **Word Link**: each Word keeps its own side. A side's note is about the other Word, and its Nuance Tags say how the other Word differs.
- **Hint**: a one-way, text-only pointer to an everyday word that isn't stored as a Word.

## Cards (ADR 0018)

- **Deck**: the direction a Card is reviewed in. Recognition shows the Word, and the Owner recalls its meaning. Production shows the meaning, and the Owner recalls the Word.
- **Card**: every Word studied for the JLPT has one in each Deck. A Word is studied for the JLPT when it is in a JLPT Group or has the `jlpt_n1` Word Tag. `StudiedForJLPT`, the words repository's `studiedFilter` and `GetManyUnrated`'s `_studied` each write this rule: change all three.
- A Card's schedule is its FSRS state. `FirstReviewDay` is the Review Day it was first reviewed on, which counts it against its Deck's new-card limit.
- **Leech**: a Card forgotten 8 times, then again at 12, 16 and so on. It stays one until Claude has improved its Word for it.
- **Review**: one grade. It keeps the Card as it was, so the last one can be undone. The Decks collection keeps which Review that is for each Deck.

### What a Card shows

`CardWord` is a Word read as benkyo's JLPT deck export read it. It is its own shape, not a Word, because the Cards depend on details of how benkyo stored Words that nothing else shows: the parts of speech in stored order and form (`と`, `的`), and the Hints, which benkyo stored with a kind and Nuance Tags like a Word Link's.

A Word's JLPT level is its JLPT Group's, or N1 for a Word with the `jlpt_n1` Word Tag in another Group, as an N1 Word found while doing something else is filed.

- The **Recognition front** is the Word alone.
- The **Production front** is its meaning, parts of speech, Word Tags, Register and notes, and its Word Links and Hints without their notes, with the Kanji they share with the Word masked.
- Both **backs** show everything, the Word Links and Hints whole, and the Word's JLPT level.

## Kanji

A Kanji's `Spanish` is its meaning and its Heisig keyword. `V1` and `V2` are its numbers in Remembering the Kanji's two volumes. Its Components are named by keyword: a Kanji's `Spanish`, or the name of an irregular shape from the `irregular_components` collection.

## Word Requests

The Owner asks Claude to **add** a word, or to **improve** a stored Word, from its page or from one of its Cards.

- **States**: pending until a Claude run claims it, working while claimed, then done or failed. It needs an answer while Claude waits for the Owner's. Pending, working and needs-answer are open.
- At most one open Word Request asks for the same text to add, or for the same Word to improve.
- An improve asked from Cards keeps the Decks the Owner found hard. Done clears the Leeches only among the Decks the last Claude run was shown.

## Settings

How many new Cards each Deck shows per Review Day, 0 to 50, and FSRS's desired retention: the chance of recalling a Card when it is due. Until the Owner saves theirs, 10 new Cards each, and 0.9.

## Optional values

What may be missing is a `mo.Option`, stored as explained in [Core's utils](../../core/utils/info.md#optional-values-in-mongodb). A missing text, such as a Word's notes, is stored as `""`.

Optional texts in a shape a Tool answers stay pointers: `WordJSON`, `WordRowJSON`, `UnratedWordJSON`, `KanjiJSON`, `WordRequestJSON` and those inside them. Core writes a Tool's answer without escaping `&`, `<` and `>`, so Claude reads a note as the Owner wrote it, but a `mo.Option` writes its own JSON and always escapes them. Shapes only routes answer, such as a Card's sides, use `mo.Option`: routes escape them either way.
