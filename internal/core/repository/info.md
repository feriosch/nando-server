# Core's repositories

Each repository keeps one MongoDB collection behind an interface of [Core's model](../model/info.md); the Talks one also keeps `telegram_updates`. `New…` creates the indexes the collection lacks, so a new one needs no migration.

| Collection                 | Holds                                       | Indexes besides `_id`                                                          |
| -------------------------- | ------------------------------------------- | ------------------------------------------------------------------------------ |
| `enrollment_codes`         | Enrollment Codes                            | expiry                                                                         |
| `ceremonies`               | Passkey ceremonies between begin and finish | expiry                                                                         |
| `passkeys`                 | Passkeys                                    | none                                                                           |
| `sessions`                 | Sessions                                    | expiry, unique `tokenHash`                                                     |
| `oauth_clients`            | Connectors' registrations                   | expiry                                                                         |
| `authorization_requests`   | requests waiting on the consent page        | expiry                                                                         |
| `authorization_codes`      | authorization codes                         | expiry                                                                         |
| `connectors`               | Connectors and the hashes of their tokens   | `accessTokenHash`, `refreshTokenHash`, `retiredRefreshTokenHashes`, `clientId` |
| `sync_keys`                | Sync Keys                                   | unique `keyHash`                                                               |
| `settings`                 | Core's settings, in one document            | none                                                                           |
| `sent_notifications`       | IDs of the Notifications already sent       | expiry                                                                         |
| `talks`                    | Talks                                       | unique `assistant` among open Talks                                            |
| `telegram_updates`         | Telegram updates already dealt with         | expiry                                                                         |
| `messenger_scheduled_task` | when each Assistant's runs were last woken  | none                                                                           |
| `gmail_filings`            | the Filing Record                           | `day` with `at`; `at`                                                          |

## Expiry

The expiry index has MongoDB delete a document once its `expiresAt` passes, up to about a minute late, so queries also skip expired ones. A document without `expiresAt` is kept, such as the registration of an approved Connector.

## One write decides

Several instances of Nando may handle requests at once, so anything that must happen only once is decided by a single write, never by a read and then a write:

- **Claiming a Notification** inserts its ID. A duplicate key means it was sent already.
- **An authorization code's first use** sets `usedAt`. The answer has the code as it was before, so a reuse shows.
- **Saving a Talk** matches its `version`, and fails with `ErrTalkChanged` if another change came first.
- **Opening a Talk** is an upsert. If two messages open one at the same moment, the unique index refuses the second, which is then added to the first one's Talk.
- **Claiming a fire** matches `ClaimFireFilter`, or inserts the first document (see [utils](../utils/info.md)).

## Old data

- `settings` may still have the Gmail Digest under its first name, `mailDigest` (#150, renamed in #157). It is read, and the next save stores it as `gmailDigest`.
- A Talk saved before Talks had a `version` counts as version 0.
