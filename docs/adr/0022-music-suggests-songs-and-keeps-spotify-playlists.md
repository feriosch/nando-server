# Music suggests Songs to learn, and Nando keeps two Spotify playlists

The Owner sings karaoke in Japan, sometimes with Japanese friends and sometimes with foreigners, and feels their music knowledge is too shallow to join in. They have no taste of their own yet and want to learn at least the chorus of songs that are famous or trending, in any genre. So Nando gets a **Music** Module and a **Music Assistant** with its own chat in the Messenger. Each week the Assistant finds a few Songs, explains them, and Nando keeps them in Spotify playlists the Owner practises with. Grilled with the Owner.

## Decisions

- **Nando tracks Songs, never their lyrics.** Lyrics are copyrighted, so neither Nando nor Claude stores or writes them out. The Owner reads them in Spotify's synced lyrics view, or opens a Song's Genius or YouTube link.
- **A Song's Song Notes are Claude's own words, in English**, like Genius annotations but written fresh:
  - **the gist**: what the song is about, and why everyone knows it (a film, a TikTok trend, the wedding song);
  - **the chorus**: what each line means, its wordplay, slang and references, each line pointed to by a short quote of a few words, never the whole chorus. Nando refuses a quote longer than 40 characters;
  - **a verse highlight**, only when a verse line is famous or easy to remember;
  - **for a Japanese Song**: the readings of the chorus's harder Kanji and its grammar.
- **What the Owner learns is the chorus.** A Song's **Progress** is one of:
  - **Suggested**: in the Inbox, waiting for the Owner.
  - **Learning**: kept, and in the Karaoke Playlist.
  - **Chorus**: the Owner can sing the chorus. This is the goal.
  - **Full**: the Owner can sing the whole song. An optional bonus.
  - **Skipped**: not for the Owner, with a **Skip Reason**.
  - The Owner decides a Suggested Song with one of three taps: **Keep** (Learning), **Already know it** (Chorus), or **Skip**. Then one tap moves a Song up a step.
  - There is no spaced repetition for Songs. The Karaoke Playlist mixes old Songs with new ones, which is the refresh.
- **The web app is for tapping; typing goes to the Music Assistant.**
  - Skip Reasons are one tap: *not my vibe*, *too hard to sing*, *nobody sings this*, or *other*.
  - After a Skip as *other*, the Assistant asks the Owner once, in the next Song Hunt's message, what put them off. An answer is kept on the Song. No answer drops the question.
  - Links show as icon buttons (Spotify, YouTube, Genius), never as bare URLs.
- **Every Song has a Crowd**, saying who will sing along: **Japanese** (Japanese people know it, most foreigners don't), **International** (foreigners know it, Japanese people may not), or **Both**. The Karaoke List filters by it.
- **Songs are Classic or Trending.** A Classic is a song everyone knows and keeps knowing: karaoke staples, wedding and party songs, each decade's biggest hits. A Trending Song is on this month's charts.
- **Claude finds Songs in Song Hunts**, asked for by Notifications that ask for work (ADR 0009) in the Music chat and answered by the Assistants' scheduled task (ADR 0008), as Travel's Fare Checks are (ADR 0013). There is no Music scheduled task of its own.
  - The first is the **Starter Hunt**: about 20 essential Classics across the languages and Crowds.
  - After it, a Song Hunt comes **weekly on Thursday evening** in the Owner Time Zone, with 3 to 5 Songs. Music's settings can make it fortnightly, or move its weekday and time.
  - **The Learning Limit** (15 by default) holds back a Hunt when the Owner keeps more than they learn. At or over it, a Hunt brings at most 2 Songs, both Classics for Both Crowds. At 1.5 times it, the Hunt is not asked for that week.
  - **Mix Targets** are running totals, never per Hunt: 40% English, 40% Japanese, 20% Spanish, and 70% Classic to 30% Trending to start. Each Hunt reads how the Songs the Owner kept stand against them and makes up the shortfall. Every Hunt also brings some Songs for Both Crowds, the safest picks.
  - **Spanish** covers the songs everyone knows across Latin America, rock en español among them, and a **Latin party** share: the reggaeton and club anthems of Latin nights in Japan.
  - **Karaoke Availability**: an English or Japanese Song is suggested only if it is on DAM or JOYSOUND, Japan's two karaoke systems. A Spanish Song needn't be, since it is also for Latin nights and singing with friends.
  - Sources include DAM and JOYSOUND's own rankings, Billboard Japan and Oricon, Billboard and Spotify's charts, and lists of karaoke staples.
  - Each Hunt leaves a record (when it started and finished, what it added, what went wrong), so the next reads from the last.
- **The Taste Profile** is Claude's summary of what the Owner likes and doesn't, built from their Skips and what they tell the Music Assistant. It lives in Music's settings, every Hunt reads it, and the web app shows it read-only. The Owner changes it by talking to the Assistant.
- **The Owner can add a Song themselves through the Music Assistant**: a Shazam screenshot, a few words of the lyrics, or a vague description. Claude finds the Song, writes its Song Notes, and adds it as Learning. Claude never recognises a song by sound; that is Shazam's job.
- **The Karaoke List** is every Song at Chorus or Full, grouped by language and filtered by Crowd. In the chat, "what can I sing?" answers with it.
- **Nando keeps two private playlists in the Owner's Spotify**, through the Spotify Web API:
  - the **Inbox Playlist** ("Nando Inbox"), with every Suggested Song, so the Owner hears a Song before deciding;
  - the **Karaoke Playlist** ("Nando Karaoke"), with every Song at Learning, Chorus or Full.
  - The Owner connects Spotify once in Music's Settings Section. Nando keeps the refresh token and creates both playlists.
  - **Nando is the source of truth.** A **Playlist Sync** makes both playlists match the Songs, right after any change, and again each day in case one failed. A change made in Spotify is undone at the next one.
  - A Song not on Spotify is still a Song. It has no Spotify link and stays out of the playlists.
  - Claude finds a Song's Spotify track through the Spotify connector in its run, and Nando stores the track's ID.
- **No link to Japanese.** A Japanese Song's words don't become Word Requests; the Owner asks the Japanese Assistant for any word they want. A Module depends only on Core.
- **Not now:** a log of karaoke nights, spaced repetition for Songs, search in the web app, voice notes, and changing settings in the web app.

## Considered Options

- **Claude keeps the playlist through the claude.ai Spotify connector**: rejected. The connector can search, save to Liked Songs and generate a new playlist from a description, but can't add a chosen track to a playlist or take one out. Liked Songs would mix the Songs into the Owner's own music, with nothing to tell them apart.
- **Lyrics in Nando**, written by Claude, pasted by the Owner, or from a licensed lyrics API: rejected. Claude can't reproduce copyrighted lyrics, pasting them is typing on a phone, and a licensed API (Musixmatch) gives only part of each song for free. Spotify's synced lyrics are what the Owner sings along to anyway.
- **Quizzes like Japanese's Cards**, filling in a line: rejected. They need the lyrics, and learning a chorus is mostly listening to it again and again.
- **Claude adds Songs straight to Learning**: rejected. The Owner has no taste yet, and deciding each Song is how they find it, and how the Taste Profile learns.
- **A Spotify link only, no playlists**: rejected. The Owner practises by shuffling, and a list of buttons gives the same few Songs all week.
- **Both ways between Nando and Spotify**: rejected. Removing a Song in Spotify would silently Skip it. One direction is simpler, and nothing changes behind the Owner's back.
- **A Music scheduled task of its own**: rejected, as for Travel (ADR 0013). The Hunt's answer is a message in the Music chat anyway.

## Consequences

- A new `music` database, added to `scripts/backup.sh`. It holds the settings with the Taste Profile and the Spotify refresh token, the Songs, and the Song Hunts.
- Core's list of Assistants gains `music`, with its own Telegram bot, `TELEGRAM_BOT_TOKEN_MUSIC`, from Secret Manager.
- **Spotify**: one Spotify developer app, in Development Mode, which is enough for one person. Since March 2026, a Development Mode app works only while its owner pays for Spotify Premium, so the Owner's Premium must stay active, or the playlists stop syncing until it is back. The app's client ID and secret come from Secret Manager, and its redirect URI is the server's callback. Development Mode uses `/playlists/{id}/items` to read, add and remove a playlist's tracks, and search returns at most 10 results.
- The Assistants' scheduled task gains the Spotify connector, which every Assistant then has. Only the Music skill uses it.
- Each Song Hunt uses some of the Owner's Claude usage. The Starter Hunt is the largest.
- Song Notes are Claude's words about a song, with only short quotes. Nando caps each quote's length, but only the skill can keep the explanations from adding up to the lyrics.
