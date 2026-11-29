# Travel watches Stays too, judged with their Fare as one Trip Total

ADR 0013 left hotels for later, once fares worked. Fares work, and some Trips need a place to stay as well: for those, the cheapest week to fly isn't always the cheapest week to go, because hotels move on their own. Others don't, such as a Trip where the Owner stays with family. So a Trip can now ask for **Stays**, and the Travel Assistant judges each good Fare together with the best Stays for its dates, as one **Trip Total**. Cheapest isn't the goal: the Owner and the Companion want an affordable trip in a comfortable, hotel-style place, so a Stay must first meet the Trip's **Stay Standard**.

## Decisions

- **Stays are asked for per Trip.** A Trip has Stays on or off, off by default. Only a Watching Trip with Stays on gets Stays searched.
- **A Stay is one property, for one Fare's dates, in one room type and rate**, for one room for its Party's adults. It holds:
  - the property's name, the source and the property's ID there, its stars, review score and number of reviews, its area, and a booking link;
  - the room type, whether breakfast is included, and the free-cancellation deadline;
  - the source's own price, and the **estimated full total** (see below).
  - So one property can have two Stays on the same dates, such as its standard room and its ocean-view room.
- **The Stay Standard is the bar a Stay must meet, kept on the Trip**, so it can differ from Trip to Trip. Like the Trip itself, it is the Owner's data, set in the Travel chat and held only in the Travel database, never in the repo.
  - Structured, and enforced by Nando, which refuses a Stay that misses one, as it refuses a Fare with too many stops: the lowest stars, the lowest review score, the fewest reviews, and whether free cancellation is required.
  - Free text, applied by the Travel Assistant, which Nando can't check: the areas, the property types (hotel-style only, or also apartments), the other must-haves, and the **nice-to-haves**.
  - A nice-to-have is never required. The Assistant shows what it adds instead, such as "+¥6,000/night for an ocean view at the same hotel", or an ocean-view room priced as a second Stay, and the Owner chooses. A better view is priced only for the top Stays, and the most expensive kind (such as oceanfront) only when it costs at most 1.3 times the standard room.
- **The Trip Total is a Fare's total plus a Stay's estimated full total**, for the Party. Sources disagree on what their price includes, by 30% or more for the same room, and none shows a resort fee as a number. So the Assistant estimates the full cost: the source's price, plus the destination's lodging taxes when the source leaves them out, plus any resort fee the property states, times the nights. A total with an estimated part is marked "≈". The source's own price is kept beside the estimate, so it can always be checked.
- **A Stay's nights are its Fare's nights at the destination**: check-in on the Day the outbound flight lands, check-out on the Day the return flight leaves. The arrival time is shown beside the check-in time, so an early landing is visible. An extra night to have the room on landing is priced only when the Owner asks.
- **How a Stay is judged:**
  - It must meet the Stay Standard.
  - It is compared only with its own history from the same source, never with another source's price.
  - There is no Price Verdict and no target for Stays yet. Whether a target for the Trip Total is worth adding is decided after about a month of Stays.
- **When Stays are searched**, for a Trip with Stays on:
  - The **Weekly Fare Check** finds the best Stays for the best 2 or 3 Fares' dates in each window, and the **Weekly Travel Summary** ranks the weeks by Trip Total.
  - The **Daily Fare Check** prices Stays for a Fare's exact dates before its Fare Alert is sent, so the alert carries the Trip Total.
  - An **asked** check does so when the Owner asks for it.
- **Where Stays come from**, all checked from a cloud session:
  - **SlickTrip** is the main source: the same property ID across searches, a total for the stay, and every seller with whether it cancels for free.
  - **Booking.com**'s room search is the second: totals for each room rate, with their free-cancellation deadline.
  - **Expedia** only cross-checks a Stay: it answers in USD, and sometimes not at all.
  - SlickTrip's hotel calendar only hints at which dates are cheap. It prices a fixed short stay for two, apparently before taxes, so it is never recorded as a Stay.
- **Fare Alerts stay about Fares.** Flights and Stays move on their own, so a Fare Alert still fires on its Fare. For a Trip with Stays, it carries the best 2 or 3 Stays for its dates and their Trip Total, and **the lowest Trip Total seen** joins its reasons.
- **The Owner always books**, Stays as well as Fares. The Assistant never books, holds, pays, or enters the Owner's or the Companion's details on any site, and never creates price tracking for a Stay unless the Owner asks.
- **The web app only reads Stays:** the Trip's Travel screen shows the Trip Total by departure week and the top Stays beside the top Fares, and its Home Card shows the best Trip Total beside the best Fare.

## Considered Options

- **Watch hotels on their own, as Fares are**: deferred. It answers "has this hotel got cheaper", which matters only once the Owner has chosen where to stay. "Which week is cheapest overall" comes first, and needs a Stay priced for a Fare's dates.
- **Rank Stays by a score of price, stars, reviews and extras**: rejected. Nobody can pick the weights, and a score hides the trade-offs the Owner wants to make. A bar plus the price of each extra is plain in a message.
- **Show each source's price as it is**: rejected. Leaving out taxes and a resort fee would make the properties that leave them out look cheapest, by far more than flights move.
- **Search Stays for every Fare**: rejected. It would use far more of the Owner's Claude usage for Fares nobody looks at.
- **Skiplagged's hotels**: rejected. Its rates leave taxes out and its tax figure doesn't add up. Kiwi.com searches flights only.
- **SerpApi's Google Hotels API for a verdict on Stays**: deferred. It would spend the same monthly searches as Price Verdicts on Fares.
- **Holiday rentals from a site such as Airbnb**: not now. There is no connector, and the Stay Standard's property types can say what a Trip takes.
- **Always price the night before, so the room is ready on landing**: rejected as a default. A whole extra night to arrive to a room is rarely good value.

## Consequences

- The `travel` database gains Stays, kept with the Fare Check that found them, and each Trip gains its Stays on or off and its Stay Standard.
- The glossary's Travel section gains Stay, Stay Standard and Trip Total. A Trip's length is its nights, never its "stay".
- The Travel Assistant's skill gains the Stay sources, when to search them, how to estimate a full total, and how to show Stays. ADR 0013's "flights only" ends.
- The Assistants' scheduled task gains the Booking.com connector, which every Assistant then has, as with the fare sites' connectors.
- Each Stay search uses some of the Owner's Claude usage, on top of the Fare Checks'. How much is measured on the first weekly checks.
