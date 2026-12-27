# Courses remember which Lessons the Owner completed

The Owner's courses (ADR 0023) are static pages, so nothing records that a Lesson was done: its score is gone on a reload, and missed questions stay in one browser. The Owner wants each course page to show which Lessons they completed, the same on their iPhone, iPad and Mac. So Nando gets a **Courses** Module that keeps the Completed Lessons, and the lesson pages at `learning.<domain>` read and change them with the Owner's Session. Grilled with the Owner.

## Decisions

- **Only completion, in every Course.** Each Lesson on a Course's page gets a circle, filled once the Lesson is completed. Nando keeps the Course, the Lesson and when it was first completed; that date is not shown. Scores and missed questions are not sent.
- **A Lesson completes by itself once every question in it has been answered**, whatever the score. Its puzzles and practice screens don't count.
- **The Owner can also tap a circle** to complete a Lesson or undo it. That covers the Lessons done before this, and mistakes.
- **A Course is completed while all its Lessons are.** The courses' home page marks it. The page works this out from the Lessons that the Course's page lists at that moment, and Nando keeps nothing about it. So a new Lesson makes the Course incomplete again by itself, and completing that Lesson marks it again.
- **A changed Lesson stays completed.** Nando knows a Lesson by its Course's folder and its file name, so a Lesson's file is never renamed.
- **An unfinished Lesson keeps its answers in that browser**, so a reload doesn't start it over. Once every question is answered it opens empty again, for practice.
- **Signed out or offline, the browser keeps what changed** and sends it the next time a course page or Lesson opens with a Session. Every visitor sees the circles; without a Session theirs stay in their browser.
- **Signing in is a link to the web app's sign-in page.** The Owner goes back to the course page themselves. It happens about once per browser, since a Session renews on use (ADR 0002).
- **Lesson pages reach only Courses.** Nando answers their origin under `/api/courses/` and nowhere else, and a Passkey can't be used from it.
- **Nando refuses to change anything for an origin it doesn't know.** `learning.` and `api.` are the same site, so the Session cookie already goes along with a lesson page's requests. CORS only hides the answers: a `POST` that needs no preflight was carried out. A request under `/api/` that could change something and names an origin that isn't allowed there now gets 403.

## Considered Options

- **Adding `learning.` to `ALLOWED_ORIGINS`**: rejected. That list opens the whole API and Passkeys (ADR 0002), and the courses' repo is public and has fewer checks than Nando's.
- **A key pasted into each browser**: rejected. It is one more secret to keep, and the Session already covers `learning.`.
- **Telling Claude "done"**: rejected. The page can record it with no step to remember.
- **A "Done" button or a minimum score**: rejected. A button is forgotten, and a low score still means the Lesson was done.
- **Keeping Completed Lessons in Core**: rejected. Core knows nothing about any one topic.

## Consequences

- Courses is the first Module with no part in the web app: no screen, Home Card or Settings Section. It has no Tools, Notifications or Assistant either. Each can be added without changing what is stored.
- This amends ADR 0023: the site stays public and static, but its pages now call `api.<domain>`.
- The lesson pages find the API from their own address (`learning.` becomes `api.`), so a copy opened anywhere else keeps everything in the browser.
- `LEARNING_ORIGIN` names the lesson pages' origin. Without it they can't reach Nando.
- Nando keeps the origin check apart from `ALLOWED_ORIGINS`, so a caller that names no origin (a Sync Key, Telegram, Cloud Scheduler, a Connector) is unaffected.
- The weekly backup includes the `courses` database.
