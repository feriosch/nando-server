# Core's services

What Core does, one service per area. Each serves its own routes; what they take and answer is in [API.md](../API.md), and the types are explained in [the model's info.md](../model/info.md).

## Signing in

Nando has one user, the Owner, who signs in only with a Passkey (ADR 0002). The **IdentityService** runs every Passkey ceremony, and hands over when it ends: to the **SessionsService** to start a Session, the **OAuthService** to create a Connector, or the **SyncKeysService** to create a Sync Key.

- Approving a Connector and creating a Sync Key always need a Passkey, as a Session is never enough for them.
- A refused Passkey is answered without saying why, so a copied one isn't told what gave it away. The answer is 401, but 403 for a Sync Key: under `/api/` the web app takes a 401 for a lost Session and signs the Owner out.
- A sign count that didn't go up may mean the Passkey was copied, so it is refused. This guards hardware security keys only, as synced Passkeys always report 0. Of two sign-ins at once with the same sign count, only the first counts.
- Registering a Passkey excludes the ones the Owner has. Otherwise the device would silently replace its own, leaving the old one listed but unusable.
- An Enrollment Code is used up only once the Passkey is stored, so a canceled Face ID prompt doesn't waste it.

A Session lasts 90 days unused. One in use is renewed at most once a day, so that not every request writes to the database. Its cookie is for the parent domain, as the web app and the API are on two hosts under it.

## Connectors (OAuth)

The **OAuthService** is the authorization server, the **MCPService** serves the Tools at `/mcp`, and the **ConnectorsService** lists and removes Connectors. They follow OAuth 2.1 (ADR 0004).

- **Registering** (RFC 7591) is open to anyone, so its size is capped, and a registration no one approves expires in a day. Every client is public: it gets no secret, as PKCE protects its codes.
- **Redirect URIs** are `https:`, or `http:` to `localhost` or `127.0.0.1`, where a local app such as Claude Code listens. Those match on any port (RFC 8252 section 7.3), as the app uses whichever is free.
- **Errors while authorizing** go back to the Connector at its redirect URI, except an unknown client or redirect URI: that would send the error to anyone, so it is shown as plain text.
- **Codes** work once, even if the exchange is refused, so a wrong `code_verifier` can't be retried. A code exchanged again may be stolen, so its Connector is removed (RFC 6749 section 4.1.2).
- **Refreshing** replaces both tokens. A retired refresh token used again may be stolen, so its Connector is removed (OAuth 2.1 section 4.3.1). Refreshing twice at once also removes it.
- **A lost answer** is the exception, as when a Mac sleeps in the middle of a refresh: if the token is the one retired last, and the tokens that replaced it were never used, the Connector gets new ones once more. A thief who refreshed first looks the same, but the tokens they got are retired then, so using them removes the Connector.
- **Removing** a Connector also has its registration expire in a day, unless another Connector uses it.

### Tools at `/mcp`

It keeps no state between requests, as Cloud Run may send each to a different instance. A Tool provider that can't be served panics at startup rather than failing each request: one that doesn't describe its Tools, which the Owner would approve unawares, or with a Tool whose name another has, which would silently replace it.

## Sync Keys (ADR 0015)

A Module opens each route to Sync Keys at startup. It can't be a read, as a Sync Key can't read, or have a wildcard. Routes are compared by their escaped path, as the mux does: `/api/calories%2Fhealth-sync` decodes to an open route but is routed elsewhere, so it isn't open.

## The tick

Cloud Scheduler calls `POST /internal/tick` every 5 minutes (ADR 0001). The **NotificationsService** then:

1. asks every Notification provider what is due in the current half hour, worked out on the Owner's clock, and sends what wasn't sent before;
2. runs every tick job.

- One that fails doesn't stop the others. The tick then answers 500, so Cloud Scheduler retries it.
- A Notification is recorded as sent before it is sent: better lost than possibly sent twice. One Telegram refuses isn't retried.
- If no Assistant has a bot, nothing is recorded, so one still due goes out once there is one.

## The Messenger (ADR 0008)

The **MessengerService** keeps the Owner's Telegram messages in Talks, and Claude's runs answer them with the Messenger's Tools.

### A message comes in

1. Telegram calls the Assistant's webhook. Its secret is checked first, so no one without it learns which bots exist.
2. Anything but the Owner's own private chat is ignored, and so is `/start`, which only opens the chat.
3. The update is marked, so a re-delivery isn't kept twice, and the message joins the Talk. If that fails, the update is unmarked, so its re-delivery is kept. Both go on even if Telegram stops waiting.
4. The bot shows 👀 and the typing status, and the Assistant's scheduled task is woken (see [utils](../utils/info.md)).

Telegram re-delivers whatever isn't answered 200, for up to a day. It never says which secret a webhook has, so each one is set again every time.

### Photos and files

- Assistants read PDFs, CSVs and images Claude can see: JPEG, PNG, GIF and WebP, not an iPhone's HEIC. Anything else, such as a sticker or a voice note, is refused and not kept.
- A file may have up to 10 MB, and an image sent as a file 5 MB, about the most Claude takes.
- Of the sizes Telegram makes of a photo, Nando keeps the largest up to 1280 pixels: enough to read a sign or a screenshot, at about 1,500 tokens.
- A CSV or PDF sent with the wrong type is known by its name. The Excel type Windows gives a CSV doesn't count, as a real `.xls` has it too.
- PDF pages without text, such as scans, are answered as images, so that nothing on them is lost.

### A run answers

- **Claiming** gives the run the Talk that waited longest, for 15 minutes. Its replies pass the claim back, so a late one can't answer another run's claim: it is sent, but answers no message.
- **Replying** answers the messages the claim gave, not those that came meanwhile, and releases the claim. The run is recorded as working before that, so a message coming in between doesn't wake a second one.
- **A new Talk** takes over the waiting messages, the claim, a summary and the latest 10 Notes. A message arriving at that moment may open a Talk of its own, so the two are merged.
- **Typing** shows for about 5 seconds, and Nando has no CPU between requests to repeat it, so each of the run's Tools shows it again.

### When no answer comes

At each tick, for each Assistant with a bot:

- **Stuck**: after 3 claims without a reply the messages fail, and the Owner is asked to send them again. Those that came after the last claim still wait.
- **Not started**: if no run has claimed a message 10 minutes after it came, the Owner is told, once for each batch. The messages keep waiting.
- **Waiting**: otherwise the scheduled task is woken again.

### Notifications

A Notification goes to the chat of the Assistant its ID's area names, else the Core Assistant's, else any with a bot. One that asks for work goes only to the Assistant that does it. Both join the Talk: the first so that the Owner's answer has it as context, the second so that a run answers it.

### The bot token

Telegram's URLs have the bot token in them, and Go's errors repeat the URL, so those errors are never returned or logged whole.

## Gmail (ADR 0009, ADR 0011)

Nando never touches Gmail itself: the Core Assistant's run does, with the Gmail connector.

- The **Gmail Digest** is a daily Notification asking for it, at the time in the settings.
- The **GmailFilingsService** keeps what each Gmail Filing changed for 90 days, so it can be undone. It needs Gmail's label IDs, not only their names.

## Settings

A web app that doesn't know the Gmail Digest yet doesn't send it, so a save without it keeps the saved one. If nothing was saved yet, the settings are the defaults.
