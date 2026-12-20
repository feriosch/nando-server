# Music's services

What the Module does, one service per area. Each has its own routes and Tools; what they take and answer is in [API.md](../API.md), and the types are explained in [the model's info.md](../model/info.md).

The Music Assistant writes through the Tools. The web app reads, and takes the Owner's taps on Songs and connecting Spotify.

## Arguments

A Tool refuses an unknown field, also inside a nested object, with a message for Claude, and changes nothing. A `mo.Option` decodes its value without that refusal, so an argument that nests an object, such as a Song's links, decodes it into a pointer.

Times in answers are in UTC at millisecond precision, as MongoDB keeps them, so an answer reads as a later get does.

## Songs

- **Key**: the title and artist in NFKC form, lower case, without punctuation, symbols (such as ~ and ♪) or spaces, joined by `/`. A duplicate is refused with the other Song's title, artist, id and Progress.
- **Song Hunts**: a Song added with a `huntId` must be Suggested, and its Hunt open. Once the Song is saved, failing to list it in the Hunt is only logged: an error would make the run add it again, and be refused as a duplicate.
- **Karaoke**: a Suggested Song from a Song Hunt in English or Japanese must be on DAM or JOYSOUND.
- **Links**: one set to `""` is taken out. Spotify takes the 22-character ID, a `spotify:track:` URI, or an `open.spotify.com/track/` URL, also without its scheme and with an `/intl-xx/` locale; only the ID is kept. YouTube needs https on youtube.com or youtu.be, or their subdomains, and Genius https on genius.com.
- **Song Notes** (ADR 0022): the gist is required, at most 1,500 characters. The chorus has 1 to 12 lines, each with its quote and meaning. A quote is at most 40 characters: it points to a line, and never gives it in full. `japanese` is only for a Japanese Song, at most 1,500 characters. Texts are trimmed.

## Progress moves

The Tools and the web app's taps move a Song the same way.

- Moving to the Progress it has changes nothing.
- Moving to Skipped keeps a Skip Reason, maybe none. The Music Assistant moves a Song to Skipped only with the reason the Owner gave; the web app's tap may leave it out. Leaving Skipped clears the skip.
- A Song is decided once, when it first leaves Suggested.

A Tool saves the whole Song, and a tap only its Progress, only while the Song is still at the Progress it was read at (see [the repositories](../repository/info.md#saving-a-song)). A clash is refused as changed meanwhile; on the web it is 409, and a Song gone meanwhile 404.

## The web app

- **Inbox**: the Suggested Songs, oldest first.
- **Learning**: the Learning Songs, the longest at Learning first.
- **Karaoke List**: the Chorus and Full Songs, for the Crowd asked for (a Song for Both is in either) or all. Grouped by language, Full before Chorus, each by the title's reading if it has one, else by title, in lower case.
- **Decision**: keep is Learning, known is Chorus, skip is Skipped, with an optional `skipReason`.
- **Progress tap**: among Learning, Chorus and Full, up, or back down to undo a wrong tap.

## Song Hunts

**Asks**: a Notification in the Music chat that asks the Music Assistant for work. It is due on the set weekday and half-hour, in the Owner Time Zone, while Song Hunts are on. Its ID uses the week's Monday, so it comes once a week even if the weekday changes midweek.

- It is held back while the Songs at Learning reach 1.5 × the Learning Limit, rounded up.
- Fortnightly, it is also held back if a Hunt finished in the 13 days before it.
- The Home Card's next Hunt follows the same rules from now. It looks at three weekly slots at most, as a finished Hunt can hold back at most the next two fortnightly ones.

**Plans**:

- The Starter Hunt, while no Hunt has finished with a Song: 18 to 22 Songs.
- At the Learning Limit or above: 1 or 2 Songs, only Classics for Both Crowds.
- Otherwise: 3 to 5 Songs.

A start answers the last finished Hunt, the Taste Profile, and the Mix Targets with the kept Songs (Learning, Chorus and Full) counted by language and kind. It also lists the other Skips the Owner was never asked about, longest Skipped first. When a Hunt finishes, those it asked about are marked asked before it finishes: a Hunt finishes only once, so a failure after it could never be retried, and the Owner would be asked again.

**A stuck Hunt**: a start while another is open is refused while that one is younger than 2 hours. After that, the next start closes it as failed, with why among its errors.

## Settings

- Only the fields given change, within `mixTargets` and `songHunt` too.
- `languages` replaces all three shares, which must add up to 100.
- The Learning Limit is 1 to 100.
- The Taste Profile holds at most 4,000 characters, trimmed. Its `updatedAt` changes only when the text does.
- Spotify's part is read before saving, so the answer can't fail once the save is done.

## Spotify (ADR 0022)

**Connecting**: Nando asks to read and change the Owner's private playlists. The connect route keeps only a hash of a random state, for 10 minutes, and the callback takes it before anything else, so it is never used twice. Every failure, a server with no Spotify app too, sends the Owner back to `/settings?spotify=failed`: these routes are page navigations, and an error page would strand the Owner outside Nando. After connecting, a Playlist Sync creates the playlists. Disconnecting forgets the tokens.

**Tokens**:

- An access token is refreshed when it expires within a minute. If Spotify sends no new refresh token, the old one is kept.
- `invalid_grant` disconnects Nando, and the Owner connects again.
- A refresh is saved only while the kept refresh token is unchanged; otherwise the sync stops as disconnected, and records nothing.
- The error for an unreachable Spotify never repeats the request's own, which could name what was sent.

**Playlist Sync**: one way, from Nando to Spotify, one at a time, for at most 30 seconds. It runs detached, as a sync half done is worth finishing.

- The Inbox Playlist holds the Suggested Songs, and the Karaoke Playlist the Learning, Chorus and Full ones, each track once, in no particular order. It removes duplicates, and recreates a playlist Spotify answers 404 for.
- Spotify's own errors, timeouts and the reconnect message are recorded. Nando's own errors are logged, and recorded as a generic message.
- A 403 says the Owner's Premium may have lapsed: a Development Mode app works only while its owner has Premium.
- A 429 is retried once, after its Retry-After, when that is 30 seconds or less.

**Change counting**: a Song change that moves a track into, out of or between the playlists, or changes its track, is counted, then a sync starts in the background. A change while one runs adds one more run after it. The tick syncs once a day, to undo changes made in Spotify, and at every tick while the last sync failed or changes are left unsynced. It never fails the tick.
