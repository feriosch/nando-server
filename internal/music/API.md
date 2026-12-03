# Music API

The Music Module helps the Owner learn songs to sing at karaoke in Japan, with Japanese friends or with foreigners ([ADR 0022](../../docs/adr/0022-music-suggests-songs-and-keeps-spotify-playlists.md)). The Music Assistant reads and writes everything through the Module's [Tools](#tools), over the Owner's Connector. The web app reads Music and makes the Owner's taps on Songs through the [routes](#routes) under `/api/music/`, which, like all of `/api/`, need a valid Session cookie (see [Core's API](../core/API.md)): the web app is for tapping, and typing goes to the Music Assistant. Errors are a status code with a short plain-text message.

Nando never holds a song's lyrics, and nothing here quotes one.

## Settings

One document:

```json
{
  "learningLimit": 15,
  "mixTargets": {
    "languages": {"en": 40, "ja": 40, "es": 20},
    "classicShare": 70
  },
  "tasteProfile": {
    "text": "Likes big choruses; skips slow ballads.",
    "updatedAt": "2026-12-03T12:00:00Z"
  },
  "songHunt": {"enabled": false, "cadence": "weekly", "weekday": "thursday", "time": "20:00"},
  "spotify": {
    "connected": true,
    "connectedAt": "2026-12-03T12:00:00Z",
    "lastSync": {"at": "2026-12-03T12:00:05Z", "ok": true, "error": ""}
  }
}
```

- `learningLimit`: how many Songs at Learning hold back a Song Hunt, 1 to 100: 15 until changed. At or over it, a Hunt brings at most 2 Songs; at 1.5 times it, none is asked for.
- `mixTargets`: the shares Song Hunts aim for across the Songs the Owner kept, as running totals rather than per Hunt.
  - `languages`: a whole percentage for English (`en`), Japanese (`ja`) and Spanish (`es`), each 0 to 100, adding up to 100: 40, 40 and 20 until changed. A save that sends them replaces all three, and a language left out is 0.
  - `classicShare`: the Classic percentage, 0 to 100, Trending being the rest: 70 until changed.
- `tasteProfile`: the Music Assistant's summary of what the Owner likes and doesn't in music, read by every Song Hunt. `text` is at most 4,000 characters, empty until written. `updatedAt` is when the text last changed, `null` until it first does: Nando sets it, and a save that sends the same text leaves it.
- `songHunt`: whether, and when, Nando asks the Music Assistant for a [Song Hunt](#song-hunts). Off until the Owner has the Assistant turn it on.
  - `enabled`: `false` until changed.
  - `cadence`: `weekly` (the default) or `fortnightly`, which skips the week after a finished Song Hunt.
  - `weekday`: a weekday's lowercase name, `thursday` until changed. `time`: `HH:MM` on the hour or half hour in the Owner Time Zone, `20:00` until changed.
  - A save that sends `songHunt` changes only the fields it gives, and must give at least one.
- `spotify`: how Nando stands with the Owner's Spotify (see [Spotify](#spotify)), which only connecting and disconnecting change: a save never takes it. It never carries a token.
  - `connected`: whether Nando holds the Owner's Spotify tokens. `connectedAt`: when the Owner last connected, `null` while not connected.
  - `lastSync`: how the last [Playlist Sync](#the-playlist-sync) went, `null` before the first: when it ran (`at`), whether it went well (`ok`), and why not (`error`, `""` when it did).

## Songs

A Song is a song the Owner may learn to sing at karaoke. Its Song Notes are the Music Assistant's own words about it, in English, with only short quotes:

```json
{
  "id": "6650c0ffee0000000000abcd",
  "title": "夜明けの作り話",
  "titleReading": "よあけのつくりばなし",
  "artist": "架空バンド",
  "language": "ja",
  "kind": "classic",
  "crowd": "both",
  "karaoke": {"dam": true, "joysound": null},
  "links": {
    "spotifyTrackId": "4uLU6hMCjMI75M1A2tKUQC",
    "youtubeUrl": "https://youtu.be/madeup0001",
    "geniusUrl": null
  },
  "notes": {
    "gist": "A made-up anthem everyone sings at the end of the night.",
    "chorus": [{"quote": "作り話の夜明け", "meaning": "the dawn of a story we made up"}],
    "verse": null,
    "japanese": "作り話 (つくりばなし): a made-up story."
  },
  "progress": "learning",
  "skip": null,
  "source": "owner",
  "huntId": null,
  "addedAt": "2026-12-03T12:00:00Z",
  "progressAt": "2026-12-03T12:00:00Z",
  "decidedAt": "2026-12-03T12:00:00Z"
}
```

- `title` and `artist` are needed. `titleReading` is the kana or romaji reading of a Japanese title, or `null`.
- `language`: `en`, `ja` or `es`. `kind`: `classic`, a song everyone knows and keeps knowing, or `trending`, on this month's charts. `crowd`, who sings along: `japanese`, `international` or `both`.
- `karaoke`: whether the Song is on DAM and on JOYSOUND, `null` while unchecked. **Karaoke Availability**: a Suggested Song in `en` or `ja` must have `dam` or `joysound` `true`. A Song the Owner added, or one in `es`, needn't.
- `links`, each `null` for none:
  - `spotifyTrackId`, the bare 22-character ID of the Song's Spotify track. A Tool takes it as the ID, a `spotify:track:` URI or an `open.spotify.com/track/` URL, and keeps the ID.
  - `youtubeUrl`, an `https` URL on `youtube.com` or `youtu.be`, and `geniusUrl`, one on `genius.com`.
- `notes`, the Song Notes:
  - `gist`: what the Song is about, and why everyone knows it; at most 1,500 characters.
  - `chorus`: 1 to 12 `{quote, meaning}`, what each chorus line means. A `quote` points to the line with a few of its words, at most **40 characters**, never the line in full when it is longer.
  - `verse`: one `{quote, meaning}` highlight, or `null`.
  - `japanese`: only for a `ja` Song, the chorus's readings and grammar, at most 1,500 characters, or `null`.
- `progress`: `suggested` (in the Inbox), `learning` (kept), `chorus` (the Owner can sing the chorus), `full` (the whole song) or `skipped`.
  - `skip`, only while Skipped, else `null`: `reason`, the Skip Reason (`not_my_vibe`, `too_hard`, `nobody_sings` or `other`), or `null` when the Owner skipped without one; `note`, what the Owner said about an *other* Skip, `""` for none; and `askedAt`, when the Music Assistant asked about it, `null` until it does.
  - The Music Assistant moves a Song to `skipped` only with a Skip Reason; the Owner's Skip tap may leave it out. Leaving `skipped` clears `skip`.
  - A change to a Song is saved only while its Progress is still the one it was read at, so a Tool and a tap at the same moment never undo each other: the later one is refused, and changes nothing. A tap saves only the Progress and what moves with it, so a Tool's change to the Song's other fields meanwhile is kept.
- `source`: `hunt` for a Song the Music Assistant suggested, or `owner` for one the Owner asked for. `huntId` is the [Song Hunt](#song-hunts) that suggested it, `null` for one the Owner asked for, or one suggested outside a Song Hunt.
- `addedAt`; `progressAt`, when the Progress last changed; and `decidedAt`, when the Song first left Suggested, `null` until it does: set once, however the Progress moves after.
- **No duplicates**: two Songs never share a title and artist, compared in NFKC, in lower case, and without punctuation, symbols (such as `~` and `♪`) or spaces. Adding or changing a Song to one Nando has already is refused with that Song's `id` and Progress.

Nando never holds a Song's lyrics.

## Routes

### `GET /api/music/settings`

`200`: the [settings](#settings), for Music's Settings Section, which only shows them: the Music Assistant changes them.

### `GET /api/music/home-card`

`200`: the Music Home Card.

```json
{"suggested": 4, "learning": 2, "karaoke": 18, "nextHunt": "2026-12-10T11:00:00Z"}
```

How many Songs are `suggested` (in the Inbox) and `learning`, and how many are in the Karaoke List (`chorus` and `full`). `nextHunt` is when Nando next asks for a [Song Hunt](#the-ask), an RFC 3339 time in UTC, by the ask's rules as things stand now: `null` while Song Hunts are off, or while Learning holds them back.

### A Song's summary

The lists answer each Song as a summary, without its Song Notes:

```json
{
  "id": "6650c0ffee0000000000abcd",
  "title": "夜明けの作り話",
  "titleReading": "よあけのつくりばなし",
  "artist": "架空バンド",
  "language": "ja",
  "kind": "classic",
  "crowd": "both",
  "progress": "chorus",
  "links": {"spotifyTrackId": "4uLU6hMCjMI75M1A2tKUQC", "youtubeUrl": null, "geniusUrl": null},
  "karaoke": {"dam": true, "joysound": null}
}
```

The fields are the [Song](#songs)'s.

### `GET /api/music/inbox`

`200`: a list of the summaries of the `suggested` Songs, oldest first.

### `GET /api/music/learning`

`200`: a list of the summaries of the `learning` Songs, the longest at Learning first.

### `GET /api/music/karaoke?crowd=`

`200`: the Karaoke List, the summaries of the `chorus` and `full` Songs grouped by language. Each language is there, `[]` when it has none:

```json
{"en": [], "ja": [{"id": "6650c0ffee0000000000abcd", "title": "夜明けの作り話", "...": "..."}], "es": []}
```

- `crowd`, optional: `japanese` lists the Songs for the `japanese` and `both` Crowds, and `international` those for `international` and `both`. Without it, every one is listed; any other `crowd` is `400`.
- Within a language, `full` Songs come before `chorus` ones, each by title, or by its `titleReading` for a title that has one.

### `GET /api/music/songs/{id}`

`200`: the whole [Song](#songs), with its Song Notes. `404` if there is no such Song.

### `POST /api/music/songs/{id}/decision`

The Owner decides a Suggested Song.

```json
{"decision": "skip", "skipReason": "too_hard"}
```

- `decision`: `keep` moves the Song to `learning`, `known` (Already know it) to `chorus`, and `skip` to `skipped`.
- `skipReason`, optional and only with `skip`: `not_my_vibe`, `too_hard`, `nobody_sings` or `other`.
- Sets `progressAt`, and `decidedAt`, to now.

`200`: the Song. `400` for a body that isn't a decision as above, `404` for no such Song, and `409` for a Song that isn't `suggested` (already decided), or moved meanwhile.

### `POST /api/music/songs/{id}/progress`

The Owner moves a Song at Learning, Chorus or Full up a step, or back down to undo a wrong tap.

```json
{"progress": "chorus"}
```

`progress` is `learning`, `chorus` or `full`; moving to the Progress the Song has changes nothing. `200`: the Song. `400` for any other `progress`, `404` for no such Song, and `409` for a Song that is `suggested` or `skipped`, or moved meanwhile.

## Spotify

Nando keeps two private playlists in the Owner's Spotify, through the Spotify Web API, and makes them match the Songs: the **Inbox Playlist** ("Nando Inbox"), with every Suggested Song, and the **Karaoke Playlist** ("Nando Karaoke"), with every Learning, Chorus or Full Song. A Song without a `spotifyTrackId`, or Skipped, is in neither. Changes go one way, from Nando to Spotify: a change made in Spotify is undone at the next sync.

Nando's Spotify app is in Development Mode, which works only while its owner has Spotify Premium. Its client ID and secret come from `SPOTIFY_CLIENT_ID` and `SPOTIFY_CLIENT_SECRET`: without either, connecting sends the Owner back to `?spotify=failed`, and no sync runs or calls Spotify.

### `GET /api/music/spotify/connect`

The web app's Connect button opens it as a page, not a fetch. `302` to Spotify's consent page (`/authorize`) with `response_type=code`, the app's `client_id`, the callback's `redirect_uri` and the scope `playlist-read-private playlist-modify-private`, and a random `state` that Nando keeps, by its hash, for 10 minutes. `302` to `<web app>/settings?spotify=failed` without the Spotify app.

### `GET /api/music/spotify/callback?code=&state=`

Where Spotify sends the Owner back. It is a top-level browser redirect, so the Session cookie comes along: without a Session, `401`.

- The `state` is used once, whatever the outcome, and only within its 10 minutes.
- With a good `state` and a `code`, Nando exchanges the code at Spotify's `/api/token`, with the app's credentials in HTTP Basic auth, and keeps the refresh token, the access token and its expiry in the settings document, under `spotify`.
- Then it runs a Playlist Sync, which creates either playlist Nando holds no ID for, or whose ID Spotify answers `404` for: private, and described as kept by Nando.
- `302` to `<web app>/settings?spotify=connected`; or, for an unknown, used or expired `state`, a denied consent (`error=access_denied`) or a failed exchange, to `?spotify=failed`. A failed sync still connects: `lastSync` says what went wrong.
- `302` to `?spotify=failed` without the Spotify app.

### `POST /api/music/spotify/disconnect`

Forgets the tokens: no sync runs until the Owner connects again. The playlists stay in Spotify, and Nando keeps their IDs, to use again on the next connect. `204`.

### The Playlist Sync

- **What it does**: it reads each playlist with `GET /playlists/{id}/items`, 50 items a page through all of it, removes what shouldn't be there with `DELETE /playlists/{id}/items` and adds what's missing with `POST /playlists/{id}/items`, at most 100 tracks a request. A track there twice is removed, then added once. The order isn't kept.
- **When**:
  - in the background, after any Song change that touches the playlists: an add, a Progress change by a tap or a Tool, a change of `spotifyTrackId`, or a delete. The tap or Tool answers without waiting. Changes made while a sync runs lead to one more after it;
  - at the tick, once a day, and at every tick while the last sync failed, or while a Song change is left unsynced because its background sync never finished (Nando counts those changes in the settings document). It never fails the tick;
  - when the Music Assistant asks for one with `music_sync_playlists`, and after connecting.
- One sync runs at a time, for at most 30 seconds, and records how it went in `lastSync`.
- **Tokens**: the access token is refreshed when it is within a minute of its expiry. A refresh Spotify answers with `invalid_grant` disconnects Nando, with `lastSync.error` saying to connect Spotify again.
- **Errors**, in `lastSync.error`:
  - a `403` is "Spotify refused: is the Owner's Premium active?";
  - a `429` is tried once more after its `Retry-After`, if that is at most 30 seconds; else the sync gives up until the next one;
  - any other answer names its status and request. No error carries a token.

## Song Hunts

A Song Hunt is one pass in which the Music Assistant finds new Songs and adds them as Suggested, with their Song Notes. The first is the Starter Hunt, about 20 essential Classics; after it, 3 to 5 Songs a Hunt.

### The ask

Nando asks for a Song Hunt with a Notification that asks for work in the Music chat ([ADR 0009](../../docs/adr/0009-gmail-for-the-core-assistant.md)), as Travel asks for its Weekly Fare Check: titled "🎤 Song Hunt", at `songHunt`'s `weekday` and `time` in the Owner Time Zone, at most once a week, waiting in the Music Talk and waking a run of the Assistants' scheduled task. It isn't asked:

- while `songHunt.enabled` is `false`;
- when the `cadence` is `fortnightly` and a Song Hunt finished, not as failed, in the 13 days before;
- when the Songs at `learning` number at least 1.5 times the `learningLimit`, rounded up: the Owner has more than enough to learn.

The Owner may also ask for a Song Hunt in the chat, at any time.

### The record

Each Song Hunt leaves a record in `song_hunts`, so the next reads from the last:

```json
{
  "id": "6650c0ffee0000000000beef",
  "kind": "scheduled",
  "starter": false,
  "startedAt": "2026-12-03T11:00:00Z",
  "finishedAt": "2026-12-03T11:20:00Z",
  "failed": false,
  "plan": {"min": 3, "max": 5, "onlyBothClassics": false},
  "songIds": ["6650c0ffee0000000000abcd"],
  "summary": "Three made-up Classics, one for both Crowds.",
  "errors": [],
  "askedOther": []
}
```

- `kind`: `scheduled`, for Nando's ask, or `asked`, for one the Owner asked for in the chat.
- `starter`: whether it is the Starter Hunt: no Song Hunt had finished with at least one Song when it started.
- `plan`, how many Songs Nando told it to bring, `min` to `max`:
  - 18 to 22 for the Starter Hunt;
  - else 3 to 5;
  - else, when the Songs at `learning` have reached the `learningLimit`, 1 to 2 with `onlyBothClassics`: Classics for the `both` Crowd only.
- `songIds`: the Songs it added, in order, with `music_add_song`'s `huntId`.
- `finishedAt`, `null` until it finishes. `summary`, `errors` and `askedOther` (the Songs Skipped as *other* the run asked the Owner about) are what `music_finish_hunt` sent.
- `failed`: a Song Hunt never finished, closed when another started 2 hours or more after it, with `finishedAt` set then and why among its `errors`. A failed Hunt never counts as finished.
- At most one Song Hunt is unfinished at a time. A start within 2 hours of an unfinished one is refused.

## Tools

Each Tool answers JSON. A Tool refuses what it can't do with a message saying why, and changes nothing.

### Look up (`readOnlyHint`)

| Tool | Arguments | What it does |
| --- | --- | --- |
| `music_get_settings` | none | Answers the settings |
| `music_get_song` | `id` | Answers the [Song](#songs), with its Song Notes |
| `music_list_songs` | `progress` (a list), `language`, `crowd`, `kind`, `query`, `limit` | Answers `{songs: [...]}`: summaries of the Songs without their `notes`, newest Progress first. Each filter given narrows the list: `progress` to any of its values, and `query` to the Songs with it in the title, its reading or the artist, whatever its case. At most `limit`, 1 to 200, 50 by default |
| `music_list_hunts` | `limit` | Answers `{hunts: [...]}`: the latest [Song Hunts](#the-record)' records, newest first, so the Music Assistant reads what it did. At most `limit`, 1 to 50, 10 by default |

### Write

| Tool | Arguments | What it does |
| --- | --- | --- |
| `music_save_settings` | `learningLimit`; `mixTargets` `{languages, classicShare}`; `tasteProfile` `{text}`; `songHunt` `{enabled, cadence, weekday, time}` | Changes the settings. Only the fields sent change, within `mixTargets` too, and at least one must come. Refuses the whole save if any field is wrong or not a setting. Answers the settings |
| `music_add_song` | the [Song](#songs)'s `title`, `titleReading`, `artist`, `language`, `kind`, `crowd`, `karaoke`, `links` and `notes`; `progress`; `huntId` | Adds a Song. `progress` is `suggested` (the default), with `source: hunt`, or `learning`, with `source: owner`, decided now. With `huntId`, only `suggested`: the Song's `huntId` is that Song Hunt, and it joins the Hunt's `songIds`; a finished or unknown Hunt is refused. Refuses a duplicate with the Song kept's `id` and Progress, and anything that breaks a rule of Songs. Answers the Song |
| `music_update_song` | `id`; the fields that change; `progress`; `skip` `{reason, note}` | Changes the Song. Within `karaoke` and `links` only the fields sent change, a link sent as `""` taken out; `notes` are replaced whole. Moving to `skipped` takes `skip.reason`, and moving away clears `skip`; `skip` is refused for a Song not Skipped. Refuses the whole change if any field is wrong, or if the Song's Progress changed since it was read, by a tap in the web app. Answers the Song |
| `music_start_hunt` | `kind` (`scheduled` or `asked`) | Starts a [Song Hunt](#song-hunts), first closing as failed an unfinished one 2 hours old or more; refuses while a younger one is unfinished. Answers what the run reads: see [below](#music_start_hunt) |
| `music_finish_hunt` | `id`, `summary`, `errors`, `askedOther` | Finishes the unfinished Song Hunt `id`. `askedOther` are the ids of the Songs Skipped as *other* the run asked the Owner about, each one of the start's `otherSkips`: their `skip.askedAt` is set to now, so they are never asked about again; an answer is kept through `music_update_song`'s `skip.note`. Refuses a finished or unknown Hunt, and an `askedOther` id that isn't a Song Skipped as *other* never asked about. Answers the Hunt |
| `music_sync_playlists` | none | Runs a [Playlist Sync](#the-playlist-sync) now, and answers `lastSync` `{at, ok, error}`. Refuses while Nando has no Spotify app, or isn't connected |

#### `music_start_hunt`

```json
{
  "id": "6650c0ffee0000000000beef",
  "starter": false,
  "lastFinished": {"id": "6650c0ffee0000000000feed", "kind": "scheduled", "...": "..."},
  "plan": {"min": 3, "max": 5, "onlyBothClassics": false},
  "learning": 3,
  "learningLimit": 15,
  "mix": {
    "targets": {"languages": {"en": 40, "ja": 40, "es": 20}, "classicShare": 70},
    "kept": {"en": 10, "ja": 6, "es": 2, "classic": 14, "trending": 4}
  },
  "tasteProfile": "Likes big choruses; skips slow ballads.",
  "otherSkips": [{"id": "6650c0ffee0000000000abcd", "title": "夜明けの作り話", "artist": "架空バンド"}]
}
```

- `id`: the new Song Hunt's, for `music_add_song`'s `huntId` and `music_finish_hunt`.
- `starter` and `plan`: as the [record](#the-record) keeps them.
- `lastFinished`: the [record](#the-record) of the Song Hunt that finished last, not as failed, or `null`.
- `learning`: how many Songs are at `learning`; `learningLimit`, the setting.
- `mix`: the Mix Targets, and `kept`, how many Songs at `learning`, `chorus` or `full` there are in each language and of each kind, `0` for none.
- `tasteProfile`: the Taste Profile's text.
- `otherSkips`: the Songs Skipped as *other* never asked about (`skip.askedAt` `null`), the longest Skipped first, for the run to ask the Owner what put them off.

### Destructive (`destructiveHint`)

| Tool | Arguments | What it does |
| --- | --- | --- |
| `music_delete_song` | `id` | Deletes the Song for good, only to undo a mistake such as the wrong song, on the Owner's yes. Answers `{deleted: id}` |

## Database

The `music` database holds `settings`, one document, which also holds the Spotify tokens and the playlists' IDs under `spotify`; `songs`, with a unique index on each Song's normalized title and artist (`key`) and one on `progressAt`; `song_hunts`, the [Song Hunts](#the-record), with a unique index that keeps at most one unfinished (`open`); and `spotify_states`, the hash of each connect's `state`, which MongoDB deletes once it expires.
