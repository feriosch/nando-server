# Travel's repositories

Each repository keeps one MongoDB collection behind an interface of [the Module's model](../model/info.md). `New…` creates the indexes the collection lacks, so a new one needs no migration.

| Collection       | Holds                         | Indexes besides `_id`                                |
| ---------------- | ----------------------------- | ---------------------------------------------------- |
| `trips`          | Trips                         | none                                                 |
| `fare_checks`    | Fare Checks                   | none                                                 |
| `fares`          | Fares                         | `tripId`, `party`, `perPerson`                       |
| `fare_alerts`    | Fare Alerts                   | none                                                 |
| `stays`          | Stays                         | `fareId`; `tripId`, `party`                          |
| `price_verdicts` | Price Verdicts                | `tripId`, `party`, `departDate`, `returnDate`, `day` |
| `serpapi_calls`  | each call to SerpApi          | `at`                                                 |
| `settings`       | the settings, in one document | none                                                 |

## Saving a Trip

A Trip's Status, Target Fares and Tentative Dates each have their own atomic update, so a save racing one never puts the old value back. Saving the rest of the Trip leaves them alone.

- Target Fares are set in one pipeline update, so two Parties' set at once both stay.
- A Tentative Date is added only if none has its dates, in a pipeline, so a Trip saved without any (null) gets its first one too.

Trips are listed by name as the Owner reads it, case aside: "beach" between "Alps" and "City".
