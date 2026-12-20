# Travel's model

The Module's types, the interfaces of its repositories (one per MongoDB collection) and its JSON shapes. The JSON tags are the API: see [API.md](../API.md) and the README's "JSON shapes are the API".

Trips, Fares and the settings are the Owner's own data: the repo never names a Trip or the Companion (ADR 0013).

## Trips (ADR 0013)

A **Trip** is a journey the Owner may take, watched until they say it is Booked or Dropped.

- **Origins** and **Destinations** are airport or city codes.
- **Windows** are ranges of departure Days the Trip may fall in, and **Avoid** ranges it must not touch, both ends included.
- **Parties**: the Owner alone, or with the Companion, each with its adults.
- **Target Fares**: at most one per Party, the price per person below which the Owner wants to hear, and the Day they agreed it.
- **Notes**: free text the Travel Assistant keeps for itself.

### Stays (ADR 0016)

A Trip that needs a place to stay has Stays found for its Fares. Its **Stay Standard** is their bar: Nando refuses a Stay below its minimum stars (0 to 5, in halves), score (out of 10, in tenths) or reviews, or without free cancellation when that is asked. The Travel Assistant applies the rest, which is free text.

### Sharing (ADR 0017)

A Trip is shared with the Companion through its Drive folder, its Ranking Doc and its **Tentative Dates**: pairs of dates the Owner or the Companion picked, each with its Date Doc, open, booked or dropped. Only the Travel Assistant writes the Docs; Nando keeps their IDs.

## Fares (ADR 0013)

A **Fare Check** is one pass in which the Travel Assistant searches for Fares and records them: the Daily or Weekly one Nando asked for, or one the Owner asked for in the chat.

A **Fare** is one priced round trip found for a Trip and Party, always in JPY. Not every source prices the checked bags, so it says whether its total includes them. Only a Fare for the Party with the Companion has their **Leave Needed**: the days off they'd take, and with the remote days the settings allow.

A **Fare Alert** is a message the Travel Assistant sent about a Fare, kept so a later run doesn't tell it again. An urgent one went at once, outside the day's one message. The lowest Trip Total reason is only for a Trip with Stays.

## Stays (ADR 0016)

A **Stay** is one room, in one room type and rate, for a Fare's dates and Party. Its source's price may or may not include taxes; its **estimated total** is the full cost, with the taxes and resort fee the Travel Assistant estimated. A Fare's total and a Stay's estimated total make a **Trip Total**.

## Price Verdicts (ADR 0013)

Google Flights' judgement of a Trip's Party's price on some dates, low, typical or high, which Nando fetches through SerpApi. Asking again the same Day, in the Owner Time Zone, answers the one fetched without another call, unless the Trip's airports, cabin or adults changed since. SerpApi bills each call, answered or not, so each is kept, and the settings cap them per calendar month.

## Settings

One document. Until the Owner saves theirs: no Home, a Companion who works Monday to Friday, usually takes 7 days off for a trip and may work 2 days remotely from the destination, 250 SerpApi calls a month, and both Fare Checks off, daily at 08:30 and weekly on Sundays at 10:00.

The **Companion** is who travels with the Owner, and what the Travel Assistant needs to work out their Leave Needed from their calendars: their own calendars, read only, their work weekdays and public holidays, their Google account, which a sharing Trip's folder is shared with, the calendar they share with the Owner, where the **Weekly Review** goes on the Weekly Fare Check's weekday, and the language the Docs give first, before English.

## Optional values

What may be missing is a `mo.Option`, stored as explained in [Core's utils](../../core/utils/info.md#optional-values-in-mongodb).

Optional texts in a shape a Tool answers stay pointers, and so do structs that hold texts: `FareStatsJSON`'s Fares and Trip Totals, and the Companion's texts in `SettingsJSON`. Core writes a Tool's answer without escaping `&`, `<` and `>`, so Claude reads a booking URL as it was found, but a `mo.Option` writes its own JSON and always escapes them. The overview's shapes, which only the web app reads, use `mo.Option`: routes escape them either way.
