# Travel's services

What the Module does, one service per area. Each has its own routes and Tools; what they take and answer is in [API.md](../API.md), and the types are explained in [the model's info.md](../model/info.md).

Only the Travel Assistant reads and changes Trips, through the Tools. The web app only reads (ADR 0013).

## Trips

A new Trip starts Watching, leaves from the settings' home, in economy with 1 checked bag and at most 1 stop, welcomes Separate Tickets, and is priced for the Owner alone. A change touches only the fields sent.

- **Checks**: a name of 1 to 100 characters; origins and destinations as 3 capital letters, none twice; 1 to 60 nights; at least one window; Days as YYYY-MM-DD, from not after to; avoid ranges that don't cover a whole window, alone or together; a known cabin, 0 to 2 checked bags and 0 to 3 stops; one or two Parties, the Owner alone as 1 adult, or with the Companion as 2 to 9.
- A window over before today is refused only when windows are sent, and a Companion Party without a Companion only when Parties are sent, so an old Trip can still be changed.
- **Stay Standard**: stars 0 to 5 in halves, a score 0 to 10 in tenths, reviews 0 or more. Areas and property types are trimmed.
- **Statuses**: Watching, Booked or Dropped, with the Day each changed. Only Watching Trips are searched. Back to Watching needs a window that isn't over.
- A Party removed takes its Target Fare with it: added back, the Owner agrees a fare again.
- Sharing turns off when the Trip has no `with_companion` Party.

**Deleting a Trip**: its Fares, Price Verdicts, Fare Alerts and Stays go first, so a half-done delete can be run again. After the Trip, its Fares, Stays and Fare Alerts are deleted once more, for any a Fare Check recorded meanwhile.

**Target Fares**: per person in JPY, above 0, set only once the Owner agreed it. Null clears it, and leaving it out is refused, so a call that forgot it can't clear an agreed fare. The answer reads the Trip again, with any other Party's fare set meanwhile.

## Tentative Dates and sharing (ADR 0017)

Sharing needs the Companion's email, the calendar the two share, and a `with_companion` Party. Nando keeps only the Drive folder's and the Docs' IDs.

Tentative Dates are only for a shared Trip, and picked by the Owner or the Companion, never Claude. They must fit as a Fare's dates would, and can't be added twice. They're found by their dates, and only `docId` and `status` change. Adds and updates are atomic, and the answer reads the Trip again.

## Fare Checks

A start answers when the last finished check of each kind finished, or null. Fares and Stays are recorded only in an unfinished check, each kept or refused on its own, by its place in the list sent. Finishing sets its sources, summary and errors.

**Recording a Fare**: for a Watching Trip and one of its Parties, with a known source and cabin, a total over 0 (JPY, the whole Party), and an `https://` booking link if it has one. The per-person price is the total over the adults, rounded. `leaveNeeded` is required for the Party with the Companion, and only for it, with 0 ≤ withRemoteDays ≤ days.

**A Fare fits its Trip** if it is for one of its Parties, departs in a window, has nights in range, touches no avoid range, flies out from an origin to a destination and back, has no more stops each way than allowed, is in the Trip's cabin or better, and is on Separate Tickets only when the Trip welcomes them. A leg with no flights or airport codes passes, as some sources give none. Recording refuses a Fare that doesn't fit. One that stops fitting after the Trip changes is left out of stats and lists, but kept in case the Trip changes back.

**Fare Alerts**: recorded after the Owner is told, so a later run doesn't repeat them. Reasons must be known and not repeated, and a Fare that no longer fits is refused. `lowest_trip_total` needs a Trip with Stays and a Stay for the Fare that meets the Stay Standard. Listing defaults to the last 30 days. An unknown Trip or Party is refused rather than answered with none, which would read as none sent, and get them sent again.

**Stats**: weeks run Monday to Sunday in the Owner Time Zone. They give the lowest ever, the best this week and last week, and the cheapest per departure week. `top` is the 3 cheapest found in the last 7 days, each itinerary once: same dates, same flights each way, and Separate Tickets or not. For a Trip with Stays, they add the lowest Trip Total, this week's and last week's (by when the Stay was found), and each week's.

## Stays (ADR 0016)

One property, room type and rate, for one room for the Fare's Party, in JPY for the whole stay. `estimatedTotal` adds any taxes and resort fee to the source's own price.

- **A Stay fits** if the Trip needs Stays, it checks out on the Fare's return date, checks in from the Day before the Fare departs to the Day after, and meets the Stay Standard.
- A **Trip Total** is the Fare's total plus the Stay's `estimatedTotal`, and lists are cheapest first. The best current one needs both its Fare and Stay found in the last 7 days.
- A Fare or Trip deleted meanwhile leaves its Stays out, as deleting a Trip deletes Fares before Stays.
- On a Trip's page, a top Fare stands for its itinerary, with at most 3 Stays recorded for any Fare of it, cheapest first, a room found again counted once.

## Price Verdicts (ADR 0013)

Google Flights' judgement through SerpApi, fetched by Nando so the key stays on the server. No key turns them off.

- Only for a Watching Trip, with dates that don't depart before today.
- Asking again the same Day for the same dates and search answers the stored verdict. The search is kept without the key, so a Trip changed since is asked again.
- One is fetched at a time, so two asks at once can't both pass the limit or call for the same dates.
- The monthly limit counts SerpApi calls in the calendar month, in the Owner Time Zone, answered or not, each counted before it's sent.
- Errors never carry the request, whose URL holds the key.
- A verdict keeps the last 60 points of price history and the cheapest offer. Listing answers the latest 20, newest first.

## The overview (routes)

- **Trips**: Watching first, then by name. Each Party's line has its best Fare from the last 7 days, the change since last week, its Target Fare, its latest verdict's level and its best Trip Total.
- **A Trip's page** reads the Fares once, so the stats and the history agree: each Day's best per person, the best single-ticket Fare beside Separate Tickets, and the last 5 verdicts.
- **The Home Card** for a Watching Trip shows the cheaper Party's best now, and whether it went down, stayed flat or went up since last week, only when both weeks have a best.

## Settings

Until saved: no home, a Companion working weekdays with 7 usual leave days and 2 remote days, 250 Price Verdicts a month, a Daily Fare Check at 08:30 and a Weekly one on Sunday at 10:00, both off. Settings saved before the Fare Checks read as both off at their defaults, and before the Weekly Review as 20:00 for 60 minutes.

- A save changes only the fields sent, within the Companion and both Fare Checks too, and refuses one that sends nothing.
- Limits: 0 to 10,000 verdicts a month, 0 to 30 leave days, 0 to 2 remote days, a review of 15 to 180 minutes, times on the hour or half hour.
- The Companion's email is a bare address or empty. `docsLanguage` is a BCP 47 tag, never English, as the Docs always have English. An empty name means no Companion.

## Notifications (ADR 0013)

The Daily and Weekly Fare Checks are asks for work at their times, in the Owner Time Zone. On the weekly one's weekday only it is asked, as it covers the daily's work. Neither is asked while no Trip is Watching. The weekly ask's ID uses the week's Monday, so it comes once a week even if the weekday changes midweek.
