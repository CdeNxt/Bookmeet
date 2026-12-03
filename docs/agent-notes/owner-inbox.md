# The owner's inbox ("Waiting on you")

Part 2 of the owner's spec `SPEC-flags-and-agent-first` (vault). Code:
`internal/handler/owner_inbox.go`, table `owner_inbox` (00095), the admin page
`frontend/src/routes/waiting`, and `whats_waiting` / `clear_waiting_item` over MCP.

- **Every notice for an owner is written to the inbox first,** whatever else delivers it
  (Telegram, the approval email). Today: what a guest left when their chat is over
  (`reportChat` → `inboxAddHeld`), a link booked (`notifyOwnerBooked`), a link that ran out
  (`tellRanOut`) or has no times left (`tellLinkEmpty`), and every approval an agent could not
  get on a card (`askOwnerApproval`). A new notice for the owner goes through `inboxAdd` with a
  `source_key` naming what it is about, so it lands once however often its sender runs.
- **An item points at its state and never copies a decision.** A held item, a pending
  approval or a link decides whether it is still open (`inboxSettled`, run on every read).
  A Telegram tap, the email page, the agent and the page all close the same item.
- **Deciding is the approval page's code** (`describeApproval`, `decidePending`,
  `actOnApproval`), which runs the card's taps. The page sends back the fields the decision was
  drawn with, so a press that did not see a clash does not book over it. Do not add another
  way to approve here; no agent call decides (`clear_waiting_item` refuses decisions).
- **Decide takes the owner's browser session only.** `RequireAuth` also accepts API keys,
  which an agent may hold, so `DecideInboxItem` refuses any request with a key or without a
  session cookie for the same person (`TestInbox_anAPIKeyCannotDecide`), as the email page does.
- **Clear** is for news, housekeeping and a guest's note: a note is resolved `handled`, so
  `whats_waiting`'s older groups stop listing it too.
- **Words:** titles and details are BookMeet's own, never calendar titles and never what a
  guest typed. Guest text is read from the held item when shown: `guest_words` to an agent,
  a quote on the page.
- **Seen and the count:** shown on the page or in `whats_waiting` marks an item seen. The
  number (nav badge, the line every assistant tool reply ends with, `mcpWaitingLine`) is open
  decisions plus anything unseen.
- **No channel is required.** With no Telegram and no email, approvals and a guest's
  suggestions still wait here; the agent is told "waiting in BookMeet under Waiting on you".
- **Owned by one person:** every query filters `user_id`; another person's item reads as not
  found (`TestInbox_onlyTheOwnersOwn`).
- Not yet: bookings, cancellations and moves made on the public booking or manage pages (only
  personal link notices come in today); phone notifications and the email fallback read from
  here next (spec part 4); a badge on the MCP card (`_meta["bookmeet/waiting"]` is sent).
