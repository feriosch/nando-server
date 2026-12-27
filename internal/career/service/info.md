# Career's services

What the Module does, one service per area. The Tools are what the Career Assistant's cloud run, the Owner's chat and the Mac's Sync script read and change Career through; the web app reads, marks a Suggested Reply replied and saves the settings. The types are explained in [the model's info.md](../model/info.md).

## Syncs

The Mac's script asks whether a Sync is due before it reads LinkedIn, and records what it brought.

**Due**: never before 07:00 in the Owner Time Zone, at most 2 a Day and at least 6 hours apart. Only Syncs that read LinkedIn count: the newest 2 of them settle both the gap and the Day's limit. A Sync reads messages from 2025-01-01 on.

**Read through**: the inbox is in order of activity, so the script skips the held threads after one with nothing new. It may only when the newest Sync that read LinkedIn didn't stop early, as one that did may have taken a newer message from a thread above one it never reached. A Sync that only reported a problem read nothing, so it leaves every thread as the one before left it.

**Recording**: everything is checked before anything is written, so a refused Sync stores nothing and the script can send it again; the Tool's input schema isn't enforced. A Sync sent in batches counts once: each later batch names the first's id, and must come within 10 minutes of it from a Sync that read LinkedIn, so a later run that sends an old id doesn't count as a batch. A new Sync's id is chosen first, so its messages and Items record it, and the Sync is stored after them.

New messages queue a sort Item for a Conversation not filed yet, or a reply Item for a new message from its Recruiter, and wake the scheduled task. The first Syncs sent no profile links, so a Recruiter filed without one takes the link their thread now comes with; this comes after queueing, so a retried Sync, which skips the messages now held, has only it left to do.

## Gmail Career Syncs

A pass reads every labeled thread Nando doesn't hold, and the held ones with mail since the last finished pass started (ADR 0010). A pass that never finishes doesn't move that, so the next one picks up what it missed.

## Sorting Conversations

Ignoring a thread does every open Item of its Conversation: nothing is left to do for one that isn't about a role.

Filing checks everything before storing a new Recruiter. Once it is filed, a Recruiter with no profile link takes the Conversation's, and a Gmail thread's address is remembered, so the next thread from it is filed to them. A Gmail thread from an address a Recruiter is known by is filed to them when it is added.

A Tool that does an Item tells the scheduled task the run is working. Undoing the Owner's replied mark from the app does the follow_up Item queued for the mark too, as the Owner hasn't sent the reply after all; no run did it, so the run's activity is unchanged.

## Suggested Replies

An answer or late reply answers the Recruiter's newest message. A follow-up answers one of the Owner's messages, or the mark of the current Suggested Reply, which stands for the Owner's message until a Sync brings it. Times compare to the millisecond, as MongoDB keeps them. The Sync that brought the message it answers learns it led to an answer, for its Notification.

## Opportunities

A save checks everything before it stores a new Company: one named that the Tools don't hold, ignoring case. `recruiterId` sent as null clears the Recruiter; left out, it keeps it. A closed Opportunity can't become faded, as it could then be reopened, which only one that went quiet while open may be. Steps are kept by date, then time, one with no time first.

## The tick's rules

At every tick, before the run's work, so the run is woken for what they queue:

**Late Replies**: an answer to a message over 30 days old turns late, and a late_reply Item is queued to rewrite it from the late templates, only if it turned: a reply the run rewrote meanwhile isn't sent back. A follow-up to a message that old is dropped instead: a Late Reply apologises for the Owner's delay, and a follow-up waits on the Recruiter's.

**Fading**: an open Opportunity with no new message in its Recruiter's Conversations and no change through the Tools for 30 days, or, with no Recruiter, only no change, closes as faded.

**Follow-ups**: otherwise, in process or at an offer, each of its Recruiter's Conversations whose last message is the Owner's, from 14 to 30 days old, with no Suggested Reply, gets a follow_up Item: one for each such message, ever, even if no run writes it. Over 30 days the follow-up would be dropped at the next tick. A Suggested Reply the Owner marked replied counts as their last message, sent at the mark, until a Sync brings the real one, which the mark's Item already covers. The Item is added before the message is marked followed up, so it isn't added twice if marking fails.

## Work

`career_list_work` claims up to 5 Items for 15 minutes, oldest first. An Item claimed 3 times whose last claim lapsed is set aside as failed, by the clock, both there and at every tick, and logged: that many runs took it and none did it. At every tick the scheduled task is also woken while Items wait, such as those whose run stopped when the Owner's usage ran out.

## Notifications

**Recruiters waiting**: a Recruiter waits when one of their Conversations has an answer or follow-up Suggested Reply; one whose message is old enough to turn late doesn't count, even before the tick turns it. A Looking Owner hears of them for each Sync of the last 48 hours whose Items are all done or set aside and that led to a new answer, as the run may wait for the Owner's usage to come back. A Not Looking Owner hears on Mondays and Thursdays at 19:00.

**Steps**: at 20:00, each Step on the next Day in an open Opportunity.

**Gmail Career Sync**: when on, at its time, an ask that waits in the Career Talk and wakes a run (ADR 0010).

**Sync problems**: that LinkedIn wants the Owner to log in again is sent once each time, for the first Sync that reported it since the last that read LinkedIn, as the Mac reports it every hour until the Owner logs in. That no Sync read LinkedIn for 36 hours is sent once, for the last one that did; before the first Sync the Module isn't live, so none is missed. Neither is sent after 7 days, well within the 30 Core remembers a sent ID for, so none is sent twice.

## The web app's reads

The Home Card shows the top 3 Opportunities and the Career screen the top 5. Waiting Recruiters are listed once, by their newest message waiting for an answer or follow-up, newest first; Late Replies by the oldest, oldest first. Ties fall back to the Recruiter's id, then the reply, so the list is the same on every request. A Recruiter's page shows each Conversation's last 5 messages, the one with the newest message first.
