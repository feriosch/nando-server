# Music API

The Music Module helps the Owner learn songs to sing at karaoke in Japan, with Japanese friends or with foreigners ([ADR 0022](../../docs/adr/0022-music-suggests-songs-and-keeps-spotify-playlists.md)). The Music Assistant reads and writes everything through the Module's [Tools](#tools), over the Owner's Connector. The web app only reads Music, through the [routes](#routes) under `/api/music/`, which, like all of `/api/`, need a valid Session cookie (see [Core's API](../core/API.md)): the web app is for tapping, and typing goes to the Music Assistant. Errors are a status code with a short plain-text message.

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

## Routes

### `GET /api/music/settings`

`200`: the [settings](#settings), for Music's Settings Section, which only shows them: the Music Assistant changes them.

## Tools

Each Tool answers JSON. A Tool refuses what it can't do with a message saying why, and changes nothing.

### Look up (`readOnlyHint`)

| Tool | Arguments | What it does |
| --- | --- | --- |
| `music_get_settings` | none | Answers the settings |

### Write

| Tool | Arguments | What it does |
| --- | --- | --- |
| `music_save_settings` | `learningLimit`; `mixTargets` `{languages, classicShare}`; `tasteProfile` `{text}` | Changes the settings. Only the fields sent change, within `mixTargets` too, and at least one must come. Refuses the whole save if any field is wrong or not a setting. Answers the settings |

## Database

The `music` database holds `settings`, one document.
