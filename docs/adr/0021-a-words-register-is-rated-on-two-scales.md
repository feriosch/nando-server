# A Word's Register is rated on two scales, by Claude

When the Owner studies a Word, they can't tell whether it is spoken or written, or casual or formal, and they can't tell how those two differ. Nando holds almost nothing about the Word itself. Across about 5,400 Words, the Word Tags `written`, `casual`, `formal` and `spoken` are on 101, 10, 6 and 0 Words. The register the Owner does see is in Nuance Tags (about 3,000), and those are relative: on one side of a Word Link, `formal` says the *other* Word is more formal than this one, not where either one sits. Grilled with the Owner.

The two axes are related but not the same. Medium (spoken or written) is about where a Word is used. Formality (casual or formal) is about the situation and the distance between the people. They usually move together: Sino-Japanese compounds such as 了承 are written and formal, while everyday native words such as めっちゃ are spoken and casual. They split where it matters, though. でございます is spoken and very formal, chat slang such as 草 is written and casual, and 甚だ is written and formal.

## Decisions

- **Every Word has a Register**, made of two ratings:
  - **Medium**: spoken ↔ written.
  - **Formality**: casual ↔ formal.
  - Each rating is one of 5 steps, from −2 to +2, with 0 as neutral: very spoken, spoken, neutral, written, very written, and the same for casual ↔ formal.
  - A Word that hasn't been rated is **Unrated**. Its Register is null; it never has just one of the two ratings.
- **Politeness is not a third scale.** Honorific and humble (keigo) say whose action it is, not where the Word sits, so they stay Word Tags.
- **What a Register rates:**
  - It rates the sense that matches the Word's stored Spanish meaning. For example, 結構 as "bastante" is casual, while 結構 as "no, gracias" is formal.
  - It describes modern standard Japanese as adult native speakers use it.
  - The `add-word` skill holds an anchor list of example Words per step, which the Owner can tweak, so ratings stay consistent across thousands of Words.
  - A dialect or archaic Word is rated as it is used where it is used, and keeps its Word Tags.
- **Only Claude rates, through the Japanese Tools** (ADR 0006).
  - Every Tool that writes a Word's own fields takes the Register.
  - Whenever Claude works on a Word for any reason (adding it, a Word Request, an improvement the Owner asks for, suggesting Word Links), it rates the Word if it is Unrated, and fixes the rating if it looks wrong.
  - The Owner corrects a rating by asking Claude, never in the app.
- **The Register replaces four Word Tags.**
  - `written`, `spoken`, `casual` and `formal` are no longer Word Tags. A Word given a Register loses them, and the Tools refuse them as Word Tags.
  - `literary`, `technical`, `slang`, `archaic`, `honorific`, `humble` and the rest stay, because they say more than a step on a scale. "Literary" is not just "very written": it belongs to prose and poetry.
  - Nuance Tags keep all of these, since they describe one contrast between two Words.
- **Where it shows:**
  - On the Word page.
  - On the back of both Cards.
  - On the Production front, where it is a clue to which of the synonyms is meant, as the Word Tags already are.
  - Not on the Recognition front, which stays the Word alone.
  - Not in search rows.
  - An Unrated Word shows no bars at all. An empty bar would read as "neutral".
- **How it looks:** two labelled tracks of 5 segments, "Spoken — Written" and "Casual — Formal", with the rated step filled. The middle segment is neutral. Labels are in English, like the rest of the screen.
- **Every stored Word is rated once, Words with Cards first.**
  - A backfill rates every Word in batches: the Words studied for the JLPT (those with Cards) first, then the rest.
  - It uses the Word's existing Word Tags and its Nuance Tags as evidence.
  - While rating, Claude may fix register-related Word Tags (add or drop `literary`, `slang` and so on).
  - It settles a clear-cut contradiction between a Register and a Nuance Tag itself, by fixing the rating or the Nuance Tag. For example, a Nuance Tag might say the other Word is more formal while that Word is rated less formal.
  - It changes nothing else on a Word. A wrong reading or meaning it notices becomes a suggestion.
- **The backfill reports to one GitHub issue** in `nando-server`, labelled `ready-for-human`, with three sections:
  - **Needs you**: contradictions Claude couldn't settle, each with its best guess. A tick accepts the guess.
  - **Other errors spotted**: a tick approves the fix.
  - **Fixed, no action needed**: to skim.
  - The Owner then asks Claude to apply the ticked items.

## Considered Options

- **Working the bars out of the Word Tags we have**: rejected. About 95% of Words would come out neutral or Unrated.
- **Working the bars out of Nuance Tags**: rejected. They are relative, they can contradict each other, and many Words have no Word Links.
- **3 steps, or a continuous 0–100 value**: rejected. With three steps nearly every Word is neutral. A continuous value is precision no one can rate consistently.
- **One bar**: rejected. The two axes split in exactly the cases that confuse the Owner.
- **Keeping `written`, `spoken`, `casual` and `formal` as Word Tags beside the Register**: rejected. A chip that disagrees with a bar is worse than no chip.
- **Bars in search rows, or for the other Word in Word Link rows**: rejected for now. Rows are scanned for spelling, and a Word page with six small bars is too busy.
- **The Owner settling every contradiction**: rejected. There could be hundreds. Only the ambiguous ones are worth their eyes, and deciding those is studying.
- **Searching or filtering by Register, or editing it in the app**: out of scope. Filtering can follow once the data exists.

## Consequences

- A Word stores its Register.
  - `japanese_add_word` and `japanese_update_word` take it, and `japanese_get_word` answers it.
  - The Word page's JSON and the Card sides carry it, null when Unrated or on the Recognition front.
  - New Tools serve the backfill: one lists Unrated Words with the evidence they need (Words with Cards first), and one rates many Words in one call.
- The `add-word` skill gains the anchor list and the rule to rate every Word it touches, and it stops writing the four retired Word Tags. `word-requests` and `suggest-related` follow it. A new skill runs the backfill and writes its report issue.
- `nando-web` draws the Register on the Word page and the Cards, with a block styled by the `nando-design` skill.
- Until the backfill is done, some Words show bars and others don't.
