# Core's utils

Helpers for Core and the Modules: answering requests, database errors and expiry, clock times, PDFs and CSVs, and waking Claude's scheduled tasks.

## Scheduled tasks (ADR 0006, ADR 0008)

A **ScheduledTask** wakes Claude by calling the API trigger of a cloud scheduled task on claude.ai. Its runs then work through a **Queue**: Word Requests, the Career Module's work, or one Assistant's waiting messages. Each has its own **FireRecord**, under the same rules.

Every fire starts a run, so Nando fires only when work waits and no run would pick it up anyway. It doesn't fire:

- while a run holds some work, as it lists the rest before it stops
- for 10 minutes after a fire (`startingFor`), unless its run has claimed work since, as the run is still starting. After that, a run that never starts stops blocking, such as when the Owner's usage has run out.
- for 2 minutes after a run claimed or finished some work (`betweenWorkFor`), as it lists the queue again before stopping

A run that finds nothing left to claim stops, which ends the last two at once. If the trigger fails, the fire is forgotten, so the next ask or tick tries again.

- **Wake** is for when the Owner, or the Mac, adds work. It only logs errors, so it never fails what was asked for.
- **WakeAtTick** is for work still waiting at a tick. It returns database errors, so Cloud Scheduler retries the tick.

### The trigger

The URL and token are pasted into Secret Manager from claude.ai, so `checkTrigger` trims them and logs at startup what is wrong with them: one is missing, the URL isn't one, or the token has control characters, such as pasted arrow keys. Claude is then never woken. With neither set, as in local development, nothing is logged.

## PDFs (ADR 0008)

Poppler's programs read them: `pdfinfo` counts the pages, `pdftotext` reads the text and `pdftoppm` draws the pages. They run as separate processes, each for at most 30 seconds, so a bad PDF can't crash Nando or hang it. Poppler must be installed, also to run the tests.

## CSVs

Japanese banks write their CSVs in Shift_JIS, and other apps in UTF-8 or UTF-16. The text is always answered in UTF-8. One answer has at most 300 lines, about a month of a bank's movements, and 100,000 bytes, so that long lines don't make it too large. The rest is read in further calls.

## Optional values in MongoDB

A model field that may be missing is a `mo.Option`. The MongoDB driver doesn't know that type: it would store every one as `{}`, losing its value without an error. `WithOptions` gives a database that stores it as a pointer is stored, so older data reads the same. Core's `New` uses it for all of Core's collections. A Module needs it too before its model has a stored `mo.Option`.

With `omitempty`, a `mo.Option` holding a zero value, such as `0`, is left out like None. A pointer to `0` is stored. So leave `omitempty` out where zero means something.

## Errors

A repository answers `ErrNotFound` for what doesn't exist or has expired.
