# Money's services

What the Module does, one service per area. The Tools are what the Money Assistant reads and changes Money through; the web app only reads, through the OverviewService (ADR 0014). The types are explained in [the model's info.md](../model/info.md).

## Accounts, Categories and Merchants

An Account is never deleted, only closed from a month on. Its currency can't change once it has Statements, whose amounts are in it.

A Transaction counts as Essential by its own override, else its Subcategory's mark, else its Category's default from the settings; with none of those, it is unmarked. A Subcategory never moves to another Category: it is merged into one there, which moves every Transaction, Merchant and Subscription pointing at it.

A new Category given to a Merchant, Subscription or Transaction clears its Subcategory, unless one is given too. A correction with `teachMerchant` also has the Merchant learn the raw text and usually take that Category and Subcategory.

## Statements

Any period can be saved, replaced or deleted: Money has no Editable Window. A Statement for the same Account and period replaces the earlier one; any other overlap is refused, naming the Statement, so Claude asks the Owner which to keep.

A line dated before the period posted late. If another Statement of the Account already has it (same Day, amount and raw text), it is saved as a Duplicate and counted as skipped.

**Files**: each save downloads the Statement's files from Telegram into a new folder of the FileStore, as Nando never overwrites a file. Files Telegram had dropped are left out and named in the answer. Without a bucket, no files are kept and the answer says so. Any other failure is an error, and nothing is saved.

**Duplicates**: when a Statement is replaced or deleted, each counted line it no longer has makes one Duplicate copy on another Statement of the Account count instead, so no Transaction is lost when the copy that counted it goes.

**Reaching a Day**: an Account's Statements reach a Day when one covers it, or, for a savings or investment Account, when one states a balance on or after it. A month is Complete when every Account that holds it reaches its last Day.

## Totals

**Month-end balance**: the balance of the Statement ending nearest the month's last Day, within 10 Days. A bank's or card's must end on or before that Day, or it has the next month's movements in it. A savings or investment balance, read from a screenshot, may be a few Days later. A card's is what it owes, below 0, from its stated total when no balance is given.

**Transfers**: the money Transferred into an Account, less out of it, counts from its own Transfers when it has any, else from those of the other Accounts that name it. Return leaves it out.

**Comparisons**: a month compares with the month before and the average of up to 3 before, only among months that are part of the history (any Account tracked in them).

**A Category's page**: its total against the months before, its Subcategories' totals, its Expenses by Day, and its spending in each Complete month of the 12 ending with its own. Each month's figures are worked out once.

## Rates

Each month's Rate comes from Frankfurter, which publishes the European Central Bank's reference rates and needs no key. Its time series is at `/v1/<from>..<to>`. The Rate is the average of the month's published daily rates of a peso in yen, and the last published Day's. It is stored once the month has ended.

## Subscriptions

Nando only stores Subscriptions, and says which are late, so the Monthly Review can ask whether one was cancelled.

A missing charge can only show as far as the Statements reach. That is from the Statement with the Merchant's last charge, on the Account it was on, following the Account's Statements while each starts by the day after the one before ends, never past today. With no charge to go by, it is today. An inactive Subscription is never late, so no Statements are read for it.

A save reads what its answer needs before writing, so a failed read doesn't leave a saved Subscription that a retry would save again.

## Notifications

At the reminder time, Money sends the Statement Reminders due and the Monthly Review asks.

**Statement Reminders**: one per reminder group, on its day and again 3 Days later, while Statements of its Accounts are missing. A month waits for the Statements reaching its end. An Account that doesn't hold the month waits for the cycle that closed the day before the reminder's day.

**Monthly Reviews**: asked once a month is Complete. The first call ever sets the first month asked for, the one before. A month asked on an earlier Day is done. One asked today is asked again, in case the tick is retried, as Core sends each Notification ID once.

## The web app's reads

The Home Card shows the latest Complete month, looking back at most 36 months, or null before any. The Money screen shows only the months before today's that are part of the history and Complete; any other is 404. The Subscriptions page costs each active one a month in yen at last month's average Rate.
