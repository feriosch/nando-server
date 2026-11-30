# The Docs' style

How a shared Trip's Date Docs and Ranking Doc look. The Travel skill's **The Docs** section says when to write them; this file says how they look and how to build them with the Google Docs connector. Read it in full before you create or rewrite a Doc.

## Tabs

- One tab per language: the first tab is named in `companion.docsLanguage` (`日本語` for Japanese), the second `English`. Without a `docsLanguage`, one tab, `English`.
- Each tab holds the whole Doc in its language: no horizontal rule, no second language below. A tab in the Companion's language has no English in it except names and sites (a hotel's name, "Booking.com"), and calls the other tab by its name.
- Every request names its `tabId`; `replaceAllText` names it in `tabsCriteria`.

## Page and type

- Margins 54 pt (0.75 in) on every side, per tab (`updateDocumentStyle` with its `tabId`).
- Every paragraph and table cell: **Noto Sans JP**. The Docs API can't change a named style, so set the font, size and spacing directly on every paragraph after the text is in.

| Role | Named style | Size | Colour | Weight | Spacing |
|---|---|---|---|---|---|
| Doc title | Title | 20 pt | #0F766E | bold | 2 pt below |
| "Updated" line | Normal text | 9.5 pt | #6B7280 | | 10 pt below |
| Sections | Heading 2 | 15 pt | #0F766E | regular | 14 pt above, 6 pt below |
| Each Stay, the recommended flight | Heading 3 | 12 pt | #1F2937 | bold | 10 pt above, 3 pt below |
| Body | Normal text | 10.5 pt | default | | line spacing 1.15, 6 pt below |
| Lines inside a block (flight lines, a Stay's lines, list items) | Normal text | 10.5 pt | | | 2 pt below; the block's last line 6 pt |
| Notes under a table | Normal text | 9 pt | #6B7280 | | 4 pt above |
| Second lines in a cell (the total for 2, each person's share) | | 8.5 pt | #6B7280 | | |
| Links | | | #0F766E | underlined | |

Keep-with-next on the Title and every heading. Bold only labels and the numbers that matter (the price per person, a Stay's price).

## Date Doc

In each tab, in this order:

1. **Title**: the destination and dates with weekdays, and the nights. Under it, the "Updated" line with the date of this run.
2. **At-a-glance box**: a 2-column table with no visible borders (0 pt, in the fill colour), every cell filled #E6F4F1, 6 pt padding, the left column bold, 10.5 pt. Rows: dates and nights (with the day and time you land back), Leave Needed (and any public holiday in it), the recommended flight's price per person, the total for 2 from the cheapest Stay ("≈" when estimated), and the free-cancellation deadline in the Owner Time Zone.
3. **Why this date** (Heading 2): the reasons as a short bullet list, each opening with a bold label.
4. **Flights** (Heading 2):
   - a Heading 3 "Recommended: …" for the best flight, then an Out line and a Back line, each with weekday, date, flight, airports and times and the time in the air, then a line with the **price per person** in bold, the total for 2, and the link;
   - the other 1 or 2 flights in a compact table: Option / Out / Back / Per person / Book, each option's total for 2 as a grey second line in its Per person cell;
   - the Separate Tickets warning as a note under the table.
5. **Stays** (Heading 2): the Stay Standard and the free-cancellation deadline in one paragraph, then:
   - one comparison table of every Stay: Stay / Rating ("4★ · 8.5") / Per night / Total for 2 (with each person's share as a grey second line) / Cheapest place to book (the link, with its price when the Doc has one), and a note saying what the total includes and what's estimated ("≈");
   - one block per Stay: a Heading 3 with its name and its tag when it has one (best value, most comfortable; in Japanese in 【】), a line with its area, walk to the beach, stars and score with reviews, a line with what it has, a "Room:" line with the rooms and their prices, and a "Book:" line of its places to book, each shortened to the site and price ("Site ¥123,456 ↗"). A remark about a site goes in a grey line under it.
6. **Price history** (Heading 2): a table, Date / Flight per person / Note (the best Stay, what changed). Add a row each week; never remove one.
7. **Before you book** (Heading 2): the bullets, last.

Once a Tentative Date is booked, "✅ Booked" goes above the title in each tab: insert "✅ Booked" and a newline at index 1, then set that new paragraph to Normal text, bold, #0F766E, so the Title keeps its own style.

## Ranking Doc

The same tabs, page, type and tables. Title, "Updated" line, a few lines on what's cheapest and what changed, then the best dates in one table of 5 columns, cheapest first: Dates (the dates and nights, with the season and Leave Needed as a grey second line) / Flight per person / Best Stay / Total for 2 / Date Doc (the link, for a Tentative Date). Widths: 178 / 80 / 110 / 72 / 64, which keep each date range on one line and a hotel name unbroken. End with how to pick a date, as a short bullet list.

## Tables

- Borders 0.5 pt #D0D7DE, padding 5 pt, the header row bold on #F1F5F9, cell text 9.5 pt with no space above or below (the at-a-glance box keeps its own style above).
- Fixed column widths that add up to the 504 pt between the margins, wide enough that no time, date or price wraps mid-number. Give the Book column at least 70 pt. Widths that have worked for flights: 70 / 146 / 146 / 72 / 70; for Stays: 118 / 66 / 74 / 104 / 142; for the price history: 90 / 120 / 294.
- Every row `preventOverflow`, so no row splits across pages. If a short table would start at the foot of a page with only its header row, set `pageBreakBefore` on its heading.

## Links

- Put a non-breaking space (U+00A0) before every ↗, so the arrow never wraps alone.
- Keep every link the Doc had, and give each its own run: the link covers the site, the price and the arrow.

## Building a Doc with the connector

- **Creating:** `create_file` with HTML makes a Doc with one tab. With a `docsLanguage`, rename that tab to it (`updateDocumentTabProperties`) and add the `English` tab (`addDocumentTab`); without one, rename it `English` and add nothing. Then build each tab as below.
- **Before a rewrite**, read the Doc with `read_doc` and `commentsIncluded`, and keep two things:
  - **The price history:** copy every row of the tab's Price history table now, and write them all back, with this week's row added, when you rebuild the tab. The rows exist only in the Doc.
  - **The Companion's comments and edits:** if the tab has an open comment or a pending suggestion, don't rebuild it. Change only the numbers and lines that moved, deleting and inserting just those words and never through commented text, and add the price history row. If that can't be done, leave the tab as it is this week and tell the Owner which Doc has comments waiting.
- **Rewriting a tab** in place each week, when it has no comments or suggestions: in one batch, clear bullets and indents over the tab's body first (`deleteParagraphBullets`, then `indentStart` and `indentFirstLine` 0), then delete the body down to its final paragraph, then insert the text from the top down, tracking the index. A table inserted into a paragraph that was a list item comes out indented, which is why the clean-up comes first.
- **Tables:** insert each at the end of the paragraph before it (its `endIndex - 1`), fill its cells from the last to the first, and put the next paragraph's text into the empty paragraph Google adds after the table, without a newline, so no blank paragraph is left.
- **Styles last**, after a rebuild, in a second batch after a fresh read: reset the whole body (Normal text, font, 10.5 pt, spacing, no bold or links), then the headings, bullets, tables, bold runs, grey runs and links. Read again before every guarded batch; never reuse a revision ID from a write's reply.
- **Check** by exporting the Doc to PDF and looking at every page: the fonts, no number broken across lines, no table header left alone at a page's foot, every link still there (compare the URLs with the Doc's before the rewrite). Bullet glyphs stay in Arial; the API can't change them.
