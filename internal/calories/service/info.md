# Calories' services

What the Module does, one service per area. Each has its own routes and Tools; what they take and answer is in [API.md](../API.md), and the types are explained in [the model's info.md](../model/info.md).

The web app only reads, but for its one-tap log of a Meal from the quick list. The Calories Assistant writes, through the Tools (#141), and the Owner's iPhone sends Health Syncs.

## What can be changed

- Entries, Treadmill Walks and Health Sync corrections: only on a Day in the Editable Window, today and the 7 Days before it.
- Weigh-ins: only this week's and last week's.
- Daily Limit: only from today on.

A Tool call that breaks a rule is refused with a message for Claude, and changes nothing.

## Meals

The **quick list** is the order Meals are offered in: pinned ones first, then the most logged in the last 30 Days, today included, then by name. It counts Entries, not Servings.

## Health Syncs (ADR 0015)

The Health Sync Shortcut calls the Module's only route open to Sync Keys.

- Only today and yesterday are taken. While the Owner travels, the iPhone's Days may not be the Owner Time Zone's, so any other Day is left out and the rest still land.
- If one Day is malformed, none is taken.
- Health's sums are often fractional, so a number that isn't whole is answered with how to fix it in the Shortcut.

## Treadmill Walks (ADR 0015)

- **Steps**: km over a stride of 0.415 of the Owner's height. There are none until the height is set in Core's settings.
- **kcal**: what the treadmill's screen says. Without it, it is estimated as 0.5 × the latest Weigh-in's kg × km, and marked as an estimate. With no Weigh-in either, the walk is refused, so that Claude asks the Owner for the screen's kcal.
- Correcting the km works out the Steps again, with the height set now, and the kcal only if it was an estimate.

## Notifications

The **NotificationsService** is asked at every tick what is due in its half hour, in the Owner Time Zone. Core sends each Notification ID once.

- The **no-Entries reminder** and the **evening summary** are daily, at the times in the settings. If both are due at once, only the summary is sent, as it already says when nothing was logged.
- The **Weigh-in reminder** is weekly, and its ID uses the week's Monday.
- **Steps haven't synced** has no setting. It is due once no Health Sync came for 48 hours, and its ID uses the last one's Day, so it is sent once for each gap. It stops being due after a week: Core forgets what it sent after 30 days, so a gap that never ends would be told again each month. Before the first Health Sync ever, there is nothing to tell.

## Settings

Settings saved before the Weigh-in reminder moved here from Core (ADR 0012) have none, so it is off, at its default time.
