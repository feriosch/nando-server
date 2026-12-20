# Japanese's repositories

Each repository keeps one MongoDB collection behind an interface of [the Module's model](../model/info.md). `New…` creates the indexes the collection lacks, so a new one needs no migration. Most of the data came from benkyo, the Owner's earlier app, and is still stored as benkyo stored it, as the Cards read it the same way.

| Collection             | Holds                                                                  | Indexes besides `_id`                                        |
| ---------------------- | ---------------------------------------------------------------------- | ------------------------------------------------------------ |
| `words`                | Words, with their sides of Word Links and their Hints                  | `spelling_reading`: `word` with `hiragana`, unique           |
| `kanji`                | Kanji                                                                  | `kanji`, not unique                                          |
| `irregular_components` | the Components that aren't a Kanji: `{component, radicals}`            | none                                                         |
| `groups`               | Groups, read only                                                      | none                                                         |
| `cards`                | Cards                                                                  | `word_deck`: `wordId` with `deck`, unique                    |
| `reviews`              | Reviews, each with the Card as it was before                           | `deck_review_day`: `deck` with `reviewDay`; `card`: `cardId` |
| `decks`                | the Review each Deck can undo, by the Deck's name                      | none                                                         |
| `settings`             | how the Owner reviews, in one document                                 | none                                                         |
| `word_requests`        | Word Requests                                                          | `one_open_per_key`: `key`, unique among open ones            |
| `scheduled_task`       | when the Word Requests' scheduled task was last woken, in one document | none                                                         |

## Words

- `spelling_reading` keeps one Word per spelling and reading. A kana Word has no `hiragana` field, which the index takes as null, so kana Words are unique by spelling.
- As in benkyo, a kana Word has no `hiragana`, a Word without notes has no `notes`, and an Unrated Word has no `register`. Updating one to `""` removes the field.
- `related` holds both the Word's sides of its Word Links, with the other Word's `wordId`, and its Hints, with none. A Hint is stored as benkyo stored them, with `type` "related" and no tags, as the Cards read it.
- Some Words were stored with `tags` that isn't a list. `$pull` fails on them, so tags are only taken out where it is one, and the Unrated Words' order counts them as having none.
- The Cards read a Word projected as benkyo's JLPT deck export projected it. Its parts of speech keep their stored order and values, which aren't always whole numbers: they are compared as benkyo did, with Python's `==`. A linked Word with no kanji spelling shows its kana, and with neither, "?".

## Kanji

- They are looked up by character: for a Drawing's Candidates, a Word's spelling and `japanese_get_kanji`. The `kanji` index isn't unique, so a character benkyo stored twice can't stop the server from starting; a spelling's Kanji list it once. benkyo's dump may have brought the same index under another name, which serves as well.
- Text the Owner typed goes into expressions through `$literal`: MongoDB would read text starting with `$` as a field path.

## Reviews and Cards

`word_deck` lets two requests insert a Word's Cards at once: the second one's duplicates are skipped. `deck_review_day` counts a Deck's Reviews in a Review Day, and `card` counts a Card's for its Word's page, and deletes them with it.

## Word Requests

- An open Word Request's `key` is what it asks for: the text to add, or the id of the Word to improve, whose spelling may change meanwhile. `one_open_per_key` keeps one open per key, even when the Owner taps twice at once.
- `leeches` and `shownLeeches` hold the Decks: they were named when only Leeches could be.
- A claim copies the Decks the run is shown in the same write, so the update is a pipeline. Word Requests from before attempts and Decks were stored count as having none.

## Scheduled task

One document: the last fire (`firedAt`), when a run last claimed or resolved a Word Request (`activeAt`), and when one last found nothing left and stopped (`endedAt`). `$expr` can't be in an upsert's filter, so a fire with no document yet inserts it, and that claims the fire unless another instance inserted it first.
