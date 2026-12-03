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
  }
}
```

- `learningLimit`: how many Songs at Learning hold back a Song Hunt, 1 to 100: 15 until changed. At or over it, a Hunt brings at most 2 Songs; at 1.5 times it, none is asked for.
- `mixTargets`: the shares Song Hunts aim for across the Songs the Owner kept, as running totals rather than per Hunt.
  - `languages`: a whole percentage for English (`en`), Japanese (`ja`) and Spanish (`es`), each 0 to 100, adding up to 100: 40, 40 and 20 until changed. A save that sends them replaces all three, and a language left out is 0.
  - `classicShare`: the Classic percentage, 0 to 100, Trending being the rest: 70 until changed.
- `tasteProfile`: the Music Assistant's summary of what the Owner likes and doesn't in music, read by every Song Hunt. `text` is at most 4,000 characters, empty until written. `updatedAt` is when the text last changed, `null` until it first does: Nando sets it, and a save that sends the same text leaves it.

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
- `source`: `hunt` for a Song the Music Assistant suggested, or `owner` for one the Owner asked for. `huntId` is the Song Hunt that suggested it, `null` until Song Hunts come.
- `addedAt`; `progressAt`, when the Progress last changed; and `decidedAt`, when the Song first left Suggested, `null` until it does: set once, however the Progress moves after.
- **No duplicates**: two Songs never share a title and artist, compared in NFKC, in lower case, and without punctuation, symbols (such as `~` and `♪`) or spaces. Adding or changing a Song to one Nando has already is refused with that Song's `id` and Progress.

Nando never holds a Song's lyrics.

## Routes

### `GET /api/music/settings`

`200`: the [settings](#settings), for Music's Settings Section, which only shows them: the Music Assistant changes them.

### `GET /api/music/home-card`

`200`: the Music Home Card.

```json
{"suggested": 4, "learning": 2, "karaoke": 18, "nextHunt": null}
```

How many Songs are `suggested` (in the Inbox) and `learning`, and how many are in the Karaoke List (`chorus` and `full`). `nextHunt` is `null` until Song Hunts come.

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

## Tools

Each Tool answers JSON. A Tool refuses what it can't do with a message saying why, and changes nothing.

### Look up (`readOnlyHint`)

| Tool | Arguments | What it does |
| --- | --- | --- |
| `music_get_settings` | none | Answers the settings |
| `music_get_song` | `id` | Answers the [Song](#songs), with its Song Notes |
| `music_list_songs` | `progress` (a list), `language`, `crowd`, `kind`, `query`, `limit` | Answers `{songs: [...]}`: summaries of the Songs without their `notes`, newest Progress first. Each filter given narrows the list: `progress` to any of its values, and `query` to the Songs with it in the title, its reading or the artist, whatever its case. At most `limit`, 1 to 200, 50 by default |

### Write

| Tool | Arguments | What it does |
| --- | --- | --- |
| `music_save_settings` | `learningLimit`; `mixTargets` `{languages, classicShare}`; `tasteProfile` `{text}` | Changes the settings. Only the fields sent change, within `mixTargets` too, and at least one must come. Refuses the whole save if any field is wrong or not a setting. Answers the settings |
| `music_add_song` | the [Song](#songs)'s `title`, `titleReading`, `artist`, `language`, `kind`, `crowd`, `karaoke`, `links` and `notes`; `progress` | Adds a Song. `progress` is `suggested` (the default), with `source: hunt`, or `learning`, with `source: owner`, decided now. Refuses a duplicate with the Song kept's `id` and Progress, and anything that breaks a rule of Songs. Answers the Song |
| `music_update_song` | `id`; the fields that change; `progress`; `skip` `{reason, note}` | Changes the Song. Within `karaoke` and `links` only the fields sent change, a link sent as `""` taken out; `notes` are replaced whole. Moving to `skipped` takes `skip.reason`, and moving away clears `skip`; `skip` is refused for a Song not Skipped. Refuses the whole change if any field is wrong, or if the Song's Progress changed since it was read, by a tap in the web app. Answers the Song |

### Destructive (`destructiveHint`)

| Tool | Arguments | What it does |
| --- | --- | --- |
| `music_delete_song` | `id` | Deletes the Song for good, only to undo a mistake such as the wrong song, on the Owner's yes. Answers `{deleted: id}` |

## Database

The `music` database holds `settings`, one document, and `songs`, with a unique index on each Song's normalized title and artist (`key`) and one on `progressAt`.
