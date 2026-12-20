# Japanese' services

What the Module does, one service per area. Each has its own routes and Tools; what they take and answer is in [API.md](../API.md), and the types are explained in [the model's info.md](../model/info.md).

The Owner reviews, sets the review settings and asks for Word Requests in the web app. Claude writes the Words, through the Tools, and works through the Word Requests.

## Search

The **SearchService** serves no single collection, so it is neither the Words' service nor the Kanji's. It finds the Words whose spelling, reading or Spanish meaning contains the query, and the Kanji in the query or whose Spanish meaning contains it: at most 50 Words and 20 Kanji, for a query of at most 100 characters. The query is trimmed and put in NFC, so an accent or dakuten sent as a separate combining mark matches the stored, composed letter.

## Kanji

- A Drawing has up to 8 Candidates, so `GET /api/japanese/kanji?kanji=` looks up at most 8, and answers the stored ones in the order asked.
- A Kanji page shows at most 50 Words spelled with it.
- **Components** follow how benkyo worked out a Kanji's radicals: a keyword stored as an irregular shape is that shape, even if a Kanji has the same keyword. Any other keyword is the Kanji with it if one is stored, or else an irregular shape too.

## Lookup

The **LookupService** looks words and kanji up outside Nando, on jisho.org and kanjiapi.dev, for Claude to decide how to store them. It serves no collection, so it is named for what it does.

- **kanjiapi.dev** is asked at most once a second across every call on one instance, which it allows. Each kanji is asked about up to 3 times. When it rate-limits, it answers without the grade key, so a reply with no grade key, another status, or no reply counts as unknown. A 404 means it doesn't know the kanji.
- Its answer is read field by field: a field in a shape nobody expected is left empty rather than losing the grade, which `japanese_check_joyo` depends on.
- **Jōyō** is grade 1 to 8. A kanji kanjiapi.dev doesn't know isn't jōyō.
- A **Kanji Lookup** is only for a kanji the Owner hasn't stored: a stored one already has its page, so it answers 409 without asking anyone. kanjiapi.dev and jisho.org are asked at once. It answers 503 when kanjiapi.dev couldn't tell, and 404 when it doesn't know the kanji. Jisho's common words are at most 5, in its order, and none if it doesn't answer.

## Cards (ADR 0018)

What a Word's Cards show follows the Owner's benkyo cards in Anki:

- **Flags**: the Word Tags `common`, `jlpt_n1`, `expression`, `onomatopoeic`, `transitive` and `intransitive`, in that order, whatever the stored one.
- **Spelling**: a Word with the `usually_kana` Word Tag is shown in kana, with no reading. A kana Word has no reading either.
- **Type**: the Word's parts of speech in their stored order, joined by 、, each followed by と or 的 for those Forms. Unknown parts of speech, and those with no Form, are left out.
- **Notes**: benkyo wrote Word Links into notes before it stored them, as `rel: なおさら;`, `sinonimo: 更に` or `antonimo: 少し`. The Related entries show them now, so that text is removed, each kind in turn in benkyo's order, with the separators it leaves at either end. Whitespace is Python's `\s`, the Unicode whitespace, which Go's ASCII `\s` misses.
- **Related entries**: the Word's Word Links and Hints, in stored order. A Word Link to a Word no longer stored is left out, and so is one whose Word has neither spelling nor reading.
- **Fronts**: Recognition shows the Word. Production shows its meaning, Type, Word Tags, Register, notes and Related entries, without their notes, and with each Kanji they share with the Word masked as ■. Kanji are counted as benkyo did: the unified block and extensions A and B.
- **Backs** show everything, the Related entries whole, and the Word's JLPT level.

## Reviews (ADR 0018)

The **ReviewsService** serves the Review screen, grading and undoing the last grade, and the Japanese Home Card. It asks Core for the time and the Owner Time Zone, to know the Review Day, which runs from 04:00 to the next 04:00.

- Every Word studied for the JLPT gets a new Card in each Deck the first time the Review screen is read without one.
- **FSRS** runs with its default parameters, aiming at the desired retention in the settings.
- **Next Card**: a learning Card due now, then a review Card due this Review Day, each the earliest first, then a new Card while the Deck's new-card limit allows, then a learning Card due within 20 minutes, as Anki does. With none, the Deck says when the next learning Card is due, if later this Review Day.
- **New Cards**: those of Words added in the last 7 days come first, oldest first, then the rest in a random order fixed for the Review Day. The order hashes each Card's id with SHA-256, not a fast hash such as FNV: Cards inserted together have ids that differ only at the end, which FNV barely mixes into its high bits, so they'd keep nearly the order they were added in.
- A Production Card is new only once its Word's Recognition Card has been reviewed. The count of new Cards left and the pick of the next one share that rule, so they agree.
- The **new-card limit** counts the Cards first reviewed this Review Day.
- **Leech**: a Card forgotten 8 times, then again every 4. It stays one until Claude has improved its Word for it; one asked for in a Word Request links to it.
- **Grading** saves the Card before its Review: if the Review fails after, the grade still stands and only its history is lost, never the other way round.
- **Undo** works only on the same Review Day. It can unflag the Leech the grade made, but never flags again one Claude's improve has cleared since.
- **Interval labels** are as Anki writes a grade's button: whole minutes, hours or days, then months of 30 days and years of 365 to one decimal (`10m`, `4d`, `3.2mo`). A value that rounds up to the next unit is written in it: 59.6 minutes is `1h`, not `60m`.

## Settings

How many new Cards each Deck shows per Review Day, 0 to 50, and the desired retention, 0.70 to 0.97. The Owner writes them, like Core's settings. Until they are saved, the defaults apply.

## Word Requests (ADR 0006)

The **WordRequestsService** answers the Pending strip, where the Owner asks Claude to add or improve a word, answers its questions, retries and dismisses. Core's `ScheduledTask` wakes Claude, through the scheduled task's API trigger, when one is waiting.

- A word to add needs the Group it was found in, from the picker. The other Groups (JLPT N2, JLPT N3, Basic) come from jisho.org's JLPT level, which Claude looks up.
- An improve may name the direction (`deck`) the Owner found hard, and only one they review the Word in; `leech` is its older name. An open improve asked for again takes on the direction asked now, beside any it names already. Asking again wakes Claude too, so retrying after a failed wake works.
- **Claims**: a run claims one Word Request at a time, so that each claim's 15 minutes start when it takes that word, not while it is still working on an earlier one. After 3 claims no run finished, it fails by the clock, not by the next run, so the Owner doesn't see "working" until Claude runs again. The Owner's list, a run's claim and the tick's Notifications each start by failing those, so they agree on which have failed.
- An answer or a retry gives it fresh claims, as a new one would.
- Done and Failed ones stay listed 7 days, unless dismissed.
- **Resolving**: an earlier round's question, choices and answer don't carry over. An improve is done for the Word the Owner asked about, so that Open word opens it; work on another Word is a suggestion. The Leeches among the directions Claude was shown clear before it is done, so that a failure there leaves it working, to resolve again. One asked for after Claude took it stays flagged.
- **Notifications**: one for each Word Request waiting for an answer or failed. Its ID, such as `japanese:word-request:<id>:needs_answer:<ms>`, uses when it entered that state, so the Owner is told once per round: attempts can't tell rounds apart, as an answer or a retry sets them back to 0.

## Words

The **WordsService** answers the Word page and the Tools that change Words. A Word's Cards are shown paused while it isn't studied for the JLPT. If a Word's Group isn't stored, which shouldn't happen, its key is all the page shows.

- **One Word per spelling and reading**: a Word spelled with Kanji needs its reading in kana, and a kana Word has none, so a reading equal to its spelling counts as none, however it was sent. A new spelling or reading is checked with the other as it will be stored.
- **Register** (ADR 0021): the Word Tags `written`, `spoken`, `casual` and `formal` were replaced by it, and stay Nuance Tags. Rating a Word takes them out where they are stored, so a change to its Word Tags made meanwhile isn't lost. No Tool makes a Word Unrated again. Ids are hex, stored in lower case, so one sent in capitals is the same Word.
- **Word Links** are written on both sides. The way back swaps the Nuance Tags `formal`/`casual`, `spoken`/`written` and `expression`/`part`, and takes `noteBack` if sent.
- **Hints** are only for words that aren't stored: a stored one gets a Word Link instead.
- **Deleting and merging** are separate writes, each safe to run again, so one that fails halfway is finished by running it again. A delete removes the Word Links to the Word first, and a Word's Reviews go before its Cards, so a second run still finds them. A merge moves the removed Word's Word Links and Hints to the kept one, which keeps its own Cards.
