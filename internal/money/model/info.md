# Money's model

The Module's types, the interfaces of its repositories (one per MongoDB collection, and the FileStore for Statements' files) and its JSON shapes. The JSON tags are the API: see [API.md](../API.md) and the README's "JSON shapes are the API".

## Accounts (ADR 0014)

An **Account** is one place the Owner's money sits or is spent from, in one currency: JPY or MXN. Its Kind is bank, card, savings or investment.

- **Last4** is only ever the last 4 digits, never a full card or account number.
- **Tracked From** is the first month the Account is tracked, such as "2026-01", and **Closed From** the first month it no longer is, empty while open. An Account tracks a month between the two.
- **Holds Month** marks an Account whose Statements the month waits for.

A save through a Tool leaves out what it doesn't change: a field left out keeps its value.

## Categories and Subcategories (ADR 0014)

A **Category** is where an Expense or Income belongs, from one fixed list so that months always compare. Its Key is how the Tools and the database name it, its Name how the Owner reads it, and its Kind the kind of Transaction it is for.

A **Subcategory** is a finer place inside a Category, which grows as needed, and is Essential or Optional. Merging one into another moves everything that points at it: Merchants, Subscriptions and Transactions.

## Merchants (ADR 0014)

A **Merchant** is who a Transaction was with, with the Category and Subcategory its Transactions usually take, or none for one that sells everything. Its raw texts are the Statements' texts it was seen as; a Merchant is found by one of them exactly, else by its name in any case.

## Statements and Transactions (ADR 0014)

A **Statement** is one record of an Account for one period that the Owner sent, with its Transactions in it, so that saving or replacing one is a single write. One per Account and period: sending it again replaces it.

- **From** and **To** are the Days of the period, both included.
- **Source** is what it was read from: csv, pdf or screenshots. **File IDs** are the Telegram file_ids, and **Files** the objects they are kept as in the FileStore, in the same order, leaving out any Telegram had dropped.
- **Total** is the total it states, such as a card's billed amount, and **Closing Balance** its balance at To; each missing when it states none.

Amounts are in the Account's minor unit: yen, or centavos.

A **Transaction** is one line of a Statement, counted in the month of its Day, the purchase date. Its amount is positive, but negative for a refund, an Expense coming back.

- A Transfer has a **Direction**, money "in" to the Account or "out" of it, and the Owner's **other Account** when known. It has no Category.
- **Category** is empty until Claude says. **Subcategory** and **Merchant** are set when known.
- **Essential** is set when this one Transaction is Essential or Optional apart from its Subcategory; it follows its Subcategory otherwise. What it counts as is its own mark, else its Subcategory's, else unmarked.
- **Unconfirmed** marks Claude's best guess while the Owner's answer is awaited.
- **One-off** marks an Expense that won't repeat within a year, such as a laptop or a lease renewal fee: it counts in its month, but not in the comparisons with the months before and after (#241).
- **Duplicate** marks a late line another Statement of the Account already counts. It is kept, but left out of every read, so that it can count instead if that copy goes, with its Statement deleted or sent again without it. Two copies are the same Transaction when their Day, amount and raw text match.

A save answers how many Transactions are **late**, dated before the period, and how many of those were **skipped** as another Statement already has them.

## Months and totals

A month is **Complete** when every Account that holds it has its Statement. Missing are the Accounts it waits for; Late those that don't hold the month and haven't reached its end yet.

Totals are in yen, at the month's Rate. The One-off part of a total is left out of the month before's and the average of the 3 before: compare those with the total less One-offs. A card's balance is what it owes, below 0. The **Return** of a savings or investment Account is how much it grew, less what was Transferred in. Net worth leaves out the Accounts with no balance near the month's end, and names them.

The Money Home Card shows the latest Complete month, never the one under way, since Statements arrive after a month ends.

## Rates (ADR 0014)

A **Rate** is a month's pesos in yen, from Frankfurter: its average, for Transactions, and its last day's, for balances. Once stored, it never changes. A month not over yet is **provisional**, fetched again until it ends.

## Subscriptions (ADR 0014)

A **Subscription** is a charge that repeats at one Merchant, monthly or yearly. It is **late** when active and its expected charge is more than a week past. The Money screen shows a yearly one's monthly part, by 12 at the latest Rate; an inactive one has none.

## Settings and Monthly Reviews

One document. Until the Owner saves theirs: asks above ¥3,000 and MX$300, no Reminders, at 09:00.

- **Ask Above** is, per currency, the amount above which a Transaction Claude can't tell is asked about.
- A **Reminder Group** is one app the Owner opens for Statements, the Accounts in it, and its day, 1 to 28 so that every month has it. Reminders go at the Reminder Time, "HH:MM" in the Owner Time Zone, on the hour or half hour.
- **Essential By Category** is whether what has no Subcategory counts as Essential; a Category it doesn't name is unmarked. In a save, a Category sent as null loses its mark, and one left out keeps it.

The reviews collection records which months' Monthly Reviews were asked for, and the first month they are asked for.

## The FileStore (ADR 0014)

Every Statement's file is kept for good in a private Cloud Storage bucket, which Nando may add to and read, never overwrite or delete from.

## Optional values

What may be missing is a `mo.Option`, stored as explained in [Core's utils](../../core/utils/info.md#optional-values-in-mongodb). A missing text, such as an open Account's Closed From, is stored as `""`.

Two stay pointers because of `omitempty`, which leaves out a `mo.Option` holding false or 0 as if it were None: a Transaction's stored Essential, and a TransactionJSON's `essentialOverride` (false must be kept). `CategoryTotalJSON`'s `previous` and `average3` stay pointers for the same reason (0 must be kept).

Optional texts in a shape a Tool answers stay pointers: `AccountJSON`'s fields and `SettingsJSON`'s reminders and reminder time. Core writes a Tool's answer without escaping `&`, `<` and `>`, so Claude reads a name as the Owner wrote it, but a `mo.Option` writes its own JSON and always escapes them.
