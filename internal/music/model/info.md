# Music's model

The Module's types, the interfaces of its repositories (one per MongoDB collection, and Spotify's part of the settings document) and its JSON shapes. The JSON tags are the API: see [API.md](../API.md) and the README's "JSON shapes are the API".

## Songs (ADR 0022)

A **Song** is one the Owner may learn to sing at karaoke. Nando never holds its lyrics: the **Song Notes** are Claude's own words in English, with only short quotes. They hold what the Song is about and why everyone knows it, what 1 to 12 of the chorus's lines mean, maybe a verse highlight, and for a Japanese Song the chorus's readings and grammar.

- **Key**: the normalized title and artist, unique among Songs.
- **Kind**: a Classic is one everyone knows and keeps knowing; Trending is on this month's charts.
- **Crowd**: who will sing along. Japanese is Japanese people, most foreigners not knowing it; International is foreigners, Japanese people maybe not knowing it; or Both.
- **Karaoke**: whether it is on DAM and on JOYSOUND, Japan's two karaoke systems. None if unchecked.
- **Source**: a Song Hunt suggested it, or the Owner added it. A Song suggested before Song Hunts came has no Hunt.

## Progress

**Suggested** is in the Inbox, waiting for the Owner. **Learning** is kept, and in the Karaoke Playlist. **Chorus**, the Owner can sing the chorus, is the goal; **Full**, the whole song, is a bonus. **Skipped** keeps why, in one tap: not my vibe, too hard, nobody sings it, or other, with what the Owner said. The Music Assistant asks about an other Skip once, and its time is kept.

The Progress time is when it last changed; the decided time is when the Song left Suggested.

## Song Hunts (ADR 0022)

A **Hunt** is one pass in which the Music Assistant finds new Songs and adds them as Suggested. Each leaves its record, so the next reads from the last.

- Nando asks for one at its time, or the Owner asks in the chat.
- The **Starter Hunt** is one started when no Hunt had finished with a Song.
- At most one Hunt is open. One never finished is closed as failed when a later one starts.
- The **Plan** is how many Songs to bring, and at the Learning Limit only Classics for Both Crowds.

## Settings

One document. Until the Owner saves theirs: a Learning Limit of 15, Mix Targets of 40% English, 40% Japanese, 20% Spanish and 70% Classics, and Song Hunts off, on Thursdays at 20:00, weekly.

- **Learning Limit**: how many Songs at Learning hold back a Song Hunt.
- **Mix Targets**: shares of all the Songs the Owner kept, never of one Song Hunt.
- **Taste Profile**: Claude's summary of what the Owner likes and doesn't.

## Spotify (ADR 0022)

Kept under `spotify` in the settings document. Only the server reads the tokens: no answer carries them.

- The Inbox and Karaoke Playlists' IDs are kept when the Owner disconnects, as the playlists stay in Spotify.
- **Changes** counts the Song changes that touched the playlists, and **Synced** how many the last good sync covered. A sync started for a change may never finish, so the tick makes up for it while Synced is behind.

## Optional values

What may be missing is a `mo.Option`, stored as explained in [Core's utils](../../core/utils/info.md#optional-values-in-mongodb). A missing text, such as a Song's links, is stored as `""`.

Optional texts in a shape a Tool answers stay pointers, and so do structs that hold texts: `SongJSON`'s reading, links, notes and skip, `HuntStartJSON`'s last Hunt, the Taste Profile's text and the last sync. Core writes a Tool's answer without escaping `&`, `<` and `>`, so Claude reads a title as the Owner wrote it, but a `mo.Option` writes its own JSON and always escapes them. `SongSummaryJSON`, which only the web app reads, uses `mo.Option`: routes escape them either way.
