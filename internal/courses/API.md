# Courses API

The Courses Module remembers which Lessons of their courses the Owner completed ([ADR 0024](../../docs/adr/0024-courses-remember-completed-lessons.md)). The lesson pages at `learning.<DOMAIN>` are its only client: they call it with `credentials: "include"` from `LEARNING_ORIGIN`, which reaches nothing else in Nando. Like all of `/api/`, it needs a valid Session cookie (see [Core's API](../core/API.md)). Errors are a status code with a short plain-text message.

A `{course}` is its folder's name in the courses' repo, such as `nisa-investing`, and a `{lesson}` its file's name without `.html`, such as `0001-nisa-is-a-box`. Each is 1 to 100 lowercase letters, digits and hyphens, or the answer is `400`. Nando doesn't know which ones exist.

## `GET /api/courses/{course}/completed-lessons`

`200`: the Course's Completed Lessons, by Lesson name; `[]` for a Course with none.

```json
[{ "lesson": "0001-nisa-is-a-box", "completedAt": "2026-12-27T12:00:00Z" }]
```

## `PUT /api/courses/{course}/completed-lessons/{lesson}`

```json
{ "completedAt": "2026-12-27T12:00:00Z" }
```

`204`: the Lesson is completed. The page sends the time because it may have been offline or signed out since. A Lesson completed more than once keeps the earliest time, and a time in the future is kept as now. `400`: `completedAt` is missing or isn't a time.

## `DELETE /api/courses/{course}/completed-lessons/{lesson}`

`204`: the Lesson isn't completed, whether or not it was.
