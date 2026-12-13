# LinkedIn Sync

The script on the Owner's MacBook that hands their new LinkedIn messages to Nando ([ADR 0007](../../docs/adr/0007-linkedin-synced-from-the-owners-mac.md)). It calls no model. It reads LinkedIn with [`stickerdaniel/linkedin-mcp-server`](https://github.com/stickerdaniel/linkedin-mcp-server) (the reader), pinned to `mcp-server-linkedin==4.30.0`, and calls Nando's Tools as a Connector.

## How it works

`launchd` runs `sync.py` every 15 minutes, once when the Owner logs in, and once on wake for the runs the Mac slept through. Each run:

1. Exits quietly if the Mac is in a dark wake, or if Nando can't be reached. The next run tries again. With the lid closed, Power Nap wakes the Mac every 15 to 20 minutes for a few seconds, without its screen, and `launchd` starts the runs it missed then. A run started there carried on in slices of a few seconds over hours: the reader's browser couldn't start without a screen, and the access token expired between checking it and sending it. `pmset -g systemstate` lists `Graphics` only in a full wake. Once a LinkedIn Sync starts the reader, `caffeinate -i` keeps the Mac from sleeping when idle until the run ends. Closing the lid still sleeps it.
2. Asks Nando `career_sync_status`. Nando decides when a LinkedIn Sync is due: at most twice a Day, 6 hours apart, not before 07:00. Nearly every run stops here, without starting the reader.
3. Starts the reader over stdio and calls `get_session_status`. With no LinkedIn session saved, such as after LinkedIn ended the last one, it imports the session of the Owner's Chrome (see Logging in to LinkedIn) and starts the reader again. If Chrome has none, it tells Nando `session_expired` and stops, without asking the reader for anything: with no session, the reader would open a login window.
4. Calls `get_inbox` for the 50 most recent threads. If LinkedIn turns the session away, it imports Chrome's and tries once more, the same way. If Chrome has none, or LinkedIn turns that one away too, it tells Nando `session_expired` and stops.
5. Opens the threads with `get_conversation`, most recent first, at most 30, waiting 3–10 s between them. It skips threads Nando marked ignored. Once a thread Nando holds has nothing newer than what Nando has, it skips the held threads after it too: the inbox is in order of activity, so none of them has anything new either. That holds only if the last LinkedIn Sync read every held thread up to date. One that stopped early, at 30 threads or at a problem, may have taken a newer message from a thread above one it never reached. So when Nando says the newest LinkedIn Sync didn't read through (`readThrough: false`), it opens the held threads after that point as well, up to the 30. Reaching 30 counts as stopping early only when a held thread is left and the LinkedIn Sync hadn't yet reached a held thread with nothing new. Threads Nando doesn't hold are the backlog, which every LinkedIn Sync opens anyway. After a held thread with nothing new, the held threads left are ones that another such LinkedIn Sync would only reach by opening the same 30 again, every LinkedIn Sync. It still opens the threads Nando doesn't hold yet, the backlog an earlier LinkedIn Sync didn't reach, so the backlog fills in about 30 threads a LinkedIn Sync. It keeps only messages since 2025-01-01, and stops at a thread with none: every thread after it is older still. LinkedIn shows times only to the minute, so a second message in the minute of the newest Nando holds looks no newer: when that minute has more than one message, it sends them all again, and Nando stores only those it lacks.
6. Sends the new messages with `career_record_sync`, 10 threads at a time. Every batch after the first names, as `sync`, the LinkedIn Sync the first batch started, so that Nando counts them as one. A LinkedIn Sync with nothing new is recorded too, so that it counts. If it stopped early, at a problem or at 30 threads as above, the first batch (or the empty record) says `stoppedEarly: true`, so that the next LinkedIn Sync reads the held threads this one may not have reached. A problem is sent as a LinkedIn Sync of its own, after the batches, and a LinkedIn Sync that only reports one leaves `readThrough` as it was: it read nothing.

If the reader fails or stops answering, LinkedIn opens another page than the thread asked for, or a thread's page can't be read, the script tells Nando with `problem: other` and the reason, after sending what it had read. Such a LinkedIn Sync doesn't count, so the next run tries again.

The script calls only `get_session_status`, `get_inbox` and `get_conversation`. An allow-list in `sync.py` refuses any other reader Tool before it reaches the reader.

## Installing

On the MacBook, with [`uv`](https://docs.astral.sh/uv/) installed:

1. Log in to LinkedIn with the reader (below). This also installs the reader and its browser.
2. Approve the script as a Connector with `--connect` (below).
3. Install the LaunchAgent:

   ```bash
   ./install.sh
   ```

   It fills in the paths in `app.nando.career-sync.plist`, copies it to `~/Library/LaunchAgents/` and loads it. It runs once straight away, then every 15 minutes. Run it again after moving the folder or updating `uv`. `./uninstall.sh` removes it.

## Logging in to LinkedIn

```bash
uvx mcp-server-linkedin==4.30.0 --login
```

A browser window opens. Sign in to LinkedIn there. The session is saved under `~/.linkedin-mcp/` and stays on the Mac. To see whether LinkedIn still accepts it:

```bash
uvx mcp-server-linkedin==4.30.0 --status
```

When LinkedIn ends the session, the LinkedIn Sync imports a new one from the Owner's **Chrome**, if Chrome is signed in to LinkedIn, and reads the inbox with it in the same run. Nothing is asked of the Owner, so `--login` is needed only when Chrome is signed out too. Then the LinkedIn Sync tells Nando, the Owner gets the "Log in to LinkedIn again" Notification, and logs in the same way. The reader may also open a LinkedIn login window by itself when LinkedIn turns a session away. Signing in there works too.

The LinkedIn Sync imports with the reader's one-shot command, at most once a LinkedIn Sync:

```bash
uvx mcp-server-linkedin==4.30.0 --import-from-browser chrome
```

What it does, from the reader's code:

- It reads only Chrome, never another browser, which might hold another LinkedIn account. It has no option for a Chrome profile: with several, it takes the one whose LinkedIn session was used most recently.
- It copies Chrome's LinkedIn cookies into `~/.linkedin-mcp/`, checks them against the feed, and leaves Chrome as it is. Both then hold the same LinkedIn session, from the same address. If LinkedIn ends it, both are signed out.
- It runs once and exits: `0` when it imported a session LinkedIn accepts, `1` otherwise, and its output goes to the log. It never opens a login window. When it fails, it puts back the session it replaced.
- To decrypt Chrome's cookies, it reads "Chrome Safe Storage" from the Keychain. macOS may ask once: choose **Always Allow**. The reader gives up after 10 seconds when the Keychain doesn't answer, which can happen when run from `launchd`. The LinkedIn Sync then reports `session_expired`, and the next run tries again. Watch the first import in the log.
- It reads most reliably with Chrome closed. With Chrome open, an import may fail, and the next run tries again.

The reader's own auto-import stays off (`--no-auto-import`): when it fails, the reader falls back to opening a login window.

## `--connect`

```bash
uv run --script sync.py --connect
```

It registers the script with Nando, opens the browser on Nando's consent page, where the Owner approves it with a Passkey, and waits for the browser to come back to `http://127.0.0.1:8765/callback`. The tokens are kept in the login Keychain (service `app.nando.career-sync`), or, if `launchd` can't reach the Keychain, in `~/.nando/career-sync.json`, readable only by the Owner. The access token lasts an hour. Each run is a new process, so before refreshing it, the script reads Nando's OAuth metadata (`/.well-known/oauth-authorization-server`) for the token endpoint (`/oauth/token`): the MCP SDK reads it only on the way to the browser. If Nando can't serve it, the run logs so, keeps the tokens, and the next run tries again. The script refreshes the access token 5 minutes before it expires. If Nando turns a token away anyway, it refreshes it and tries once more before asking for `--connect`: the SDK alone would go straight to the browser. If the answer to a refresh is lost, as when the Mac sleeps mid-request, the next run sends the old refresh token again, and Nando answers it once more rather than removing the Connector, as long as the tokens it sent were never used (`internal/core/API.md`). The Connector appears in Nando's Settings like any other. Removing it there cuts the script off, and the log then says to run `--connect` again.

## Keeping Claude Code away from the reader's writing Tools

If the reader is ever added to Claude Code on the Mac, deny its writing Tools in `~/.claude/settings.json`. `linkedin` is the name the reader was given in Claude Code's MCP settings. Use that name if it's different:

```json
{
  "permissions": {
    "deny": [
      "mcp__linkedin__send_message",
      "mcp__linkedin__reply_to_conversation",
      "mcp__linkedin__archive_conversation",
      "mcp__linkedin__connect_with_person",
      "mcp__linkedin__dismiss_job"
    ]
  }
}
```

## Reading the log

`launchd` writes the script's output to `~/Library/Logs/nando-career-sync.log`. Open it in Console.app, or:

```bash
tail -n 50 ~/Library/Logs/nando-career-sync.log
```

Most runs log `No Sync is due.` A LinkedIn Sync logs how many threads it opened and sent, and how many new messages Nando stored. `WARNING` lines are problems also sent to Nando. `ERROR` lines are runs that failed before reaching Nando, such as `run sync.py --connect`, or that lost the connection to it, as can happen just after a wake. Only the first needs the Owner. `The Mac is in a dark wake` lines are runs skipped while the Mac slept. To run one by hand: `launchctl kickstart gui/$(id -u)/app.nando.career-sync`.

## The reader, as checked at 4.30.0

Read from the source of `mcp-server-linkedin` 4.30.0. When updating the reader, read its source again, change `READER` in `sync.py` and the commands above, and update this section.

- **Its Tools.** It offers 25 Tools. Five of them write: `send_message`, `reply_to_conversation`, `archive_conversation`, `connect_with_person` and `dismiss_job`.
- **`get_session_status`** reads only the files on the Mac, never LinkedIn. It answers `{"session": {"stored", "profile", "cookies"}, ...}`. An expired session still reads `stored: true`. Only a Tool that opens LinkedIn finds out.
- **An expired session.** `get_inbox` and `get_conversation` then answer with an error whose `_meta["linkedin.dev/error"].code` is `auth_required`. The reader keeps its error codes stable, unlike its messages. It also moves the dead session aside, so `stored` is `false` from then on, and opens a login window.
- **`get_inbox`** takes only `limit`, 1–50, and has no paging. It lists the most recent threads, after at most 5 scrolls, so **it can't reach back to 2025-01-01** on a busy inbox. A LinkedIn Sync reads what the 50 most recent threads hold. It answers `{"url", "sections": {"inbox": text}, "references": {"inbox": [...]}}`. Each thread is a reference `{"kind": "conversation", "url": "/messaging/thread/<id>/", "text": "<the other person's name>"}`. No reference gives a date. To find thread IDs, it clicks each row, which marks threads as read on LinkedIn.
- **`get_conversation(thread_id)`** doesn't check that LinkedIn opened that thread, so the script compares the answer's `url` with it. It answers `{"url", "sections": {"conversation": text}, "references": {"conversation": [...]}}`. The text is the page's text, from the line after the conversation's header to the compose box. The references are links to the people in it, `{"kind": "person", "url": "/in/<id>/", "text": ...}`, the Owner included. It gives **no message IDs**, so the script sends none, and Nando tells messages apart by sender, time and text. It scrolls up only three times, so a long thread's oldest messages may be missing. Opening a thread marks it as read.
- **Thread IDs** look like `2-<base64url>==`. A thread's URL is `https://www.linkedin.com/messaging/thread/<id>/`, with `=` written as `%3D`.
- **Rate limits.** The reader doesn't pace itself. A rate-limited page gives the code `rate_limited`.
- **Started for a LinkedIn Sync** with `--no-auto-import --login-inline-wait 0`, so it never imports a session by itself or waits on a login (the LinkedIn Sync imports Chrome's with `--import-from-browser chrome`), and with `LINKEDIN_MCP_REMOTE_TOOLS=off` and `LINKEDIN_MCP_CHECK_FOR_UPDATES=off`, so it fetches no remote Tool catalog and adds no update notes to answers.

### Reading a conversation's text

`parse_conversation` follows LinkedIn's messaging page as the first LinkedIn Sync found it, on 2026-11-16 (#94). `test_parse.py` copies its layout from real threads, with names and text made up:

```
Visit my website
OCT 13
Jane Recruiter sent the following messages at 4:43 PM
View Jane’s profile
Jane Recruiter  (She/Her)  4:43 PM

Would you have any feedback?

OCT 15
Sam Owner sent the following message at 10:15 AM
View Sam’s profile
Sam Owner   10:15 AM

Hello Jane!
```

- **Each message** starts with its own sender line: the name, the pronouns if they show them, and the time, two spaces or more apart. It comes right under a link to their profile: `View <first name>’s profile`, or `View Chris’ profile` for a name ending in s. A message from the other person's name, as the inbox gives it, is theirs, and any other is the Owner's. The two names may differ by a reading in brackets, an emoji or a title, so one only has to start the other, compared without case or width.
- **A day heading**, in capitals, comes when the Day changes, right before a message, and never straight after a message's text: `TODAY`, `YESTERDAY`, a weekday, `OCT 13` (this year, or last year if that is still to come), `OCT 23, 2025`. A message saying just "Monday", or ending in "FRIDAY", stays as it is.
- **A group heading** for screen readers, `<name> sent the following message(s) at <time>`, comes only when the sender changes, right above the profile link. A follow-up on a later Day has just a day heading and its own sender line. A line in a message's text that only looks like one of these stays in the text.
- **Under a message**, the Owner's reaction (`Remove reaction`, the emoji, a count) isn't part of its text. Anything after it is. An attachment's name, size and `Download` are too. A message with no text on the page, such as an image, reads `(no text)`. An InMail starts with its subject line, right under the sender line, and ends with LinkedIn's quick replies (`Reply to conversation with “Yes, interested...”` and the reply), which aren't part of its text.
- The time is in the Mac's time zone. Messages above the first day heading are left out, as their Day is unknown.
- **The references** link to the people in the thread under labels such as `Open Jane Recruiter’s profile`. The other person's profile is the one whose label names them, matched as their sender line is.

**Ads** are listed among the threads too: Sponsored Messages (InMail ads), whose text starts with `Sponsored`, and LinkedIn's own offers of Premium, which start with `LinkedIn Offer`. An ad has no sender lines, so a LinkedIn Sync sends it to Nando whole, as one message from the other person at the start of the Day it names. Every LinkedIn Sync sends it alike, so Nando stores it once. The cloud run ignores it, unless it advertises a role for the Owner, and an ignored ad isn't opened again. An ad with nothing new doesn't end a LinkedIn Sync, since LinkedIn keeps ads near the top of the inbox, out of order.

**If LinkedIn changes the page**, the script reads no messages from a thread and tells Nando `problem: other`, "couldn't read the messages of LinkedIn thread …", instead of sending nothing. Then compare a thread's text (`get_conversation` from Claude Code, with the deny rules above) with the tests in `test_parse.py`, and fix `parse_conversation` with a test first.

## Tests

```bash
uv run --project scripts/career-sync pytest scripts/career-sync
```

They run `run_sync` against fake MCP servers for Nando and the reader (`fakes.py`), whose answers follow the reader at 4.30.0 as above. `test_auth.py` runs the Connector's OAuth against a fake of Nando's endpoints, from `--connect` to a later run that refreshes the access token. `NandoAuth` leans on the internals of `mcp` 2.3.0 (`_initialize`, `_refresh_token` and its context): when updating the SDK, run these tests and read its `oauth2.py` again. CI runs them on PRs that touch this folder.
