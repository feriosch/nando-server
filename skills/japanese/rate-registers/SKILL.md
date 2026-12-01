---
name: rate-registers
description: >-
  Rate the Register of every Unrated Word in Nando, unattended, in batches: how spoken or written, and how casual or formal, each Word is. Fix register-related Word Tags and clear-cut Nuance Tag contradictions on the way, and report what needs the Owner in one GitHub issue. Use when a scheduled task's prompt points here, or when the Owner asks to apply the ticked items of the Register backfill report.
---

# Rate every Word's Register

Every Word gets a Register: its Medium (spoken ↔ written) and its Formality (casual ↔ formal), each a whole step from −2 to 2 (ADR 0021). Words stored before the Register are Unrated (`register: null`). This run rates them, batch by batch, the Words with Cards first.

This run is unattended: the Owner is not reading it. They see only the report issue (step 5). Every lookup and write goes through the Japanese Tools of the Nando Connector. The report goes through `gh api`.

**How to rate** is add-word's **Register** section: the two scales, the anchors, and the rules (rate the sense in `spanish`, modern standard Japanese, keigo stays in Word Tags, jisho's "Colloquial"). Read all of `skills/japanese/add-word/SKILL.md` from the attached nando-server repo now. Scheduled tasks may not load skills on their own. Rate against its anchors, not from memory of earlier batches.

## 1. List a batch

Call `japanese_list_unrated_words` with `limit: 25`. Each Word comes with:
- its Word Tags (the retired `written`, `spoken`, `casual` and `formal` among them, as evidence);
- its notes and first sentence;
- its sides of its Word Links, each with its Nuance Tags (how the other Word differs from this one) and the other Word's `register`.

If `words` is empty (`remaining: 0`), go to step 5 and finish. If it is empty on this run's first listing, the backfill was already done: rate nothing, touch no issue, and stop.

## 2. Rate the batch

For each Word, decide its `medium` and `formality` from:
- the anchors;
- its meaning;
- its Word Tags, each on its own scale: `written` and `literary` lean toward written Medium, `spoken` toward spoken; `formal` and `honorific` lean toward formal Formality, `casual`, `slang` and `childish` toward casual;
- its notes;
- its Nuance Tags against the other Words' Registers;
- `japanese_lookup_jisho` when you're unsure. jisho's sense tags "Colloquial", "Formal or literary term", "Slang" and "Archaic" are evidence too.

Rate every Word in the batch, even an ambiguous one. Use your best guess, and list it in step 4 under **Needs you**. A Word left Unrated would come first in every batch after this one.

Then call `japanese_rate_words` with all of them. It removes the retired Word Tags for you. If it refuses, its message says which rating or id is wrong. Fix that one and call again: nothing was written.

## 3. Fix what's clearly wrong

Rating may show that a Word's register-related Word Tags are wrong, or that its Nuance Tags contradict the Registers.

**Word Tags.** You may add or remove `literary`, `poetic`, `technical`, `slang`, `internet_slang`, `vulgar`, `archaic`, `dated`, `obsolete`, `polite`, `business`, `honorific`, `humble`, `childish`, `youth_speech`, `elderly_speech`, `feminine`, `masculine` and `<region>_dialect`. Use `japanese_update_word` with the whole `tags` list, without the retired `written`, `spoken`, `casual` and `formal`: the listing still shows them, but the Tools refuse them as Word Tags. Check `japanese_list_tags` before adding one that isn't in use. Change no other Word Tag.

**Nuance Tags.** On a Word's side of a Word Link to another Word:

| Nuance Tag | Expects |
|---|---|
| `formal` | the other Word's Formality is higher |
| `casual` | the other Word's Formality is lower |
| `written` | the other Word's Medium is higher |
| `spoken` | the other Word's Medium is lower |

Equal steps are not a contradiction: a Nuance Tag can mark a difference inside one step. A contradiction is a Nuance Tag pointing the wrong way once both Words are rated.

- **Clear-cut:** the evidence plainly says which is wrong. Examples: a rating two steps the wrong way against the anchors; a Nuance Tag that the Word Link's note itself contradicts ("more casual" with `formal`).
  - Fix the Register with `japanese_rate_words`, or fix the Nuance Tag with `japanese_update_word_link`. Its `nuanceTags` is the whole list: send the side's other Nuance Tags too, changing only the wrong one.
  - `japanese_update_word_link` changes one side only. Fix both sides: the way back has the opposite Nuance Tag.
  - List each fix under **Fixed, no action needed**.
- **Ambiguous:** both readings are defensible, or the two Words differ in a sense you can't settle. Leave the Nuance Tag as it is and keep your best-guess rating. List it under **Needs you**.

**Never change anything else on a Word**: its spelling, reading, Spanish meaning, type, notes, sentences, Group, Hints, or a Word Link's kind or note. Something else that looks wrong (a reading, a meaning, a missing Word Link) goes in the report under **Other errors spotted**, with the fix you'd make.

**The destructive Tools are the Owner's.** In a scheduled run, NEVER call `japanese_delete_word`, `japanese_merge_words` or `japanese_change_group`, even when a Word looks like a duplicate or in the wrong Group. Write it under **Other errors spotted** instead.

## 4. Note the batch, and repeat

Keep, for this run:
- **Needs you:** each ambiguous contradiction or rating. Name the Word(s) with their ids, give your guess, and the one-line reason.
- **Other errors spotted:** the Word with its id, what looks wrong, and the fix you'd make.
- **Fixed, no action needed:** each Word Tag or Nuance Tag you changed, and each Register you corrected against a Nuance Tag, in one line.

Then go back to step 1. Stop after 10 batches, so one session's context stays short. The scheduled task's next run carries on.

## 5. Report

One open GitHub issue in `feriosch/nando-server` holds the backfill's report. Its title is `Japanese: Register backfill report` and it is labelled `ready-for-human`. Find it among the open issues with that label (`gh api 'repos/feriosch/nando-server/issues?state=open&labels=ready-for-human&per_page=100'`, matching the title). If there's none, create it with `gh api repos/feriosch/nando-server/issues`.

The issue's body has the two sections the Owner ticks:

```markdown
Rated by the Register backfill (ADR 0021). Tick an item to accept it, or comment to say otherwise; then ask Claude to apply the ticked items of this report.

## Needs you
Tick to accept Claude's guess.
- [ ] 承知 (id …) ↔ 了解 (id …): the link says 了解 is more casual, but 了解 is Formality 1 and 承知 0. Guess: the ratings are swapped; 承知 is 1 and 了解 is 0.

## Other errors spotted
Tick to approve the fix.
- [ ] 生憎 (id …): Spanish "por desgracia" misses the polite sense. Fix: "lamentablemente (cortés)".
```

**Each run:**
- Read the body, add this run's items under their headings, and write it back with a `PATCH`. Never touch the lines already there: the Owner's ticks are on them. The Owner may tick while you write, so read the body again right before the `PATCH` and build on that copy, and after it check that every tick from that copy is still there; restore any that went missing.
- Then add one comment with this run's counts (Words rated, Word Tags fixed, Nuance Tags fixed, items under each section), the `remaining` from the last listing, and its **Fixed, no action needed** list. That list is long, so it goes in the comment and not the body.
- When `remaining` is 0, say in the comment that the backfill is done, so the Owner can turn the scheduled task off.
- End the body and every comment with the footer your session asks for on GitHub posts.

## Applying the ticked items

When the Owner asks you to apply the ticked items of the report:
1. Read the issue, its body and comments, through `gh api`.
2. For each ticked item not yet marked applied, make the change it names. Use `japanese_rate_words` for a Register, `japanese_update_word_link` (both sides) for a Nuance Tag, and `japanese_update_word` for a Word's own fields. A comment from the Owner on an item overrides Claude's guess.
3. A ticked item that needs a destructive Tool (a merge, a deletion, a Group change) is the Owner's call: ask them in the chat first.
4. Append ` — applied` to each item you applied, keeping the tick.
5. Comment with what you changed.
6. Close the issue once the backfill is done and every item in it is applied or answered.
