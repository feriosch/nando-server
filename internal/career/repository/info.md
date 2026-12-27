# Career's repositories

Each repository keeps one MongoDB collection behind an interface of [the Module's model](../model/info.md). `New…` creates the indexes the collection lacks, so a new one needs no migration.

| Collection       | Holds                                    | Indexes besides `_id`                        |
| ---------------- | ---------------------------------------- | -------------------------------------------- |
| `conversations`  | Conversations, with their messages       | `threadId`, unique                           |
| `recruiters`     | Recruiters                               | none                                         |
| `companies`      | Companies                                | none                                         |
| `opportunities`  | Opportunities, with their Steps          | none                                         |
| `syncs`          | LinkedIn Syncs                           | none                                         |
| `gmail_passes`   | Gmail Career Syncs' passes               | none                                         |
| `work`           | Items                                    | `conversationId`, `kind`, unique while open  |
| `scheduled_task` | the last fire, in one document           | none                                         |
| `profile`        | the Career Profile, in one document      | none                                         |
| `settings`       | the settings, in one document            | none                                         |

Searches ignore case and list by name; Opportunities are listed oldest first.

## Conversations

A message Nando holds is the same as one sent again by its LinkedIn or Gmail ID, or, when either has none, by its sender, time and text, to the millisecond MongoDB keeps. A Conversation's changes made on a Suggested Reply read earlier (turning it late, dropping it, marking it replied) only apply while it is unchanged: same kind and written-at time, and not marked replied.

A Sync's messages for a thread first stored on the other channel are refused, as they would mix the two threads' messages and replace its person.

## Work

An Item is added with an upsert on its Conversation, kind and being open, so two instances adding it at once store one. A claim takes the oldest claimable Item.

Failing the unfinished Items returns those failed before an error too, so that each is still logged.

## Opportunities

Fading one only applies as it was read: a Tool that changed it since restarts its 30 days.

## scheduled_task

The one document holds the last fire (`firedAt`), when a run last claimed or did an Item (`activeAt`), and when one last found nothing left and stopped (`endedAt`).
