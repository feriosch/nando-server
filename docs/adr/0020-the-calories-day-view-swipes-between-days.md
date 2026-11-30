# The Calories Day view swipes between the Days of the Editable Window

In `nando-web`, the Calories Day view changed Day only through its Day picker, a row of chips for the Editable Window, or through History for older Days. The Day swapped at once, with no motion, and every chip tap added a history entry. The Owner wants to swipe between Days, with the Day following the finger, as the Main Tab Screens do (ADR 0019). Grilled with the Owner; no prototype this time, since it is the strip the Owner already tried.

## Decisions

- **The Days of the Editable Window sit side by side in one strip**, oldest on the left, the same 8 Days as the chips. It is the Main Tab Screens' strip: CSS scroll snap, one Day at a time, Safari tracking the finger. Swiping stops at today and at the oldest Day of the Editable Window. There is no tomorrow.
- **Only the Day's content slides**: its board, Entries and Activity. The title (Today, or the Day's date, with History and Meals) and the Day picker stay pinned at the top. The title changes when a swipe lands.
- **Each Day scrolls on its own** beneath them, as the Main Tab Screens do, so the page itself no longer scrolls.
- **When a swipe lands on a Day, the address is replaced** (`/calories` for today, `/calories?day=…` for another). A chip tap replaces it too, so moving between Days never piles up history, as switching tabs doesn't. Opening a Day from History still adds an entry, so its back link returns to History.
- **A chip tap slides the strip across to its Day**, through the Days between, at once under reduced motion.
- **The picker's highlight moves to the next Day once a swipe is past halfway**, as the tab bar's does; once the swipe lands, the chip row scrolls that Day's chip to its middle.
- **The Day on view is drawn first, then its two neighbours**, so a swipe never shows a blank Day. The other Days are drawn as the strip comes near them, so opening Calories doesn't load 8 Days. Days off view are inert until a swipe lands on one.
- **A swipe that starts on the Day picker scrolls the chips**, never the Day; only a swipe on the Day's content changes the Day.
- **A Day older than the Editable Window**, opened from History, shows on its own, with no swiping and no chip highlighted. A chip tap goes back to the strip at that Day.
- **At midnight in the Owner Time Zone the Editable Window moves on a Day.** On Today, the view stays on Today, now the new date. On another Day it stays on that date, and if that Day has just left the Editable Window, it shows on its own, as one opened from History.
- **Places follow the app's one rule**, as for the Main Tab Screens (ADR 0019): each Day keeps its place as the Owner swipes away and back; going back to the Day view (from Meals, History or a Weigh-in) returns the strip to the Day it was on, each Day where it was left; arriving afresh (the Calories Home Card, the Modules screen's tile, the Modules tab) opens on Today at its top.
- **One strip for both.** The strip becomes a building block in `nando-web`'s `src/core/ui/`, shared by the Main Tab Screens and the Day view, with what they share: snapping, settling, the highlight past halfway, inert screens off view, and places kept by history entry.
- **Swiping sideways is decided for the Day view only.** ADR 0019 left open whether a Module's screens may swipe sideways; this answers it for this one screen. A general rule waits for a second screen that wants it.

## Considered Options

- **Every Day back to the first, an endless carousel**: rejected. It re-centres itself under the finger, which is hard to make feel native, and History already opens older Days.
- **Tomorrow in the strip**: rejected. It is always empty.
- **The whole screen sliding, title and picker with it**: rejected. The picker would slide away, or be repeated on every Day.
- **The page scrolling as one, every Day sharing its scroll position**: rejected. A swipe from far down a long Day onto a short one would land in blank space and jump.
- **Drawing all 8 Days at once**, or **only the Day on view**: rejected. The first loads 8 Days on every opening; the second shows a blank Day mid-swipe.
- **Chip taps still adding history**: rejected. Moving between Days is like switching tabs.

## Consequences

- `src/modules/calories/Day.tsx` draws the Days of the Editable Window in the shared strip below a pinned header and picker; the Main Tab Screens move onto the same block, unchanged for the Owner.
- The `nando-design` skill describes the Day view's strip, and that the Day picker scrolls on its own.
