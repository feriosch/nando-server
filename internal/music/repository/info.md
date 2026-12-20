# Music's repositories

Each repository keeps one MongoDB collection behind an interface of [the Module's model](../model/info.md). `New…` creates the indexes the collection lacks, so a new one needs no migration.

| Collection       | Holds                                          | Indexes besides `_id`                                 |
| ---------------- | ---------------------------------------------- | ----------------------------------------------------- |
| `songs`          | Songs                                          | `key` (unique), `progressAt`                          |
| `song_hunts`     | Song Hunts                                     | `open` (unique while open), `startedAt`, `finishedAt` |
| `settings`       | the settings and Spotify, in one document      | none                                                  |
| `spotify_states` | each Spotify connect's state, until it expires | `expiresAt` (MongoDB deletes expired ones)            |

## Saving a Song

A Tool's change and the Owner's tap may read a Song at the same moment. So a save only happens while the Song is still at the Progress it was read at, or it answers `ErrSongChanged`. A tap saves only the Progress, its times and the skip, so it keeps a Tool's change to the rest.

## The settings document

The settings and Spotify each write only their own fields, so neither undoes the other. A Spotify write that creates the document gives it the default settings, which read the same as none saved.

A good sync's count is saved with `$max`, so a sync that started earlier never undoes a later one's.
