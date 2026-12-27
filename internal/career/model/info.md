# Career's model

The Module's types, the interfaces of its repositories (one per MongoDB collection) and its JSON shapes. The JSON tags are the API: see [API.md](../API.md).

## Recruiters and Companies

A **Recruiter** is a person who contacts the Owner about roles, from an agency or from the hiring Company itself: their Kind is agency or in_house, and their Organisation is that agency or Company, by name. A **Lead** is worked out from their Opportunities, never stored. Their **Emails** are the addresses their filed Gmail threads came from, lowercase (ADR 0010); an address is one Recruiter's at a time.

A **Company** is an employer put to the Owner in at least one Opportunity. Its **Brief**, the Company Brief, is Claude's summary from public information.

## Conversations (ADR 0010)

A **Conversation** is one thread between the Owner and one other person, on LinkedIn or in Gmail, with the copy of its messages that LinkedIn Syncs or Gmail Career Syncs brought. Until it is filed under a Recruiter it is unsorted.

- **Channel** is gmail for a Gmail thread, and empty for a LinkedIn one, as every Conversation was before Gmail. The JSON answers linkedin for one that stores none.
- **Thread ID** is LinkedIn's or Gmail's. The two never look alike, so one unique index holds both.
- A Gmail thread has a **Subject**, its sender an Email, and its messages a Gmail ID and their Attachments' names; Nando keeps only the names.
- An **Ignored** thread isn't about a role: everything but its thread ID and newest message time is deleted, and a Sync's messages for it are dropped.
- **Followed Up** is when the Owner's message that a follow_up Item was last queued for was sent, so no message gets two.

A Sync that leaves out a thread's URL or person keeps the ones Nando has.

## Suggested Replies

A **Suggested Reply** is Claude's draft of the Owner's next message, in ja or en, with at most 3 **language notes** on the Owner's last message: what they wrote, what is natural, and why.

- **answer** answers the Recruiter's last message, **follow_up** follows up the Owner's own message after 14 days of silence, and **late** answers a Recruiter's message more than 30 days old. A Recruiter waits on an answer or a follow-up, which can turn late.
- **Answers** is when the message it answers was sent, and **Sync ID** the Sync that brought it, so that Sync's Notification knows it led to a new answer.
- It is gone once a Sync brings a message from the Owner newer than the message it answers. Until then, the Owner may mark it replied, having sent it before a Sync brought their message: **Marked Replied At**.

## Opportunities

An **Opportunity** is one role at one Company put to the Owner, from the first message about it until it closes, brought by a Recruiter or by none.

- Its **Stage** is introduced, in_process, offer or closed. It skips ahead but never goes back.
- A closed one has an **Outcome**: accepted, declined, withdrawn, rejected or faded. **Closed From** is the Stage it had, so that a faded one can be reopened to it.
- **Interest** is high, normal or low.
- **Pay** is the annual salary range in JPY, first stated and offered, and whether a bonus is included. **Conditions** are remote, hybrid (with its office days) or office, the office's location, and the working language: ja, en or mixed.
- A **Step** is one dated event of its process: a Date, YYYY-MM-DD, and a Time, HH:MM, if known, in the Owner Time Zone.
- **Updated At** is when it last changed through the Tools.

The top Opportunities are the open ones ranked by Interest, then by how far along they are (an Offer, then In Process by when their next Step is, one with none left last, then Introduced), then by the newest activity. The fit note is never used. An Opportunity's **next Step** is its first, by date and time, dated today or later; one with no time comes first on its date.

## Syncs (ADR 0010)

A **Sync** is one pass in which the Mac's script handed Nando new LinkedIn messages, or told Nando why it couldn't: a **Problem**, session_expired when LinkedIn wants the Owner to log in again on the Mac, or other. A Sync with a problem doesn't count towards when the next is due. One that **stopped early**, at its cap on threads or at a problem, makes the next read the threads it may not have reached. A Sync sent in batches is one Sync: every later batch names the id the first was answered with.

A **Gmail Pass** is one Gmail Career Sync's pass, kept apart from the LinkedIn Syncs so it never counts toward their limits or alerts. The first reads from 2025-01-01, as the first LinkedIn Sync did.

## Work

An **Item** is one thing the cloud run has to do for a Conversation. It waits until a run claims it, and stays open until the run does it; a claim that lapses lets another run take it, and one that lapsed too often fails it. A Conversation has at most one open Item of each kind.

- **sort**: an unsorted Conversation, to ignore or file under a Recruiter.
- **reply**: a filed Conversation with a new message from its Recruiter, to update its Opportunities and write the Owner's answer.
- **late_reply**: a Suggested Reply turned late, to rewrite from the late templates.
- **follow_up**: an open Opportunity silent for 14 days after the Owner's message, to write a follow-up.

The tick's rules queue the last two. The scheduled task that works through the Items records its fires under the rules of [Core's ScheduledTask](../../core/utils/info.md).

## Settings

One document: whether the Owner is **Looking** for a new role, and the **Gmail Career Sync**, the daily Notification that asks the Career Assistant to file the new mail under the Gmail label Career, at a clock time on the hour or half hour (ADR 0010). Until the Owner saves theirs: Not Looking, and the Gmail Career Sync off, at 08:30, after the Gmail Digest's default 08:00, whose run files the Recruiters' mail (ADR 0011).

`GET /api/career/settings` always answers the Gmail Career Sync, but career_get_settings answers Looking alone. A save may leave it out, keeping the saved one, so a web app that doesn't know it yet can't turn it off.

## Optional values

What may be missing is a `mo.Option`, stored as explained in [Core's utils](../../core/utils/info.md#optional-values-in-mongodb). A missing text or time, such as an open Opportunity's Outcome or an unfinished pass's Finished At, is stored as its zero value and left out with `omitempty`.

Pay and the office days stay pointers because of `omitempty`, which leaves out a `mo.Option` holding 0 or false as if it were None: a salary range is not checked, so it may be 0.

Optional texts in a shape a Tool answers stay pointers, as do shapes that hold texts: `recruiterId`, `outcome`, a Step's `time`, Conditions, and a nested Suggested Reply, Recruiter or next Step. Core writes a Tool's answer without escaping `&`, `<` and `>`, so Claude reads a text as it was written, but a `mo.Option` writes its own JSON and always escapes them. Times and Looking are `mo.Option`s.
