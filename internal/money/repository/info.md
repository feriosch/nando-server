# Money's repositories

Each repository keeps one MongoDB collection behind an interface of [the Module's model](../model/info.md). `New…` creates the indexes the collection lacks, so a new one needs no migration.

| Collection      | Holds                                    | Indexes besides `_id`                                |
| --------------- | ---------------------------------------- | ---------------------------------------------------- |
| `accounts`      | Accounts                                 | none                                                 |
| `statements`    | Statements, with their Transactions      | `accountId`, `from`, `to`, unique; `transactions.id` |
| `subcategories` | Subcategories                            | none                                                 |
| `merchants`     | Merchants                                | `rawTexts`                                           |
| `subscriptions` | Subscriptions                            | none                                                 |
| `rates`         | Rates, by month                          | none                                                 |
| `reviews`       | one document per month asked, and `from` | none                                                 |
| `settings`      | the settings, in one document            | none                                                 |

Accounts, Subcategories and Merchants are listed by name as the Owner reads it, case aside. Subscriptions are listed active ones first, then by last charge.

## Statements

Saving a Statement replaces the Account's one for the same period, keeping its ID, in one write; its Transactions get new IDs each time. Transactions are read by unwinding the Statements, leaving Duplicates out. A month's Days run from "-01" to "-~", as "~" sorts after every Day.

A Rate is inserted with `$setOnInsert`, so one already stored never changes; a Review's first ask is recorded the same way.

## The bucket

`NewBucket` keeps Statements' files in Cloud Storage, signed in as Nando's own service account (Cloud Run's default credentials). Every insert asks `ifGenerationMatch=0`, so it only creates, never overwrites, whatever the account may do.
