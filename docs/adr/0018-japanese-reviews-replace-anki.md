# The Owner reviews their Words in Nando, scheduled with FSRS, instead of in Anki

The Owner studied their JLPT Words in Anki: download the deck file from Nando, import it into AnkiMobile, fix the import screen, check the card HTML, again after every batch of new Words. It was enough friction that they stopped. The Words already live in Nando and Claude keeps improving them, so the Owner now reviews them in Nando itself, in `nando-web`, and Anki leaves the picture.

## Decisions

- **Nando replaces Anki for Japanese.** Nando holds the schedule. Nothing is imported from Anki: every **Card** starts new. The Owner has been away from Anki long enough that its schedule is stale, and Words already known go quickly with Easy.
- **The first version reviews the JLPT deck's Words**, the same set the deck file exports: every Word in the JLPT N3, N2 and N1 Groups, and any other Word with the `jlpt_n1` Word Tag. Kanji may follow later.
- **Each of those Words has two Cards**, one per direction, each with its own schedule:
  - **Recognition**: the Word shown, its definition to recall (Anki's Word → Definition card).
  - **Production**: the definition shown, the Word to recall (Anki's Definition → Word card).
- **Two Decks, reviewed separately.** The **Recognition Deck** and the **Production Deck** each have their own session and their own new-card limit, so the Owner can do Recognition on a short ride and Production when they can focus. Since the Decks are apart, the two Cards of a Word are never held back from the same Review Day ("burying siblings"): meeting both on one Review Day is chance.
- **A Word's Production Card becomes new only once its Recognition Card has been reviewed**, so the Owner is never asked to produce a Word they have never seen.
- **Scheduling is FSRS, with `github.com/open-spaced-repetition/go-fsrs/v4`** (MIT, pure Go), with its default parameters. It is Anki's own algorithm today, and its learning steps are Anki's defaults:
  - a new Card comes back after 1 minute, then 10, within the session, until it graduates;
  - a Card the Owner forgets (Again) comes back after 10 minutes.

  The Owner sets one number, the **desired retention**, 90% until changed, shared by both Decks. FSRS's parameters aren't tuned to the Owner's history: the library has no optimizer, and the defaults are good. Every Review is stored, so they can be tuned later.
- **A Review is one of four grades**, Again, Hard, Good or Easy, the Owner gives themselves after flipping the Card, as in Anki. Each button shows the interval it would give ("Good · 4d"). The Owner can undo their last grade: the Card goes back to how it was, and the Review is removed.
- **A Review Day runs from 04:00 to 04:00 in the Owner Time Zone**, like Anki's day, so a session past midnight still counts for the evening it started in. Due dates and the new-card limits follow it. Every other Day in Nando still starts at 00:00.
- **New Cards, per Deck and Review Day**, up to a limit the Owner sets for each Deck, 10 until changed:
  - Words added in the last 7 days come first, oldest first: a word looked up while reading is easiest to learn while its context is fresh;
  - the rest are drawn at random, in an order fixed for the Review Day, so reloading shows the same Card. Oldest-first would mean months of the same old Words.

  Words Claude adds to the set become new Cards by themselves.
- **Due Cards before new ones, and no cap on reviews.** A cap only builds a backlog. With 10 new Cards a day in each Deck, FSRS at 90% settles at roughly 120 to 160 reviews a day across both, about 20 to 25 minutes.
- **A Card forgotten 8 times is a Leech**, and again after every 4 more. It stays in its Deck, but shows a Leech badge and an "Ask Claude to improve" button, which creates an improve Word Request saying the Owner keeps forgetting this Card in this direction, so Claude can rework the Word: a clearer note, a better example sentence, a Word Link to what it gets confused with. The badge clears when that Word Request is done; the Card keeps its schedule. Anki suspends Leeches; Nando can do better, because Claude can fix the Word itself.
- **No suspending by hand.** If a Card shouldn't be studied, the Owner asks the Japanese Assistant to look at the Word.
- **A Card shows what the Benkyo Note Type V2 card showed**: the Word or the definition on the front, the reading, Type, Word Tags, Usage, the first example sentence, Notes and the Related list on the back, with the Kanji the Word shares masked as `■` in the Related list on the Production front. The server answers the fields, built with the deck file's rules (kana for `usually_kana`, the masking, the Related order); `nando-web` lays them out. The Owner gives feedback on the layout once it ships.
- **Cards follow their Word:**
  - editing a Word keeps its Cards' schedules;
  - a Word that leaves the set pauses its Cards with their schedules, and coming back resumes them;
  - in a merge, the Word kept keeps its own Cards, and the removed Word's go;
  - deleting a Word deletes its Cards and their Reviews.
- **Claude sees, never schedules.** `japanese_get_word` answers each of the Word's Cards' state: due, forgotten count, Leech. That way, when the Owner asks the Japanese Assistant about a Word, it knows which direction they struggle with. No Tool changes a schedule.
- **Reviewing is web-only and online-only.** Each grade is sent as it is given. There is no offline queue, no Telegram review, and no Notification reminding the Owner to review.

## Where it shows

- A **Review** screen in the Japanese section of `nando-web`, one per Deck: the front, a tap to flip, the four buttons with their intervals, Undo, and the Leech badge and button.
- A **Japanese Home Card**: for each Deck, the Cards due today, the new Cards left today and the Reviews done today, with a tap into that Deck.
- A **Japanese Settings Section**: each Deck's new Cards per Review Day, and the desired retention.

## Considered Options

- **Keep Anki and keep exporting**: rejected. The friction is the reason the Owner stopped.
- **Run Nando alongside Anki**: rejected. Two schedulers for one Word split its history and double the work.
- **Import the Anki history**: rejected. The Owner's Anki schedule is stale, and the import is a format to parse for one use.
- **SM-2 or Leitner boxes**: rejected. FSRS needs fewer reviews for the same retention, has one setting instead of ease tuning, and the library makes it no more work.
- **One mixed session, burying a Word's second Card until the next Review Day**: rejected for two Decks, which make sibling clashes not matter and let the Owner pick the harder direction when they have the focus for it.
- **Typed answers**: rejected for now. Flipping and self-grading is what the Owner is used to, and far simpler.
- **Offline review**: rejected for now. It needs a local queue and a sync, and the Owner is almost always online.
- **Days starting at 00:00, like the rest of Nando**: rejected. A late session would be split across two Review Days.
- **A review cap**: rejected, see above.
- **Suspending Leeches**: rejected for asking Claude to improve the Word.

## Consequences

- The Japanese database gains `cards`, one per Word and direction, with its FSRS state, and `reviews`, one per grade, holding the Card's state before it so a Review can be undone (`go-fsrs`'s `Rollback`). It also gains the Module's settings.
- The API gains the Review routes, the Japanese Home Card, and the Japanese settings, which the Owner writes, like Word Requests.
- Word Requests to improve can say which Card is a Leech, and the `word-requests` skill reads it.
  - Amended 2026-11 (#281): any Card, Leech or not, offers "Ask Claude to improve" once flipped, and the improve names its direction in `decks`. Done still clears only the Leeches among them.
- `japanese_get_word` answers the Word's Cards.
- Once reviews ship, the deck file (`GET /api/japanese/anki/jlpt.csv`), the note type in `internal/japanese/anki`, its tests and the web app's export button are deleted. Its rules for what a Card shows move into the Cards.
- The glossary's Japanese section gains Card, Recognition Deck, Production Deck, Review, Review Day and Leech, and drops Anki.
