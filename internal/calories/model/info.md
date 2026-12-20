# Calories' model

The Module's types, the interfaces of its repositories (one per MongoDB collection) and its JSON shapes. The JSON tags are the API: see [API.md](../API.md) and the README's "JSON shapes are the API".

## Days

Days have no collection. A Day's Consumed Calories come from its Entries, its Daily Limit from the Daily Limits, and its Steps and Burned Calories from its Health Sync and Treadmill Walks.

Nothing recorded isn't zero. An Unlogged Day's Consumed Calories are None, never 0 kcal, and it is never over or under the Daily Limit. A Day with nothing synced or logged has no Steps, never 0.

## Meals and Entries

- **Meal**: isn't tied to any Day. Deleting one archives it, as Entries still point to it.
- **Entry**: keeps the name and kcal it was logged with, so changing or archiving its Meal never alters a past Day.

## Daily Limits

Each **DailyLimit** is in force from the Day it was set until the next one, so past Days keep the limit they had. A second change on the same Day replaces the first. The very first one also covers every Day before it.

## Steps and Burned Calories (ADR 0015)

- **HealthSync**: a Day has at most one, and a later one replaces it. When the iPhone missed a Day's last sync, the Calories Assistant corrects it with the Health app's numbers, marked `Corrected`.
- **TreadmillWalk**: a Day can have any number. Its Steps are worked out from its km and the Owner's height when it is logged, and kept, so a new height doesn't change past walks.

## Weigh-ins (ADR 0012)

A week has at most one **WeighIn**, named by its Monday. The BMI is derived from it and the Owner's height in Core's settings, never stored.

## Optional values

What may be missing is a `mo.Option`, stored as explained in [Core's utils](../../core/utils/info.md#optional-values-in-mongodb). A missing text, such as a Meal's `Store`, is stored as `""`.

`MealJSON`'s texts stay pointers. Core writes a Tool's answer without escaping `&`, `<` and `>`, so Claude reads a store as the Owner wrote it, but a `mo.Option` writes its own JSON and always escapes them. Use a pointer for any text a Tool answers that may have them.
