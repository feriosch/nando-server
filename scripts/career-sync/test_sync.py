from datetime import datetime
from zoneinfo import ZoneInfo

import pytest

from fakes import FakeNando, FakeReader, Thread, auth_required, reader_error, rate_limited
from sync import IMPORT_ARGS, READER_ARGS, Reader, ReaderToolRefused, run_sync

pytestmark = pytest.mark.anyio


@pytest.fixture
def anyio_backend():
    return "asyncio"


NOW = datetime(2026, 11, 15, 12, 0, tzinfo=ZoneInfo("Asia/Tokyo"))


async def no_pause() -> None:
    pass


async def sync(nando: FakeNando, reader: FakeReader) -> None:
    async with nando.client() as client:
        await run_sync(client, reader.start, now=NOW, pause=no_pause, import_session=reader.import_session)


async def test_nothing_is_opened_when_no_sync_is_due():
    nando = FakeNando(due=False)
    reader = FakeReader()

    await sync(nando, reader)

    assert reader.started == 0
    assert nando.recorded == []


def kims_thread() -> Thread:
    return Thread("2-new==", "Kim Hunter", day("TODAY") + message("Kim Hunter", "9:00 AM", "A role for you."))


async def test_with_no_session_saved_chromes_is_imported_before_the_inbox_is_read():
    nando = FakeNando(due=True)
    reader = FakeReader(stored=False, chrome_session=True, inbox=[kims_thread()])

    await sync(nando, reader)

    assert reader.imports == 1
    assert [t["threadId"] for t in nando.recorded[0]["threads"]] == ["2-new=="]
    assert "problem" not in nando.recorded[0]


async def test_with_no_session_saved_and_none_in_chrome_the_inbox_is_never_read():
    # With no session, get_inbox would open a LinkedIn login window on the Mac.
    nando = FakeNando(due=True)
    reader = FakeReader(stored=False, chrome_session=False)

    await sync(nando, reader)

    assert nando.recorded == [{"threads": [], "problem": {"kind": "session_expired"}}]
    assert "get_inbox" not in reader.calls


async def test_a_session_linkedin_turns_away_is_replaced_with_chromes_and_the_inbox_read_again():
    nando = FakeNando(due=True)
    reader = FakeReader(inbox_error=auth_required(), chrome_session=True, inbox=[kims_thread()])

    await sync(nando, reader)

    assert reader.imports == 1
    assert reader.calls.count("get_inbox") == 2
    assert [t["threadId"] for t in nando.recorded[0]["threads"]] == ["2-new=="]
    assert "problem" not in nando.recorded[0]


async def test_a_session_linkedin_turns_away_with_none_in_chrome_is_reported_as_expired():
    nando = FakeNando(due=True)
    reader = FakeReader(inbox_error=auth_required(), chrome_session=False)

    await sync(nando, reader)

    assert reader.imports == 1
    assert nando.recorded == [{"threads": [], "problem": {"kind": "session_expired"}}]


async def test_chromes_session_is_imported_at_most_once_a_sync():
    nando = FakeNando(due=True)
    reader = FakeReader(inbox_error=auth_required(), chrome_session=True)
    # LinkedIn turns the imported session away too.
    real_import = reader.import_session

    async def import_turned_away() -> bool:
        imported = await real_import()
        reader.inbox_error = auth_required()
        return imported

    reader.import_session = import_turned_away

    await sync(nando, reader)

    assert reader.imports == 1
    assert nando.recorded == [{"threads": [], "problem": {"kind": "session_expired"}}]


def test_the_reader_never_imports_by_itself_and_the_import_is_pinned_to_chrome():
    # The Sync imports Chrome's session itself (import_chrome_session): left to
    # the reader, a failed import falls back to a login window.
    assert "--no-auto-import" in READER_ARGS
    assert IMPORT_ARGS[-2:] == ["--import-from-browser", "chrome"]


async def test_only_new_messages_since_2025_of_threads_not_ignored_are_sent():
    nando = FakeNando(
        due=True,
        threads=[
            {"threadId": "2-known==", "newest": "2026-11-14T09:00:00+09:00", "ignored": False},
            {"threadId": "2-ignored==", "newest": "2026-11-01T09:00:00+09:00", "ignored": True},
        ],
    )
    reader = FakeReader(
        inbox=[
            Thread(
                "2-known==",
                "Jane Recruiter",
                day("YESTERDAY") + message("Jane Recruiter", "9:00 AM", "Already in Nando.") + day("TODAY") + message("Jane Recruiter", "10:00 AM", "New since then."),
            ),
            Thread("2-ignored==", "Pat Friend", day("TODAY") + message("Pat Friend", "9:30 AM", "Lunch?")),
            Thread(
                "2-new==",
                "Kim Hunter",
                day("DEC 30, 2024") + message("Kim Hunter", "8:00 AM", "Before 2025.") + day("JAN 2, 2025") + message("Kim Hunter", "8:00 AM", "A role for you."),
            ),
        ]
    )

    await sync(nando, reader)

    assert "2-ignored==" not in reader.opened
    assert nando.recorded == [
        {
            "threads": [
                {
                    "threadId": "2-known==",
                    "url": "https://www.linkedin.com/messaging/thread/2-known%3D%3D/",
                    "person": {"name": "Jane Recruiter", "profileUrl": "https://www.linkedin.com/in/ACoAAOther/"},
                    "messages": [{"from": "other", "sentAt": "2026-11-15T10:00:00+09:00", "text": "New since then."}],
                },
                {
                    "threadId": "2-new==",
                    "url": "https://www.linkedin.com/messaging/thread/2-new%3D%3D/",
                    "person": {"name": "Kim Hunter", "profileUrl": "https://www.linkedin.com/in/ACoAAOther/"},
                    "messages": [{"from": "other", "sentAt": "2025-01-02T08:00:00+09:00", "text": "A role for you."}],
                },
            ]
        }
    ]


def day(heading: str) -> str:
    """A day heading in a thread's page text."""
    return f"{heading}\n"


def message(name: str, at: str, text: str) -> str:
    """One message in a thread's page text, as LinkedIn lays it out."""
    return f"{name} sent the following message at {at}\nView {name.split()[0]}’s profile\n{name}  (She/Her)  {at}\n\n{text}\n\n"


def today_message(name: str, at: str, text: str) -> str:
    """A thread's page text with one message from name, at a time TODAY."""
    return day("TODAY") + message(name, at, text)


async def test_a_second_message_in_the_minute_of_the_newest_nando_holds_is_sent_again_with_that_minute():
    # LinkedIn's times stop at the minute: a Sync at 10:05:30 stored "Hi"; the
    # question came at 10:05:50. Nando drops the messages it holds already.
    nando = FakeNando(
        due=True,
        threads=[
            {"threadId": "2-jane==", "newest": "2026-11-15T10:05:00+09:00", "ignored": False},
            {"threadId": "2-below==", "newest": "2026-11-14T09:00:00+09:00", "ignored": False},
        ],
    )
    reader = FakeReader(
        inbox=[
            Thread(
                "2-jane==",
                "Jane Recruiter",
                day("TODAY") + message("Jane Recruiter", "10:05 AM", "Hi") + message("Jane Recruiter", "10:05 AM", "Are you open to roles?"),
            ),
            Thread("2-below==", "Lee Agent", day("YESTERDAY") + message("Lee Agent", "9:00 AM", "Already in Nando.")),
        ]
    )

    await sync(nando, reader)

    assert [(m["sentAt"], m["text"]) for t in nando.recorded[0]["threads"] for m in t["messages"]] == [
        ("2026-11-15T10:05:00+09:00", "Hi"),
        ("2026-11-15T10:05:00+09:00", "Are you open to roles?"),
    ]
    # Nothing newer than it holds: the held threads after it aren't opened.
    assert reader.opened == ["2-jane=="]


async def test_that_minute_is_sent_again_along_with_newer_messages():
    nando = FakeNando(due=True, threads=[{"threadId": "2-jane==", "newest": "2026-11-15T10:05:00+09:00", "ignored": False}])
    reader = FakeReader(
        inbox=[
            Thread(
                "2-jane==",
                "Jane Recruiter",
                day("TODAY")
                + message("Jane Recruiter", "10:05 AM", "Hi")
                + message("Jane Recruiter", "10:05 AM", "Are you open to roles?")
                + message("Jane Recruiter", "10:07 AM", "It's remote."),
            ),
        ]
    )

    await sync(nando, reader)

    assert [m["text"] for t in nando.recorded[0]["threads"] for m in t["messages"]] == ["Hi", "Are you open to roles?", "It's remote."]


async def test_after_a_held_thread_with_nothing_new_only_threads_nando_doesnt_hold_are_opened():
    # The inbox is in order of activity: once a thread Nando holds has nothing
    # new, neither have the held threads after it, when the last Sync read
    # through. Threads it doesn't hold yet are the backlog an earlier Sync
    # didn't reach, and are still read.
    nando = FakeNando(
        due=True,
        read_through=True,
        threads=[
            {"threadId": "2-old==", "newest": "2026-11-15T09:00:00+09:00", "ignored": False},
            {"threadId": "2-older==", "newest": "2026-11-14T09:00:00+09:00", "ignored": False},
        ],
    )
    reader = FakeReader(
        inbox=[
            Thread("2-fresh==", "Jane Recruiter", today_message("Jane Recruiter", "11:00 AM", "Hi")),
            Thread("2-old==", "Kim Hunter", today_message("Kim Hunter", "9:00 AM", "Already in Nando.")),
            Thread("2-older==", "Lee Agent", today_message("Lee Agent", "8:00 AM", "Never opened.")),
            Thread("2-backlog==", "Pat Agent", day("OCT 1") + message("Pat Agent", "8:00 AM", "From the backlog.")),
        ]
    )

    await sync(nando, reader)

    assert reader.opened == ["2-fresh==", "2-old==", "2-backlog=="]
    assert [t["threadId"] for t in nando.recorded[0]["threads"]] == ["2-fresh==", "2-backlog=="]


async def test_after_a_sync_that_stopped_early_held_threads_after_one_with_nothing_new_are_opened():
    # The last Sync stopped before reaching 2-below==, after taking 2-above=='s
    # newer message: 2-below== may hold a message older than that, which
    # Nando hasn't got.
    nando = FakeNando(
        due=True,
        read_through=False,
        threads=[
            {"threadId": "2-above==", "newest": "2026-11-15T10:00:00+09:00", "ignored": False},
            {"threadId": "2-below==", "newest": "2026-11-14T09:00:00+09:00", "ignored": False},
        ],
    )
    reader = FakeReader(
        inbox=[
            Thread("2-above==", "Kim Hunter", today_message("Kim Hunter", "10:00 AM", "Already in Nando.")),
            Thread("2-below==", "Lee Agent", today_message("Lee Agent", "8:00 AM", "Missed by the last Sync.")),
        ]
    )

    await sync(nando, reader)

    assert reader.opened == ["2-above==", "2-below=="]
    [thread] = nando.recorded[0]["threads"]
    assert (thread["threadId"], [m["text"] for m in thread["messages"]]) == ("2-below==", ["Missed by the last Sync."])


async def test_a_thread_with_nothing_since_2025_ends_the_sync():
    # Every thread after it is older still.
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[
            Thread("2-fresh==", "Jane Recruiter", today_message("Jane Recruiter", "11:00 AM", "Hi")),
            Thread("2-ancient==", "Kim Hunter", day("DEC 30, 2024") + message("Kim Hunter", "9:00 AM", "Before 2025.")),
            Thread("2-older==", "Lee Agent", day("DEC 1, 2024") + message("Lee Agent", "8:00 AM", "Never opened.")),
        ]
    )

    await sync(nando, reader)

    assert reader.opened == ["2-fresh==", "2-ancient=="]
    assert [t["threadId"] for t in nando.recorded[0]["threads"]] == ["2-fresh=="]


async def test_at_most_30_threads_are_opened_with_a_pause_between_each():
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[Thread(f"2-t{n}==", f"Recruiter {n}", today_message(f"Recruiter {n}", "11:00 AM", "Hi")) for n in range(40)]
    )
    pauses = []

    async def pause() -> None:
        pauses.append(len(reader.opened))

    async with nando.client() as client:
        await run_sync(client, reader.start, now=NOW, pause=pause, import_session=reader.import_session)

    assert reader.opened == [f"2-t{n}==" for n in range(30)]
    assert pauses == list(range(1, 30))


async def test_a_sync_that_stops_at_30_threads_before_one_nando_holds_tells_nando_it_stopped_early():
    nando = FakeNando(due=True, threads=[{"threadId": "2-held==", "newest": "2026-11-14T09:00:00+09:00", "ignored": False}])
    reader = FakeReader(
        inbox=[Thread(f"2-t{n}==", f"Recruiter {n}", today_message(f"Recruiter {n}", "11:00 AM", "Hi")) for n in range(35)]
        + [Thread("2-held==", "Lee Agent", today_message("Lee Agent", "8:00 AM", "Not reached."))]
    )

    await sync(nando, reader)

    # On the first batch: it starts the Sync.
    assert [call.get("stoppedEarly") for call in nando.recorded] == [True, None, None]


async def test_a_sync_that_stops_at_30_threads_with_only_threads_nando_doesnt_hold_left_reads_through():
    # Every Sync opens those anyway: the next needn't open held threads again.
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[Thread(f"2-t{n}==", f"Recruiter {n}", today_message(f"Recruiter {n}", "11:00 AM", "Hi")) for n in range(40)]
    )

    await sync(nando, reader)

    assert [call.get("stoppedEarly") for call in nando.recorded] == [None, None, None]


async def test_a_sync_that_reaches_30_threads_after_a_held_one_with_nothing_new_counts_as_read_through():
    # After a Sync that stopped early, held threads after one with nothing new
    # are opened too, and the 30 may run out among them. Another such Sync
    # would only open the same 30 again, every Sync: so it reads through.
    held = [{"threadId": f"2-t{n}==", "newest": "2026-11-15T11:00:00+09:00", "ignored": False} for n in range(40)]
    nando = FakeNando(due=True, read_through=False, threads=held)
    reader = FakeReader(
        inbox=[Thread(f"2-t{n}==", f"Recruiter {n}", today_message(f"Recruiter {n}", "11:00 AM", "Hi")) for n in range(40)]
    )

    await sync(nando, reader)

    assert len(reader.opened) == 30
    assert nando.recorded == [{"threads": []}]


async def test_a_sync_that_reaches_30_threads_before_any_held_one_with_nothing_new_stopped_early_even_with_nothing_to_send():
    # Ads with nothing new don't count as caught up: LinkedIn keeps them near
    # the top, out of order.
    held = [{"threadId": f"2-ad{n}==", "newest": "2026-11-13T00:00:00+09:00", "ignored": False} for n in range(31)]
    nando = FakeNando(due=True, threads=held)
    reader = FakeReader(inbox=[Thread(f"2-ad{n}==", "Sam Admissions, PhD", SPONSORED) for n in range(31)])

    await sync(nando, reader)

    assert len(reader.opened) == 30
    assert nando.recorded == [{"threads": [], "stoppedEarly": True}]


async def test_new_messages_are_sent_in_batches_of_10_threads():
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[Thread(f"2-t{n}==", f"Recruiter {n}", today_message(f"Recruiter {n}", "11:00 AM", "Hi")) for n in range(25)]
    )

    await sync(nando, reader)

    assert [[t["threadId"] for t in call["threads"]] for call in nando.recorded] == [
        [f"2-t{n}==" for n in range(0, 10)],
        [f"2-t{n}==" for n in range(10, 20)],
        [f"2-t{n}==" for n in range(20, 25)],
    ]


async def test_later_batches_name_the_sync_the_first_started():
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[Thread(f"2-t{n}==", f"Recruiter {n}", today_message(f"Recruiter {n}", "11:00 AM", "Hi")) for n in range(25)]
    )

    await sync(nando, reader)

    assert [call.get("sync") for call in nando.recorded] == [None, "sync1", "sync1"]


async def test_a_sync_with_nothing_new_is_still_recorded():
    nando = FakeNando(due=True, threads=[{"threadId": "2-old==", "newest": "2026-11-15T09:00:00+09:00", "ignored": False}])
    reader = FakeReader(inbox=[Thread("2-old==", "Kim Hunter", today_message("Kim Hunter", "9:00 AM", "Already in Nando."))])

    await sync(nando, reader)

    assert nando.recorded == [{"threads": []}]


async def test_a_thread_whose_messages_cant_be_read_is_reported():
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[
            Thread("2-fresh==", "Jane Recruiter", today_message("Jane Recruiter", "11:00 AM", "Hi")),
            Thread("2-odd==", "Kim Hunter", "A page laid out in a way the script doesn't know"),
            Thread("2-later==", "Lee Agent", today_message("Lee Agent", "8:00 AM", "Never opened.")),
        ]
    )

    await sync(nando, reader)

    assert reader.opened == ["2-fresh==", "2-odd=="]
    assert [[t["threadId"] for t in call["threads"]] for call in nando.recorded] == [["2-fresh=="], []]
    assert nando.recorded[1]["problem"]["kind"] == "other"
    assert "2-odd==" in nando.recorded[1]["problem"]["text"]


async def test_an_inbox_the_reader_cant_read_is_reported():
    nando = FakeNando(due=True)
    reader = FakeReader(inbox_error=reader_error("browser_unavailable", "LinkedIn setup is not complete yet."))

    await sync(nando, reader)

    assert nando.recorded == [
        {"threads": [], "problem": {"kind": "other", "text": "get_inbox: LinkedIn setup is not complete yet."}}
    ]


async def test_a_thread_the_inbox_gives_no_name_for_gets_no_profile():
    nando = FakeNando(due=True)
    reader = FakeReader(inbox=[Thread("2-fresh==", "", today_message("Jane Recruiter", "11:00 AM", "Hi"))])

    await sync(nando, reader)

    assert nando.recorded[0]["threads"][0]["person"] == {"name": ""}


async def test_a_reader_that_stops_answering_is_reported_after_what_was_read():
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[
            Thread("2-fresh==", "Jane Recruiter", today_message("Jane Recruiter", "11:00 AM", "Hi")),
            Thread("2-broken==", "Kim Hunter", "", broken=True),
        ]
    )

    await sync(nando, reader)

    assert [[t["threadId"] for t in call["threads"]] for call in nando.recorded] == [["2-fresh=="], []]
    assert nando.recorded[1]["problem"] == {"kind": "other", "text": "get_conversation: the reader stopped answering"}


async def test_a_thread_linkedin_opens_another_page_for_is_reported():
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[
            Thread("2-fresh==", "Jane Recruiter", today_message("Jane Recruiter", "11:00 AM", "Hi")),
            Thread("2-gone==", "Kim Hunter", today_message("Lee Agent", "10:00 AM", "Someone else's thread."), landed="2-other=="),
        ]
    )

    await sync(nando, reader)

    assert [[t["threadId"] for t in call["threads"]] for call in nando.recorded] == [["2-fresh=="], []]
    assert nando.recorded[1]["problem"]["kind"] == "other"
    assert "2-gone==" in nando.recorded[1]["problem"]["text"]


async def test_a_reader_error_is_reported_after_what_was_read():
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[
            Thread("2-fresh==", "Jane Recruiter", today_message("Jane Recruiter", "11:00 AM", "Hi")),
            Thread("2-limited==", "Kim Hunter", "", error=rate_limited()),
        ]
    )

    await sync(nando, reader)

    # The threads it read are marked stopped early too, should the problem
    # never reach Nando.
    assert nando.recorded == [
        {"threads": [nando.recorded[0]["threads"][0]], "stoppedEarly": True},
        {"threads": [], "problem": {"kind": "other", "text": "get_conversation: Rate limit detected. Wait 30 seconds before trying again."}},
    ]
    assert nando.recorded[0]["threads"][0]["threadId"] == "2-fresh=="


@pytest.mark.parametrize(
    "tool",
    ["send_message", "reply_to_conversation", "archive_conversation", "connect_with_person", "dismiss_job", "search_conversations"],
)
async def test_the_reader_refuses_any_tool_but_its_three_read_tools(tool):
    linkedin = FakeReader()

    async with linkedin.start() as client:
        with pytest.raises(ReaderToolRefused):
            await Reader(client).call(tool, {"linkedin_username": "someone", "message": "hi"})

    assert linkedin.calls == []


# A Sponsored Message (an InMail ad), laid out as get_conversation gave one on
# 2026-11-16: no "sent the following message" headings. Names and text made up.
SPONSORED = """Sponsored

Nov 13
Owner, your invitation — Example Fellowship
Apply Now
Sam Admissions, PhD
Sam Admissions, PhD

Hi Owner,




I lead Admissions at Example School. I would like to invite you to apply.




Best regards,

Sam Admissions, PhD

Apply Now
Not interested

Example School | Somewhere

"""


async def test_an_ad_is_sent_as_one_message_for_the_run_to_sort_and_the_sync_carries_on():
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[
            Thread("2-ad==", "Sam Admissions, PhD", SPONSORED),
            Thread("2-new==", "Kim Hunter", today_message("Kim Hunter", "10:00 AM", "A role for you.")),
        ]
    )

    await sync(nando, reader)

    [recorded] = nando.recorded
    ad, new = recorded["threads"]
    assert (ad["threadId"], ad["person"]["name"]) == ("2-ad==", "Sam Admissions, PhD")
    assert [(m["from"], m["sentAt"]) for m in ad["messages"]] == [("other", "2026-11-13T00:00:00+09:00")]
    assert ad["messages"][0]["text"].startswith("Sponsored\n")
    assert (new["threadId"], new["messages"][0]["text"]) == ("2-new==", "A role for you.")


async def test_an_ad_nando_already_holds_doesnt_end_the_sync():
    # LinkedIn keeps an ad near the top of the inbox, out of order: having
    # nothing new, it says nothing about the threads after it.
    nando = FakeNando(due=True, threads=[{"threadId": "2-ad==", "newest": "2026-11-13T00:00:00+09:00", "ignored": False}])
    reader = FakeReader(
        inbox=[
            Thread("2-ad==", "Sam Admissions, PhD", SPONSORED),
            Thread("2-new==", "Kim Hunter", today_message("Kim Hunter", "10:00 AM", "A role for you.")),
        ]
    )

    await sync(nando, reader)

    assert reader.opened == ["2-ad==", "2-new=="]
    assert [t["threadId"] for t in nando.recorded[0]["threads"]] == ["2-new=="]


async def test_an_ad_the_run_ignored_isnt_opened_again():
    nando = FakeNando(due=True, threads=[{"threadId": "2-ad==", "newest": "2026-11-13T00:00:00+09:00", "ignored": True}])
    reader = FakeReader(
        inbox=[
            Thread("2-ad==", "Sam Admissions, PhD", SPONSORED),
            Thread("2-new==", "Kim Hunter", today_message("Kim Hunter", "10:00 AM", "A role for you.")),
        ]
    )

    await sync(nando, reader)

    assert reader.opened == ["2-new=="]


async def test_follow_ups_without_a_group_heading_from_a_name_the_inbox_writes_differently():
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[
            Thread(
                "2-yash==",
                "Yash Tamang (ヤシュ・タマン)",
                """OCT 1
Yash Tamang sent the following messages at 11:15 AM
View Yash’s profile
Yash Tamang  (He/Him)  11:15 AM

A backend role in Tokyo?

Sam Owner sent the following message at 1:00 PM
View Sam’s profile
Sam Owner   1:00 PM

Tell me more.

OCT 5
View Yash’s profile
Yash Tamang  (He/Him)  12:34 PM

Any update?
""",
            )
        ]
    )

    await sync(nando, reader)

    [thread] = nando.recorded[0]["threads"]
    assert [(m["from"], m["sentAt"], m["text"]) for m in thread["messages"]] == [
        ("other", "2026-10-01T11:15:00+09:00", "A backend role in Tokyo?"),
        ("owner", "2026-10-01T13:00:00+09:00", "Tell me more."),
        ("other", "2026-10-05T12:34:00+09:00", "Any update?"),
    ]


async def test_the_other_persons_profile_is_found_by_its_link_label():
    nando = FakeNando(due=True)
    reader = FakeReader(
        inbox=[Thread("2-yash==", "Yash Tamang (ヤシュ・タマン)", today_message("Yash Tamang", "10:00 AM", "Hi"), profile="/in/yash/")]
    )

    await sync(nando, reader)

    [thread] = nando.recorded[0]["threads"]
    assert thread["person"] == {"name": "Yash Tamang (ヤシュ・タマン)", "profileUrl": "https://www.linkedin.com/in/yash/"}


async def test_the_owners_own_profile_link_isnt_taken_for_a_name_it_starts_with():
    # The Owner's link comes first, and "Sam" starts "Sam Owner".
    nando = FakeNando(due=True)
    reader = FakeReader(inbox=[Thread("2-sam==", "Sam", today_message("Sam", "10:00 AM", "Hi"), profile="/in/sam/")])

    await sync(nando, reader)

    [thread] = nando.recorded[0]["threads"]
    assert thread["person"]["profileUrl"] == "https://www.linkedin.com/in/sam/"
