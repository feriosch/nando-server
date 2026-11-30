# The Main Tab Screens are one strip the Owner swipes across

In `nando-web`, the tab bar's three screens, Home, Modules and Settings, were separate routes: moving between them took a tap on the tab bar and a short View Transition slide. The Owner wants to swipe between them, with the screen following the finger as an iPhone app's would. A throwaway prototype compared three ways to do it on the iPhone 17 (on the `nando-web` branch `claude/compassionate-brahmagupta-6ixdl6`, `src/core/shell/TabSwipe.prototype.html`), and the Owner picked the native strip.

## Decisions

- **The three Main Tab Screens sit side by side in one horizontal strip** that snaps to one screen at a time, built with CSS scroll snap (`scroll-snap-type: x mandatory`, `scroll-snap-stop: always`). Safari tracks the finger, carries the momentum and keeps a swipe that starts mostly vertical a scroll. Nando writes no gesture code of its own.
- **Only on the Main Tab Screens, for now.** On a Module's screens a sideways swipe does nothing, as before. Swiping on Module screens may be designed later.
- **The Modules slot always shows the Modules screen**, the grid of tiles. The Modules tab keeps remembering the last Module screen open under it, so a tap on it away from Modules can still reopen, say, the Calories Day view, while a swipe shows the grid.
- **A swipe never changes what the Modules tab remembers.** Only opening a Module's screen, or tapping the Modules tab while on one (which opens the Modules screen), does, as before. Swiping from Home to Settings has to land on the Modules screen on the way, and that must not lose the Module screen the Owner left open.
- **The screen on view loads first, then the other two right after it has appeared**, so opening Nando is no slower than before, and a swipe never shows a blank screen. That means Home's Home Cards and every Settings Section load whenever any Main Tab Screen opens.
- **The two screens off view are inert**: hidden from VoiceOver, not focusable and not tappable, until a swipe settles on one.
- **When a swipe settles, the address is replaced, not pushed** (`/`, `/modules`, `/settings`). Swipes don't pile up history, as an iPhone's tab switches don't, and a screen opened from a Main Tab Screen still has a back link to it, named by its title.
- **The tab bar's highlight moves to the next tab once a swipe is past halfway**; there is no sliding marker.
- **A tab tap between Main Tab Screens scrolls the strip** smoothly to that screen, in place of the View Transition slide. Moving between the strip and any other screen (opening a Module screen from a Home Card, a back link, a tab tap from a Module screen) keeps the View Transition slide as before.
- **Each Main Tab Screen scrolls on its own**, so each keeps its place while the Owner swipes away and back. Tapping the tab of the screen on view scrolls that screen to its top, as iPhone tab bars do. Tapping the status bar to scroll to the top probably no longer works on the Main Tab Screens; the Owner accepted that.
- **Coming back to the strip follows the app's one rule**: a screen opens at its top, and going back returns to where it was. Going back to a Main Tab Screen returns all three as they were left. Arriving afresh, such as by a tab tap from a Module screen, opens all three at their tops. The router's scroll restore sees only the page's scroll, so the shell keeps the three screens' places itself, by history entry.
- **Under reduced motion**, a tab tap jumps to its screen at once. A swipe still follows the finger: it is the Owner's own movement, not an animation.
- **Nothing on a Main Tab Screen scrolls sideways**, so nothing competes with the swipe. A Home Card with a carousel, say, puts it on its Module's screen instead. The rule covers only the Main Tab Screens; whether a Module's screens may scroll sideways is not decided.

## Considered Options

- **Swipe, then switch** (the prototype's Flick): a sideways swipe judged when the finger lifts, then the View Transition slides the way it went. Rejected: it is far less work, but nothing moves under the finger and a swipe can't be stopped halfway, so it doesn't feel native.
- **Hand-built dragging** (the prototype's Drag): pointer tracking with Nando's own easing and rubber banding. Rejected: the strip felt better, and Safari's own scrolling handles momentum and vertical-or-sideways locking for free.
- **The remembered Module screen in the Modules slot**: rejected. It would draw a Module's screen outside its route, in its own theme mid-swipe, for little gain.
- **Dropping the Modules tab's memory**, so a tap and a swipe always agree: rejected. Reopening the last Module screen is the useful tap.
- **Drawing a Main Tab Screen only when first swiped toward**: rejected, it would show a blank screen mid-swipe.
- **Pushing a history entry per swipe**: rejected. Going back would step through swipes.
- **Swiping on Module screens too**: rejected for now. It clashes with Calories' horizontal strip, Japanese's drawing pad and the back gesture the Owner expects there.

## Consequences

- The shell (`src/core/shell/`) draws Home, Modules and Settings itself on their three routes, instead of the router's `Outlet` alone, and replaces the address as the strip settles. Only the screen on view records its title for back links.
- The router's `<ScrollRestoration />` no longer covers the Main Tab Screens; the shell restores their places by history entry.
- The `nando-design` skill's Motion section describes the strip, and the rule against sideways scrolling on the Main Tab Screens.
- The end-to-end tests gain a touch swipe on WebKit, since component tests can't swipe.
