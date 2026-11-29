# Travel shares Tentative Dates with the Companion in Google Docs, with a weekly event

Nando's Travel chat is the Owner's alone, but a Trip with the Companion is decided by both. The Companion needs the key facts in a form they can read and annotate, in their own language, without Telegram or Nando. So, for a Trip that asks for it, the Travel Assistant keeps a shared Google Drive folder: a **Ranking Doc** of the best dates, and a **Date Doc** for each **Tentative Date** the Owner and the Companion picked. Each week, after the Weekly Fare Check, it brings them up to date and puts a **Weekly Review** event on the calendar the two of them share, with the Docs attached.

## Decisions

- **Sharing is turned on per Trip**, off by default. Like the rest of a Trip, the folder, the Docs and the Tentative Dates are the Owner's data, held only in the Travel database, never in the repo.
- **The Companion's email and the shared calendar go in Travel's settings**, beside their name and calendars. The folder is shared with that email once, as an editor, so every Doc in it is shared too.
- **The Ranking Doc** lists the best 6 to 8 dates across the Trip's windows, cheapest Trip Total first, or cheapest Fare for a Trip without Stays. Each row has the dates and nights, the season (from the window's note), the flight price per person, the best Stay, the total for the Party, the Companion's Leave Needed, and a link to the date's Date Doc when it has one. It opens with a few lines on what's cheapest and what changed, and it is rewritten every week.
- **A Tentative Date is a pair of dates the Owner or the Companion picked** from the Ranking Doc, or any time in the Travel chat. The Assistant never picks one. Each gets a **Date Doc**:
  - why the date is good: Leave Needed, any public holiday in it, the season, and the gap between landing and check-in;
  - the best 2 or 3 flights, with their times each way and the price per person, marking Separate Tickets;
  - the best Stays that meet the Stay Standard, each with 2 to 4 places to book it and their prices, the free-cancellation deadline, and what its nice-to-haves add;
  - the total for the Party with each Stay, marked "≈" where part is estimated;
  - a **price history** at the bottom, one line per week, so the Owner and the Companion can see where prices are going.
- **Docs are in the Companion's language first, then English.** The language is a setting, so the code never assumes one.
- **Docs are updated in place**, keeping their links, with the Google Docs connector. A booked Tentative Date's Doc gets "Booked" at the top and is no longer updated. A dropped one, or one whose dates can no longer be flown, moves to a "Past dates" subfolder.
- **The Weekly Review** is a new timed event each week, on the Weekly Fare Check's weekday, on the shared calendar: one hour, 20:00 by default, a setting. It attaches the Ranking Doc and every open Date Doc, and its description gives the week's summary, or says nothing changed. It has no attendees, so no invitation goes out: the calendar is already shared. It is timed, not all-day, so the Assistant never reads it as the Companion being away. It also ignores its own events when it works out Leave Needed.
- **Booking links in a Doc must last.** Links that expire (SlickTrip's last about a day) are given beside a lasting one, such as the hotel's own site or a Booking.com search with the dates.
- **The Travel Assistant's lane widens by exactly these:**
  - its Trips' sharing folders, and the Docs in them;
  - sharing a folder with the Companion's email;
  - its own Weekly Review events on the shared calendar.

  It still never changes any other calendar event, file or share, and never books.

## Considered Options

- **One Doc per week**: rejected for a Doc per Tentative Date, updated in place. The Owner and the Companion decide about dates, not weeks, and a link that keeps working is worth more than a stack of snapshots. The price history keeps what weekly Docs would have shown.
- **The Core Assistant writes the Docs and the event**: rejected. The Travel Assistant already holds every figure at the end of the Weekly Fare Check, and handing them over would add a step and a place to lose them.
- **An all-day event**: rejected. On a calendar the Assistant reads as the Companion's, an all-day event looks like a day they are away.
- **Inviting the Companion to each event**: rejected. The shared calendar already shows it to them, and an invitation each week would be noise.
- **The Assistant chooses the Tentative Dates**: rejected. It ranks dates and suggests them; choosing is the Owner's and the Companion's.

## Consequences

- Travel's settings gain the Companion's email, the shared calendar, the Docs' language, and the Weekly Review's time.
- Each Trip gains its sharing: on or off, the folder, the Ranking Doc, and the Tentative Dates, each with its Date Doc and status (open, booked or dropped).
- The Travel Assistant's skill gains the weekly sharing step, the Docs' layout, and the wider lane above.
- The Assistants' scheduled task gains the Google Drive and Google Docs connectors.
- The glossary's Travel section gains Tentative Date, Date Doc, Ranking Doc and Weekly Review.
