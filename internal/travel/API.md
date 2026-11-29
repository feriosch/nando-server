# Travel API

The Travel Module watches flight prices for the Owner's Trips, and the prices of places to stay for those that need one, through the Travel Assistant ([ADR 0013](../../docs/adr/0013-travel-watches-fares-through-the-travel-assistant.md), [ADR 0016](../../docs/adr/0016-travel-watches-stays-too.md)). The Travel Assistant reads and writes everything through the Module's [Tools](#tools), over the Owner's Connector. The web app only reads Travel, through the [routes](#routes) under `/api/travel/`, which, like all of `/api/`, need a valid Session cookie (see [Core's API](../core/API.md)). Errors are a status code with a short plain-text message.

The repo is public, so nothing here names a real Trip, place, date or person. Those are the Owner's data, held only in the `travel` database.

## Settings

One document, the Owner's own:

```json
{
  "home": ["AAA"],
  "companion": {
    "name": "Sam",
    "calendars": ["sam@example.com"],
    "workWeekdays": ["monday", "tuesday", "wednesday", "thursday", "friday"],
    "holidayCalendar": "holidays@example.com",
    "usualLeaveDays": 7,
    "remoteDaysAbroad": 2,
    "email": "sam@example.com",
    "sharedCalendar": "shared@example.com",
    "docsLanguage": "ja",
    "weeklyReview": {"time": "20:00", "minutes": 60}
  },
  "serpApiMonthlyLimit": 250,
  "dailyFareCheck": {"enabled": false, "time": "08:30"},
  "weeklyFareCheck": {"enabled": false, "weekday": "sunday", "time": "10:00"}
}
```

- `home`: the airport or city codes the Owner's Trips leave from unless a Trip says otherwise. Each is 3 capital letters, such as an IATA airport or city code, and none comes twice. Empty until set.
- `companion`: who travels with the Owner in a Party with the Companion. The Travel Assistant reads their `calendars` and `holidayCalendar` (Google Calendar IDs) to work out Leave Needed, and never changes them. There is no Companion while `name` is empty, as it is until set.
  - `workWeekdays`: the weekdays they work, each once: Monday to Friday until changed.
  - `usualLeaveDays`: how many days off one trip may usually take, 0 to 30: 7 until changed.
  - `remoteDaysAbroad`: how many workdays they may work remotely from the destination, 0 to 2: 2 until changed.
  - For sharing a Trip with them ([ADR 0017](../../docs/adr/0017-travel-shares-tentative-dates-with-the-companion.md)):
    - `email`: their Google account's address, which a sharing Trip's folder is shared with, or empty.
    - `sharedCalendar`: the Google Calendar ID of the calendar the Owner and they share, where the Weekly Review goes.
    - `docsLanguage`: a BCP 47 tag, such as `ja`, for the language the Docs give first, before English; empty means English only.
    - `weeklyReview`: `{time, minutes}`, when the Weekly Review starts on the Weekly Fare Check's weekday (on the hour or half hour, in the Owner Time Zone) and how long it lasts, 15 to 180 minutes: `{"time": "20:00", "minutes": 60}` until changed.
- `dailyFareCheck`, `weeklyFareCheck`: when Nando asks the Travel Assistant for the Daily and the Weekly Fare Check (see [Notifications](#notifications)). Times are on the hour or half hour, in the Owner Time Zone: set the daily one after the Gmail Digest's, so the night's Price Alerts are filed first; Nando doesn't check it. Both are off until turned on: the daily one at 08:30, the weekly one on Sunday at 10:00.
- `serpApiMonthlyLimit`: the most Price Verdicts Nando fetches from SerpApi in a calendar month, 0 to 10,000: SerpApi's free 250 until changed.

## Trips

A Trip is a journey the Owner may take: a round trip from `origins` to `destinations`, watched until the Owner books it or drops it. Trips are the Owner's own data, set up through the Tools below.

```json
{
  "id": "6af05d493ea403a78bf5997b",
  "name": "Beach week",
  "origins": ["AAA"],
  "destinations": ["BBB"],
  "nights": {"min": 6, "max": 9},
  "windows": [{"from": "2027-05-10", "to": "2027-06-30", "note": ""}],
  "avoid": [{"from": "2027-05-29", "to": "2027-06-06", "reason": "a wedding"}],
  "cabin": "economy",
  "checkedBags": 1,
  "maxStops": 1,
  "separateTickets": true,
  "parties": [{"key": "owner", "adults": 1}, {"key": "with_companion", "adults": 2}],
  "status": "watching",
  "statusChangedOn": "2026-11-22",
  "notes": "",
  "stays": true,
  "stayStandard": {
    "minStars": 4, "minScore": 8.2, "minReviews": 1000, "freeCancellation": true,
    "areas": "near the beach", "propertyTypes": "hotels", "mustHaves": ["a pool"], "niceToHaves": ["a sea view", "breakfast"]
  }
}
```

- `name`: 1 to 100 characters, trimmed.
- `origins`, `destinations`: codes as in the settings' `home`, at least one each. `origins` is the settings' `home` unless sent; a new Trip needs one or the other.
- `nights`: the stay, `1 ≤ min ≤ max ≤ 60`.
- `windows`: at least one range of departure dates, `from` to `to` included, written `YYYY-MM-DD`. A window sent must not be over before today.
- `avoid`: ranges of dates the trip must not touch, which must leave a Day to depart on in every window, alone or together.
- `cabin`: `economy` (until changed), `premium_economy`, `business` or `first`.
- `checkedBags`: per person, 0 to 2: 1 until changed. `maxStops`: each way, 0 to 3: 1 until changed.
- `separateTickets`: whether Fares on Separate Tickets are welcome: `true` until changed.
- `parties`: one or two, each once: `owner`, the Owner alone as 1 adult (the only Party until changed), and `with_companion`, 2 to 9 adults, which needs a Companion in the settings when `parties` is sent.
- `status`: `watching`, `booked` or `dropped`, since `statusChangedOn`, a Day in the Owner Time Zone. Only a Watching Trip is searched.
- `notes`: free text the Travel Assistant keeps for itself.
- `targetFares`: `[{party, perPerson, agreedOn}]`, at most one per Party: the price per person, in JPY, below which the Owner wants to hear, and the Day they agreed it. Only `travel_set_target_fare` sets it, and removing a Party from the Trip clears that Party's, so adding it again needs the Owner's agreement again.
- `sharing`: `{enabled, folderId, rankingDocId, tentativeDates}`, how the Trip is shared with the Companion ([ADR 0017](../../docs/adr/0017-travel-shares-tentative-dates-with-the-companion.md)). Off until changed, and only the fields sent change.
  - Turning `enabled` on needs the settings' `companion.email` and `sharedCalendar` and a `with_companion` Party. Removing that Party turns it off.
  - `folderId` and `rankingDocId` are Google Drive IDs the Travel Assistant keeps.
  - `tentativeDates`: `[{departDate, returnDate, docId, status, addedOn}]`, the dates the Owner or the Companion picked, each with its Date Doc's `docId` and `status` `open`, `booked` or `dropped`. They must fit the Trip as a Fare's dates would, each pair once, and are changed only by their own Tools.
- `stays`: whether the Trip needs a place to stay, so [Stays](#stays) are found for its Fares: `false` until changed.
- `stayStandard`: the bar the Trip's Stays must meet. Only the fields sent change, and everything starts empty or 0, so nothing is refused until it is set.
  - Nando refuses a Stay below `minStars` (0 to 5, in halves), `minScore` (a review score out of 10, in tenths) or `minReviews` (0 or more), or without free cancellation when `freeCancellation` is `true`.
  - `areas`, `propertyTypes`, `mustHaves` and `niceToHaves` are free text, which the Travel Assistant applies and Nando can't check. A nice-to-have is never required: the Travel Assistant shows what it adds.

## Fare Checks and Fares

A **Fare Check** is one pass in which the Travel Assistant searches for Fares: `daily` or `weekly`, which Nando asks for, or `asked`, by the Owner in the chat. The run starts one, records the Fares it finds in it, and finishes it.

```json
{
  "id": "6af05d493ea403a78bf5997c",
  "kind": "daily",
  "startedAt": "2026-11-22T12:00:00Z",
  "finishedAt": "2026-11-22T12:20:00Z",
  "sources": ["kiwi", "slicktrip"],
  "summary": "2 new lows",
  "errors": ["expedia timed out"]
}
```

A **Fare** is one priced round trip found for a Watching Trip and one of its Parties. Fares are kept as long as their Trip. Each must fit its Trip when recorded (below). After the Trip changes, the Fares that no longer fit it stay stored, but `travel_fare_stats`, the Trip's page, the list of Trips and the Home Cards leave them out, until the Trip changes back.

```json
{
  "id": "6af05d493ea403a78bf5997d",
  "tripId": "6af05d493ea403a78bf5997b",
  "party": "with_companion",
  "checkId": "6af05d493ea403a78bf5997c",
  "foundAt": "2026-11-22T12:05:00Z",
  "source": "kiwi",
  "departDate": "2027-05-12",
  "returnDate": "2027-05-19",
  "nights": 7,
  "outbound": {"flights": [{"carrier": "XX", "number": "XX1", "from": "AAA", "to": "BBB", "departs": "2027-05-12T10:00", "arrives": "2027-05-12T22:00"}], "stops": 0, "durationMinutes": 480},
  "inbound": {"flights": [{"carrier": "XX", "number": "XX2", "from": "BBB", "to": "AAA", "departs": "2027-05-19T10:00", "arrives": "2027-05-20T14:00"}], "stops": 0, "durationMinutes": 540},
  "separateTickets": false,
  "cabin": "economy",
  "bagsIncluded": true,
  "currency": "JPY",
  "total": 220461,
  "perPerson": 110231,
  "bookingUrl": "https://fares.example.com/1",
  "leaveNeeded": {"days": 5, "withRemoteDays": 3}
}
```

- `source`: `kiwi`, `expedia`, `skiplagged`, `slicktrip`, `price_alert` or `other`.
- `departDate`, `returnDate`: the departure must fall in one of the Trip's windows, the stay (`nights`, which Nando works out) in its range, and the whole trip clear of its `avoid` ranges.
- `outbound`, `inbound`: when they list flights, out from one of the Trip's `origins` to one of its `destinations`, and back the other way.
- `stops`: each way, at most the Trip's `maxStops`. `cabin`: the Trip's or a better one.
- `separateTickets`: only on a Trip that welcomes them.
- `bagsIncluded`: whether `total` includes the Trip's checked bags, which not every source prices.
- `total`: JPY, more than 0, for the whole Party. Nando works out `perPerson`, rounded, from the Party's adults.
- `bookingUrl`: an `https://` link, or empty.
- `leaveNeeded`: needed on a `with_companion` Fare, and only there: the Companion's days off, and with the remote days the settings allow (`0 ≤ withRemoteDays ≤ days`). The Travel Assistant works it out from their calendars; Nando never reads them.

## Stays

A **Stay** is one priced place to stay, found in a Fare Check for the dates of one Fare of a Watching Trip with `stays` on: one property, in one room type and rate, for one room for the Fare's Party. The same property's room with a better view is a second Stay. Stays are kept as long as their Trip.

```json
{
  "id": "6af05d493ea403a78bf5997f",
  "fareId": "6af05d493ea403a78bf5997d",
  "tripId": "6af05d493ea403a78bf5997b",
  "party": "with_companion",
  "checkId": "6af05d493ea403a78bf5997c",
  "foundAt": "2026-11-22T12:06:00Z",
  "source": "slicktrip",
  "propertyId": "p-123",
  "propertyName": "Hotel One",
  "area": "near the beach",
  "stars": 4,
  "score": 8.5,
  "reviews": 2400,
  "roomType": "Standard King",
  "breakfastIncluded": false,
  "freeCancellationUntil": "2027-05-05T23:59:00Z",
  "extras": ["a sea view"],
  "checkIn": "2027-05-12",
  "checkOut": "2027-05-19",
  "nights": 7,
  "currency": "JPY",
  "sourceTotal": 200000,
  "sourceIncludes": "no",
  "estimatedTotal": 260000,
  "taxes": 37000,
  "resortFee": 23000,
  "estimated": true,
  "bookingUrl": "https://stays.example.com/1",
  "tripTotal": 480461
}
```

- `source`: `slicktrip`, `booking`, `expedia` or `other`. `propertyId` is the property's ID there, to price it again.
- `propertyName`: needed. `stars`: 0 to 5. `score`: a review score out of 10; a source on 5 points is doubled. `reviews`: 0 or more.
- `freeCancellationUntil`: RFC 3339, or `null` when the rate can't be cancelled for free.
- `extras`: the nice-to-haves of the Stay Standard it has.
- `checkIn`, `checkOut`: the nights at the destination, at least one. `checkOut` is the Fare's `returnDate`, and `checkIn` the Day its outbound lands: from the Day before its `departDate` (when the Owner asks to have the room on landing) to the Day after. Nando works out `nights`.
- `sourceTotal`: JPY, more than 0, for the whole stay, as the source shows it. `sourceIncludes`: whether it includes taxes, `yes`, `no` or `unclear`.
- `estimatedTotal`: the full cost, at least `sourceTotal`, with `taxes` and `resortFee` its parts the Travel Assistant added (JPY, or `null`). Nando sets `estimated` when it is more than `sourceTotal`. Compare a Stay only with its own source's history: sources disagree on what their price includes.
- `bookingUrl`: an `https://` link, or empty.
- `tripTotal`: the **Trip Total**, the Fare's `total` plus `estimatedTotal`, as read.
- A Stay must meet its Trip's `stayStandard` when recorded. After the Trip changes, a Stay that no longer fits it stays stored, but the lists and stats leave it out until it fits again: when its Fare no longer fits, when `stays` is turned off, or when it is below a raised Stay Standard.

## Price Verdicts

A **Price Verdict** is Google's judgement of a Trip's Party's price on some dates, from Google Flights. Nando fetches it itself, through SerpApi, with a key that never leaves the server ([ADR 0013](../../docs/adr/0013-travel-watches-fares-through-the-travel-assistant.md)). Prices are JPY, for the whole Party.

```json
{
  "tripId": "6af05d493ea403a78bf5997b",
  "party": "owner",
  "departDate": "2027-05-12",
  "returnDate": "2027-05-19",
  "level": "low",
  "lowestPrice": 221000,
  "typicalRange": [240000, 300000],
  "history": [[1795000000, 250000], [1795172800, 221000]],
  "cheapestPrice": 221000,
  "cheapestAirlines": ["Air Z"],
  "fetchedAt": "2026-11-22T12:00:00Z"
}
```

- `level`: `low`, `typical` or `high`, as Google says. `history` is Google's price history, `[Unix seconds, price]`, its last 60 points.
- `cheapestPrice`, `cheapestAirlines`: the cheapest offer Google showed with it.
- Only a Watching Trip's verdicts are fetched, and only for dates leaving today or later.
- Asking again the same Day, in the Owner Time Zone, for the same Trip, Party and dates answers the verdict already fetched, without calling SerpApi, unless the Trip's airports, cabin or adults changed since.
- Each call to SerpApi counts toward the settings' `serpApiMonthlyLimit` for the calendar month, in the Owner Time Zone, answered or not, as SerpApi bills it. Past it, a new verdict is refused, saying when the month turns.
- Without `SERPAPI_KEY`, every new verdict is refused. Fares are still recorded.
- A call SerpApi refuses, fails, or answers without a verdict is refused, and nothing is kept.

## Fare Alerts

A **Fare Alert** is the Travel Assistant's message to the Owner about a Fare worth acting on. The run records each one it sends, so a later run doesn't send it again:

```json
{
  "id": "6af05d493ea403a78bf5997e",
  "fareId": "6af05d493ea403a78bf5997d",
  "tripId": "6af05d493ea403a78bf5997b",
  "party": "owner",
  "reasons": ["lowest_seen", "low_verdict"],
  "urgent": false,
  "sentAt": "2026-11-22T12:10:00Z"
}
```

- `reasons`: at least one, each once: `lowest_seen`, `low_verdict`, `big_drop`, `below_target`, `ending_soon` or `lowest_trip_total`. `lowest_trip_total`, the lowest Trip Total seen, is only for a Fare of a Trip with `stays` on that has a Stay which fits.
- `urgent`: whether it went at once, outside the day's one Travel message.

## Notifications

Travel's Notifications ask the Travel Assistant for work (ADR 0009, ADR 0013): each waits in the Travel Talk and wakes a run, which answers it.

- **Daily Fare Check**, `✈️ Daily Fare Check`, at `dailyFareCheck.time`, except on the Weekly Fare Check's weekday while it is on.
- **Weekly Fare Check**, `✈️ Weekly Fare Check`, on `weeklyFareCheck.weekday` at its time.
- Neither is sent while no Trip is Watching.

## Routes

Every route is a `GET`. Prices are JPY per person unless named `total`; a Fare is as in [Fare Checks and Fares](#fare-checks-and-fares), a Stay as in [Stays](#stays), a Price Verdict as in [Price Verdicts](#price-verdicts). A **Trip Total** is `{total, fare, stay}`: a Fare, a Stay for its dates, and what they cost together for the Party. Only Stays that meet the Trip's Stay Standard make one, and every Trip Total below is `null` for a Trip without `stays`.

### `GET /api/travel/trips`

`200`: every Trip, Watching ones first, each group by name. For each Party: `best`, its best Fare now, the cheapest found in the last 7 days; `sinceLastWeek`, this week's best per person less last week's; `targetFare`; `verdictLevel`, its latest Price Verdict's level; and `bestTripTotal`, its best Trip Total now, whose Fare and Stay were both found in the last 7 days. Each is `null` when there is none.

```json
{
  "trips": [
    {
      "id": "6af05d493ea403a78bf5997b",
      "name": "Beach week",
      "origins": ["AAA"],
      "destinations": ["BBB"],
      "status": "watching",
      "parties": [
        {"key": "owner", "adults": 1, "best": {"…": "a Fare"}, "sinceLastWeek": -10000, "targetFare": 110000, "verdictLevel": "low",
         "bestTripTotal": {"total": 480461, "fare": {"…": "a Fare"}, "stay": {"…": "a Stay"}}}
      ]
    }
  ]
}
```

### `GET /api/travel/trips/{id}`

`200`: the Trip, as the Tools answer it, with its `stays` and `stayStandard`, and for each Party:

- `history`: `[{day, perPerson}]`, the best per person on each Day Fares were found, oldest first: the line chart.
- `byWeek`: `[{week, fare, tripTotal}]`, the cheapest Fare departing in each week, by its Monday, and the cheapest Trip Total departing then, or `null`: the heat map.
- `top`: the 3 cheapest itineraries found in the last 7 days, each a Fare with its `stays`: the best 3 Stays recorded for its itinerary, each room once, each with its `tripTotal` with this Fare, the cheapest first (`[]` when none meets the Stay Standard, `null` for a Trip without Stays).
- `bestSingleTicket`: the cheapest current Fare on one ticket, to show beside one on Separate Tickets, or `null`.
- `verdicts`: its latest 5 Price Verdicts, newest first.
- `targetFare`: or `null`.

`404` for an unknown `id`.

### `GET /api/travel/cards`

`200`: one Home Card per Watching Trip, by name: the cheaper Party's best per person now (found in the last 7 days), which Party, and its `trend`, this week's best against last week's, (`down`, `flat` or `up`). `party`, `perPerson` and `trend` are `null` without a Fare, `trend` also without a best last week. `bestTripTotal` is that Party's best Trip Total now, as in the list of Trips, or `null`.

```json
{"cards": [{"tripId": "6af05d493ea403a78bf5997b", "name": "Beach week", "party": "owner", "perPerson": 120000, "trend": "down",
            "bestTripTotal": {"total": 480461, "fare": {"…": "a Fare"}, "stay": {"…": "a Stay"}}}]}
```

### `GET /api/travel/settings`

`200`: the [settings](#settings), for Travel's Settings Section, which only shows them: the Travel Assistant changes them.

## Tools

Each Tool answers JSON. A Tool refuses what it can't do with a message saying why, and changes nothing.

### Look up (`readOnlyHint`)

| Tool | Arguments | What it does |
| --- | --- | --- |
| `travel_get_settings` | none | Answers the settings |
| `travel_list_trips` | `status`: `watching` (when left out), `booked`, `dropped` or `all` | Answers `{trips}`, by name, ignoring case |
| `travel_get_trip` | `id` | Answers the Trip |
| `travel_list_fare_alerts` | `tripId`, `party`; `since` (RFC 3339; 30 days ago when left out) | Answers `{alerts}`, the Fare Alerts sent since then, newest first |
| `travel_list_price_verdicts` | `tripId`, `party` | Answers `{verdicts}`, the latest 20 fetched, newest first |
| `travel_fare_stats` | `tripId`, `party` | Answers what that Party's Fares say: `lowestEver`; `bestThisWeek` and `bestLastWeek`, by when they were found, weeks running Monday to Sunday in the Owner Time Zone (each `null` when there is none); `byWeek`, `[{week, fare}]`, the cheapest Fare departing in each week, by its Monday; `top`, the 3 cheapest itineraries found in the last 7 days, each once however many checks found it; `targetFare`, the Party's Target Fare per person, or `null`; and, for a Trip with `stays` on, `lowestTripTotal`, `tripTotalThisWeek` and `tripTotalLastWeek`, by when their Stay was found, each `{total, fare, stay}` or `null` (always `null` without Stays), and each `byWeek` entry's `tripTotal`, the cheapest Trip Total departing that week, or `null` |
| `travel_list_stays` | `fareId`, or `tripId` and `party` | Answers `{stays}`, that Fare's or Party's Stays that fit today, each with its `tripTotal`, the cheapest Trip Total first. A Party the Trip doesn't have is refused, not answered with none |

### Write

| Tool | Arguments | What it does |
| --- | --- | --- |
| `travel_save_settings` | `home`; `companion` `{name, calendars, workWeekdays, holidayCalendar, usualLeaveDays, remoteDaysAbroad}`; `serpApiMonthlyLimit` | Changes the settings. Only the fields sent change, within `companion` too, and at least one must come. Refuses the whole save if any field is wrong. Answers the settings |
| `travel_save_trip` | `id`; any Trip field | Without `id`, creates a Watching Trip: `name`, `destinations`, `nights` and `windows` are needed, and the rest start as above. With `id`, changes only the fields sent. Refuses the whole save if the Trip it would make is wrong. Answers the Trip |
| `travel_start_fare_check` | `kind`: `daily`, `weekly` or `asked` | Starts a Fare Check. Answers `{id, lastFinished}`: when the last finished check of each kind finished, or `null` |
| `travel_record_fares` | `checkId`, `fares` | Records each Fare sent (without the fields Nando sets) in that unfinished Fare Check, or refuses it with why. Answers `{recorded: [{index, id}], refused: [{index, reason}]}`, by place in the list sent |
| `travel_record_stays` | `checkId`, `stays` | Records each Stay sent (without the fields Nando sets) in that unfinished Fare Check, or refuses it with why. Answers `{recorded: [{index, id}], refused: [{index, reason}]}`, by place in the list sent |
| `travel_finish_fare_check` | `id`; `sources`, `summary`, `errors` | Finishes the Fare Check, once. Answers it |
| `travel_get_price_verdict` | `tripId`, `party`, `departDate`, `returnDate` | Answers today's Price Verdict on those dates, fetching it from SerpApi when there is none yet |
| `travel_record_fare_alert` | `fareId`, `reasons`; `urgent` | Records a Fare Alert the Travel Assistant just sent about that Fare, refusing one for a Fare that no longer fits its Trip. Answers it |
| `travel_add_tentative_date` | `tripId`, `departDate`, `returnDate`; `docId` | Adds a Tentative Date the Owner or the Companion picked, refusing one that doesn't fit the Trip or is there already. Answers the Trip |
| `travel_update_tentative_date` | `tripId`, `departDate`, `returnDate`; `docId`, `status` | Changes the fields sent of the Tentative Date with those dates. Answers the Trip |
| `travel_set_target_fare` | `tripId`, `party`, `perPerson` (or `null`) | Sets that Party's Target Fare from today, once the Owner agreed it, or clears it. Answers the Trip |
| `travel_set_trip_status` | `id`, `status` | Sets the Trip to `watching`, `booked` or `dropped`, from today, changing nothing else. A Trip is watched again only while one of its windows isn't over. The Travel Assistant asks the Owner before dropping one. Answers the Trip |

### Delete (`destructiveHint`)

The Travel Assistant asks the Owner before this, and prefers `booked` or `dropped`.

| Tool | Arguments | What it does |
| --- | --- | --- |
| `travel_delete_trip` | `id` | Deletes the Trip for good, with its Fares, Stays, Price Verdicts and Fare Alerts. Answers `{deleted: id}` |
