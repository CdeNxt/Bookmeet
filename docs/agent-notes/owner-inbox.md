# The owner's inbox ("Waiting on you"): parked

Removed in 1.28.0 with Live Chat. What it was, where the code is and how to bring it back:
[`docs/parked/live-chat.md`](../parked/live-chat.md). The table `owner_inbox` stays.

What tells or asks the owner now:

- **An approval** (a booking or link outside the owner's rules, asked by their AI app): the
  card's own button in a card app; otherwise Telegram's panel; otherwise the approval email
  and its signed-in page (`owner_email_approval.go`). With none of these the agent is told
  the owner could not be asked, and nothing is stored.
- **News about a link** (ran out, no times left): Telegram, once per link
  (`personal_link_report.go`).

Do not add a new place that lists things for the owner without the owner's say: this one was
taken out on purpose.
