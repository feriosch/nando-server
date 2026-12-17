# Core's model

Core's types, the interfaces of its repositories (one per MongoDB collection) and its JSON shapes. The JSON tags are the API: see the README's "JSON shapes are the API".

Secrets (codes, tokens, keys) are stored only as hashes. Each `Find` or `Take` with a `now` skips what has expired by then.

## Passkeys and Sessions

- **Ceremony**: a Passkey registration, sign-in, Connector approval or Sync Key creation between its begin and finish requests. It is in the database because Cloud Run may send the two to different instances.
- **EnrollmentCode**: used up only when the registration finishes, not when it begins.
- **Passkey**: the server holds only its public key. `Credential` is go-webauthn's, as JSON. `Update` takes the old `Credential`, so it changes nothing if another request changed it first. The API's ID is base64url, as the Passkey's path takes it.
- **Session**: one signed-in browser or Home Screen app. `UserAgent` is there so the Owner can tell them apart.

## Connectors (OAuth)

Nando is its own OAuth 2.1 authorization server for `/mcp`.

1. An app registers as an **OAuthClient** (RFC 7591). Unapproved registrations expire; approving a Connector removes `ExpiresAt`, so the registration is kept. `ClientJSON` may differ from what was sent: always a public client, with defaults filled in.
2. `/oauth/authorize` creates an **AuthorizationRequest**, which waits for the Owner on the consent page. The page shows the app, the host the Owner goes back to, and what the Tools of Core and every Module let it do.
3. Approving it creates the **Connector** and an **AuthorizationCode**. The exchange must repeat the code's `ClientID` and `RedirectURI`, with a verifier matching its PKCE challenge. A used code is kept until it expires, so one exchanged again is recognized.
4. The Connector gets its tokens. Each refresh replaces both and retires the old refresh token. A retired one used again may have been stolen, so the Connector is removed, unless the answer to its last refresh was lost: then it gets new tokens once more.

Metadata and errors follow RFC 9728 (protected resource), RFC 8414 (authorization server), RFC 6749 section 5.2 and RFC 7591 section 3.2.2 (errors).

## Sync Keys

A **SyncKey** lets one of the Owner's automations, such as the Health Sync Shortcut, call the few routes a Module opens to Sync Keys (ADR 0015). The Owner sees the key once, in the answer that creates it.

## Days

A **Day** is a plain date, not an instant, so changing the Owner Time Zone never moves data stored by Day.

## Messenger (ADR 0008)

- **Assistant**: Claude in one of the Owner's chats, looking after one Module, or Core. Core knows which there are, but nothing of what they do. `Name` also names its webhook and bot token.
- **Talk**: the running exchange between the Owner and one Assistant, which has one open Talk at a time.
  - `Version` goes up with each change, so a change made from an old read is refused with `ErrTalkChanged`: read it again and redo the change.
  - When a Talk grows too long, Claude starts a new one. `Summary` is what it opens with, and `Notes` are the ones carried over, so later runs keep what they need.
- **Claims**: a run claims a Talk until `ClaimedUntil`, then answers the messages up to `ClaimedUpTo`. After `MaxClaims` claims without a reply, the waiting messages fail.
- **Message IDs**: Telegram numbers the bot's and the Owner's messages in one chat in one sequence.
- **FromNando**: a Notification that asks the Assistant for work, such as the Gmail Digest. It waits like the Owner's message until a reply answers it.
- **Note**: what a run leaves for later runs, such as the ID of a draft the Owner was shown (ADR 0009). It is only on the first message of a reply.
- **Photos and files**: Nando keeps only Telegram's `file_id`, never the file. Only the bot that got a file can download it.
- **Updates**: Telegram re-delivers updates. `MarkUpdate` tells a new one from a repeat; `UnmarkUpdate` forgets one Nando failed to keep, so its re-delivery is kept.

## Notifications

- Core sends each Notification ID at most once, so a provider may return the same one again, as in a retried tick.
- Make the ID with `NotificationID`, such as `calories:evening-summary:2026-10-20`. A weekly one uses the week's Monday. One that isn't daily or weekly uses `area:kind:` and what tells it apart, such as `japanese:word-request:<id>:<state>:<ms>`.
- `Asks` marks one that asks its area's Assistant for work (ADR 0009): it waits in the Talk and wakes a run.

## Tools

Core serves every **Tool** to every Connector over MCP, without knowing what any of them does. Core and each Module add one **ToolProvider** at startup, before serving.

- `Name` starts with the Module's name, such as `japanese_search`.
- `Destructive` is for Tools that delete, merge or move data, so the Connector can be set to ask the Owner first.
- `Handle`'s result is sent as JSON, best an object. An `Image` is sent as an image, and `WithImages` as JSON followed by images. An error is shown to the Connector's model.
- `ToolsDescription` follows "It will be able to" on the consent page, such as "search your Words and Kanji". It names what can't be undone.

## Gmail Filings (ADR 0011)

A **GmailFiling** is one entry of the Filing Record, kept so the Owner can ask for the change to be undone.

## Settings

One document. `SettingsJSON` ignores a `weighInReminder` from a web app older than ADR 0012. The Gmail Digest's `Time` is in the Owner Time Zone.
