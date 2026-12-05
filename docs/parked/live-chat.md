# Parked: Live Chat and "Waiting on you"

Removed from the app in 1.28.0 (owner's decision, 2026-12-04). Nothing was lost: the last
version with both is tagged, and the data is still in the database.

## What it was

- **Live Chat**: the guest's AI chat on a personal link (`GET /i/{token}`,
  `POST /v1/links/{token}/chat`). The guest gave an email and phone, picked a time or
  suggested others, and could leave a note. What they left was held and sent to the owner as
  one Telegram message (or an approval email) when the chat ended.
- **Waiting on you**: the owner's inbox in the admin app (`/admin/waiting`, a menu badge,
  `GET /v1/inbox`, `POST /v1/inbox/{id}/clear`, `POST /v1/inbox/{id}/decide`), and the same
  list for a connected AI app.
- **AI-app tools that only served them**: `whats_waiting`, `clear_waiting_item`,
  `answer_guest`, the `left_for_owner` part of `get_personal_link`, and the line every
  assistant reply ended with ("n waiting").
- **Guest-suggested times**: the owner booking a time a guest proposed, including "Book
  anyway" over a clash (`bookPersonalLinkApproved`, `suggestedTimeVerdict`, the `suggestion`
  kind of approval on cards and in the approval email).
- **The `guest_chat` feature flag.**

Parked with it, because they were built on it: **auto-book** (book a guest's suggested time
when it fits the owner's rules; spec `SPEC-flags-and-agent-first` part 3, never merged) and
**phone notifications** (part 4, which read from the inbox).

## Where it is

- Git tag `live-chat-1.27.1` and branch `parked/live-chat`: the last version with all of it,
  working, with tests and notes.
- The removal is one commit on `bookmeet`, `fef099a` (pull request 21, "Park Live Chat",
  merged with a merge commit so the single commit can be reverted).

Files removed: `internal/handler/personal_link_chat.go`, `owner_inbox.go`,
`templates/plink.html`, `frontend/src/routes/waiting/`, their tests, the `plink_*` strings
in every locale, the `.plink-*` styles, and the parts of `personal_link_report.go`,
`owner_email_approval.go`, `mcp_assistant*.go`, `mcp_cards.go` and `assets/mcp-card.html`
that served them. The agent notes for both are in the tag
(`docs/agent-notes/owner-inbox.md`, `personal-assistant.md`).

## What stayed

- **Every table and migration.** Never drop them. `owner_inbox` (00095),
  `personal_link_messages` (00086), `personal_link_held` (00087), and the chat columns on
  `personal_links` (`chat_mode`, `chat_*_at`, `details_done`, `guest_locale`, 00086 to
  00091) keep their rows. Nothing writes to them now.
- `internal/personallink` still has the functions that read and write those tables (`Hold`,
  `HeldItems`, `Messages`, `ChatsOver` and so on). Nothing calls them; they are the data
  layer a restore needs.
- Link statuses `proposed` and `followup` may still be on old rows. They are shown as "open".
- Owner approvals: "Book anyway" on the card and on Telegram, and the approval email with
  its signed-in page (`/approve/{token}`). Without the inbox an approval has to reach the
  owner by Telegram or email; with neither, the agent is told the owner could not be asked.
- Telegram still tells the owner when a link ran out or has no times left.
- `cmd/lab`: guest scenarios are refused (`guestChatAvailable`); owner scenarios run.

## Why it was parked

The owner's test run of 1.23 to 1.27 (vault, `TEST-FEEDBACK-2026-12-04`):

- **J**: a link made with the guest's email asked for the email again above a phone box.
- **K**: "Suggest another time" asked for exact start times again and again.
- **L**: the guest got no solid times; Waiting on you made one card per message, with only
  Clear, and no way to see the chat or the guest.

Too many moving parts to fix before going live. A personal link now opens the standard
booking page limited to its own times.

## What must be true to bring it back

Push notifications to the owner: from Claude and ChatGPT's own apps, or from a developed
Telegram or phone channel. A guest's message is only worth taking if the owner hears of it
in time to answer.

## How to restore

1. Cut a branch from `origin/bookmeet`.
2. `git revert fef099a`.
3. Fix what has changed since: the personal link booking page now owns `GET /i/{token}`, so
   the chat needs another address or a switch between the two; migrations need no change.
4. Re-add the routes to `internal/orgs/router.go` and the isolation suite, and the tools to
   `mcpAssistantToolNames` and the parity table (the revert does this; check the result).
5. `make verify`, then the isolation suite.
