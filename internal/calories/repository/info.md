# Calories' repositories

Each repository keeps one MongoDB collection behind an interface of [the Module's model](../model/info.md). `New…` creates the indexes the collection lacks, so a new one needs no migration.

| Collection        | Holds                                                  | Indexes besides `_id` |
| ----------------- | ------------------------------------------------------ | --------------------- |
| `meals`           | Meals, archived ones too                               | none                  |
| `entries`         | Entries                                                | `day` with `loggedAt` |
| `daily_limits`    | each change of the Daily Limit, by the Day it was made | none                  |
| `health_syncs`    | Health Syncs, by Day                                   | `syncedAt`            |
| `treadmill_walks` | Treadmill Walks                                        | `day` with `loggedAt` |
| `weigh_ins`       | Weigh-ins, by the week's Monday                        | none                  |
| `settings`        | when the Notifications are sent, in one document       | none                  |

A collection with at most one document per Day or week uses it as the `_id`, so saving another replaces it.

`LastSyncedAt` leaves out the Health Syncs the Calories Assistant corrected: a correction mustn't hide that the iPhone stopped syncing.
