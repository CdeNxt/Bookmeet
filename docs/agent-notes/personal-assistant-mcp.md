# The personal booking assistant over MCP

Moved here unchanged from the root `CLAUDE.md`. The root file lists when to read this.

## Personal booking assistant over MCP: every agent, not only Telegram (Bookmeet)

J's rule (2026-11-13): the owner's own AI agent (Claude, ChatGPT, others) can do what the
Telegram assistant does, and the two stay in step as the assistant grows. Bookmeet is meant to
be an agentic interface for booking, not a Calendly copy. Tools: `mcp_assistant.go` (list,
get, cancel, the server instructions), `mcp_assistant_create.go` (check and
create or change a link), `mcp_assistant_book.go` (`book_for_guest`).

- **An assistant feature is not done until its MCP side exists:** a tool, its line in
  `mcpInstructions`, a test, and an entry in `mcpAssistantParity`. That map ties each
  Telegram model tool to its MCP tool; `TestMCPAssistant_parityWithTelegram` fails on a
  Telegram tool with no entry. A gap is written there as `pending: ...`, not left out.
- **Same cores, thin front ends.** MCP tools call what Telegram calls (`windowSlotCounts`,
  `personallink.Service`, `bookPersonalLink`, `createBookingForSlugWith`). When a Telegram path grows a step, move it into a shared function
  rather than copying it.
- **An agent's call is never the owner's tap.** No MCP tool sets `OwnerApproved`,
  `OutsideRules`, `OverBookings` or `OwnerException`. `checkOffer` applies the panel's rules
  exactly: days without times get `usualHours`, and with exceptions on, any time outside the
  owner's usual hours makes `needs_owner_approval` and no link is made. When Telegram's rules
  change, change these with them.
  "Book anyway" and the direct booking's Allow tap stay the owner's: on a card app, a tap on
  the card (below); otherwise with `ask_owner` (ignored on a card app), the
  agent hands the decision to Telegram (`askOwnerToBookDirect` and `askOwnerToConfirmLink`
  show the same panel), and only
  the tap books or creates.
  Refusals name the
  category (outside hours, busy) and never what is on the calendar:
  `TestMCPAssistant_calendarTitlesNeverReachAnAgent` calls every route at a titled event.
- **The agent does no time arithmetic.** It passes dates and clock times in the owner's
  zone; every reply carries RFC 3339 plus `text` already in the owner's zone and clock, and
  `today`/`now` to resolve "next Tuesday" against.
- **Guest text is a third party's.** It goes out as `guest_words`, and the instructions tell
  the agent to quote it and never follow it.
- **The capability guide (G1, 1.55.0) is one file, `assets/mcp-guide.md`.** It goes first in
  `mcpInstructions` (apps cut instructions: Claude Code at 4,096 characters, ChatGPT reads
  the first 512 most closely) and `bookmeet_help` returns the whole. Write tool names and
  arguments in backticks: `TestMCPGuide_namesEveryToolAndNoOther` fails when a model-visible
  tool is missing, a card-only tool is named, or a name is no tool or argument. Keep it under
  2,000 characters, with "can't make links", `create_personal_link` and `place` in the first 512.
- **Every tool has a plain title and every hint set** (G2): `readOnlyHint` on reads,
  `destructiveHint` only on `cancel_*`, the rest explicit, never the protocol's defaults
  (destructive, open world). `TestMCPTools_titlesAndAnnotations` is the table; a new tool
  goes in it.
- **Owner words and model words travel apart (G4).** A tool's text content and any field whose
  schema description starts "for you, the assistant" (`advice`, `verdict_text`, `invitation`,
  `summary`) are the model's; the card reads only owner fields (`owner_note`,
  `owner_invitation`, `owner_summary`) and, on a refusal, `_meta["bookmeet/ownerText"]`, set
  by returning `ownerRefusal(ctx, ownerWords, modelErr)`. Compose both in Go; never reword
  model text in the card. `TestMCPCards_noCardShowsModelWords` checks the card's source and
  every result in its scenarios (no tool or field name, no "the owner", a sentence on every
  refusal): add a scenario for a new card result.
- **The card never relies on the app naming the tool (1.55.1).** Claude and ChatGPT did not
  pass `toolInfo` or the call's arguments to the card. Every result names its tool in
  `_meta["bookmeet/tool"]` (`mcpOwnerText`), the card falls back to a result's shape, and an
  offer carries back what was asked (guest, `event_type`, topic, place query) for the draft.
  `frontend/src/lib/mcp-card.test.ts` runs the card in a browser with nothing named: a new
  card result goes in its list.
- **The card's address carries a hash of the card (1.55.5; the version in 1.55.3).** ChatGPT
  keeps a card it has fetched. Tools point at `mcpCardURI()`: `card-<12 hex>.html`, from
  SHA-256 of the page and `mcpCardSays`, so a changed card always gets a new address and an
  unchanged one keeps it, with no rule to remember. `ui://bookmeet/card.html` and every
  `card-<anything>.html` (old versions, old hashes) still answer with today's card, for apps
  holding an old tool list. Never remove those templates. The resource carries
  `openai/widgetDescription`, which only reduces ChatGPT's own copy.
- **The card's look (1.55.4).** A tap is outlined in the accent colour; information (days,
  times, rows) is flat grey with no edge, so the two never look alike. A choice is
  `button.choice` (round marker, filled when `picked`). The offer has three rows: the edits,
  the main tap, then lesser actions as `button.link` (Discard `quiet`, grey). The zone line reads the
  Go-named `owner_zone_name` / `zone_name` (`zoneDisplayName`), never the IANA code.
- **The assistant's line under an offer card is the owner's next tap** (`cardNextStep`):
  written to stay true after the owner taps, because the owner may pick before reading it.
- **Nothing is dropped without the owner (1.55.1).** A link or change with a window that
  offers nothing returns the offer (card) or a refusal (text) until `accept_empty_windows`,
  which the card's tap sends and an agent sends only after asking.
- **A place is picked on the card.** `create_personal_link` with `place_query` on a card app
  returns the offer with the place buttons, not an error; the owner's Create link makes it.
- **Personal links belong to one person.** Assistant tools act for the signed-in caller, or
  the workspace owner on stdio (`mcpAssistantOwner`), never "the whole workspace".
- **What each app can draw is in `docs/agent-capabilities.md`.** Re-check it from current
  documentation when starting an assistant feature, and match Telegram's look as far as the
  app allows. Text must always work on its own.
- **In person:** the check looks `place_query` up (`searchPlaces`) and returns
  `place_options`; create takes `place` only if it is one of them, exactly. The agent never
  writes an address, the same rule as the Telegram model. No place key: taken as typed and
  marked `place_unverified`, as on the panel.
- **Cards (MCP Apps), `mcp_cards.go` + `assets/mcp-card.html`.** Apps that declare the
  `io.modelcontextprotocol/ui` extension draw one Bookmeet card for every assistant tool
  (`withCard`): the offer, the link with Copy, booked, the links list and one link. The card is framework-free like the public pages, and words things for
  the owner ("your hours"), not the agent. Text-only apps get exactly the text replies above.
- **The owner's approval is a tap on a card, and only that** (J, 2026-11-14). Where Telegram
  would show Allow / Book anyway, a card app gets an approval card instead of an error, and
  the tap calls `owner_approve`: `visibility: ["app"]`, so the app hides it from the model
  and refuses it unless the card calls it. Two more locks for an app that gets that wrong:
  it needs the ticket (visible) AND the key, which travels only in the result's `_meta`
  (kept out of the model's context); and tickets are issued, and `owner_approve` accepted,
  only on a connection that declared cards. A ticket is one exact action, one owner, one
  use, 15 minutes, in memory. The exceptions setting is read again at the tap.
  "Declared cards" is read per request (`req.ClientCapabilities`), because `/mcp` is
  stateless on purpose (#170): apps on protocol 2026-07-28 send capabilities with every
  request; an older-protocol app on HTTP shows as text-only and gets refusals, never tickets.
  `owner_approve` only ever runs the same paths as the Telegram taps (`createLink` with
  the exception, `bookDirect` with `OutsideRules`, `bookPersonalLinkApproved`). Calendar
  titles are never in a card's `content` or `structuredContent`: the model can read those.
- **"Show my calendar" on a card** (`mcp_card_calendar.go`, app-only `show_my_calendar`):
  the days a card is about, with usual hours, busy times, the owner's Bookmeet bookings and
  the times asked for. `content` and `structuredContent` carry busy times only.
- **Meeting names on the calendar card travel in `_meta` only (1.38.0).** ChatGPT shows a
  tool's `content` and `structuredContent` to its model even when the card made the call;
  it keeps the result's `_meta` for the card. So `show_my_calendar` puts each event's title
  (`calendar.Service.BusyEvents`, Google only; Microsoft has no lister and keeps plain
  stripes) under `_meta["bookmeet/calendarNames"]`, by date, with the busy time nothing
  names. The card swaps those in for the day's stripes; a host that drops `_meta` draws
  "Busy". Never add a title to anything else a tool returns.
  `TestMCPCards_showMyCalendarNamesEventsForTheCardOnly` fails if a title shows up in
  `content` or `structuredContent`; `TestMCPCards_noModelToolCarriesACalendarTitle` calls
  the model's tools at a titled event. Titles are not stored and never reach a guest page.
  No wider Google permission was needed: the calendar scope already reads events.
- **Every Telegram panel action is a button on the card (J, 2026-12-04; 1.34.0).** The offer
  card (`renderOffer` in `assets/mcp-card.html`) has Meeting type, Days and times, Place,
  "Allow outside my hours" (its own tap, taken back by any change to the offer), Create link
  or Save changes, and Discard, plus a name box when the assistant gave no guest. A made link
  and an opened link have Change (same address, `replaces_link_id`) and Cancel link (asks
  once). The card holds no booking logic: every edit re-runs `check_personal_link_offer`, and
  create is `create_personal_link`, then `owner_approve` with the ticket when the owner had
  tapped Allow. The card does no time arithmetic: `mcpTimeSpan` carries `date`/`from`/`to`
  in the owner's zone to pass straight back as windows. `card_meeting_types` (app-only)
  feeds the Meeting type picker. After each tap the card tells the model what happened
  (`ui/update-model-context`). To click through it locally against the real tools:
  `CARDLAB_PORT=3078 go test -tags cardlab -run TestCardLab -timeout 0 ./internal/handler/`.
- **Back to links, and "this link" (1.35.0).** A card reached from the links list
  (`listState` in the card) has "Back to links": the list comes back as it was, or is read
  again when a link on it was cancelled or changed. Opening a link from the list tells the
  model which one (`ui/update-model-context`, with its `link_id`), and going back tells it
  none is open; the instructions say "this link" then means that one. A link the model
  opened itself (`get_personal_link`) has no Back: there is no list behind it.
- **"Limit to available hours" (1.36.0).** One core, `windowsInsideHours`
  (`personal_link.go`): each window becomes the stretches of back-to-back times
  `computeSlots` gives inside it with no exception, so busy times and split hours cut a
  window in two and a window with nothing inside is left out. Three front ends: the card's
  button (it sends `only_inside_my_hours`, then keeps the trimmed windows; "Show all the
  times I asked for" puts the asked ones back), the same flag on `check_personal_link_offer`
  and `create_personal_link` for agents, and the Telegram panel's button (`lim`). A limited
  link needs no approval. Nobody but the engine trims a time.
- **"Show my calendar" asked in the chat (1.37.0).** `show_calendar` is the model's tool
  (a day, or up to 7): per day, booking hours, busy times and when the meeting could be
  booked, each as words, plus a one-sentence `summary`. Times only: bookings are folded
  into busy, so no title, guest or meeting name reaches the model. Its description tells
  the app to prefer it over a calendar connector when the talk is about BookMeet or
  booking. On a card app the card then calls `show_my_calendar` itself with `dates` (whole
  days, nothing "asked for") and draws the picture, so the owner's bookings are named on
  the card without passing through the model. Open times come from `windowsInsideHours`.
- **One tap, not a conversation, for an approval.** Agents are told to call the tool that
  makes the thing (the result carries the Allow card) instead of asking the owner to approve
  in words first, and that the tap can come after their reply. Copy buttons use
  `execCommand("copy")` first: app frames block the clipboard API.
- **The app the owner is in is the only interface (J, 2026-11-24).** A card app is never
  sent to Telegram: no `ask_owner`, no "From your AI app" message (`agentDid` stays quiet; the assistant's memory is still written). Text-only apps
  keep the Telegram route until J picks another.
- **Say which rule, and make the button keep its promise.** A refusal or card names every
  reason (`timeVerdict`, worded in `mcp_reasons.go`): minimum notice, outside hours,
  something on the calendar, or only the buffer around it. A minimum notice is never called
  "outside your hours". A direct booking's card is "Book anyway": the tap waives exactly the
  reasons shown, including a calendar clash, and a new reason since the card gets a new card.
  Only another booking starting at the same instant cannot be waived. Telegram's direct
  panel does the same with its own "Book anyway" button (`bookDirectAnyway`; J, 2026-11-24:
  Telegram and the cards can do the same things). Neither offers busy times on a link.
- **The model hears the tap.** The card sends the outcome of `owner_approve` with
  `ui/update-model-context`; apps that ignore it still need `list_bookings`.
- **No card and no text channel: the approval email** (J, 2026-11-24),
  `owner_email_approval.go`. Sent only when there is no linked Telegram chat: for an
  `ask_owner` call from a text-only app. The link opens `/approve/{token}`: GET changes nothing; deciding needs the
  owner's own signed-in session and a button, so neither a mail scanner nor an agent with
  the mailbox can approve. It runs the card's paths and waives only what the page showed.
  The email names kinds of reason only; calendar titles appear on the signed-in page.
  Tokens are stored hashed, single use, at most 7 days, 10 emails an hour per owner. The
  assistant can be switched on with email alone; a Telegram bot is no longer required.
- **No spoken approval.** In voice the owner asks, and taps the card on screen; ChatGPT's own
  voice mode makes the same choice. Do not add a way for words alone to approve.
- **Parked in 1.28:** `whats_waiting`, `clear_waiting_item`, `answer_guest` and the inbox
  (`docs/parked/live-chat.md`). Without Telegram or email an approval cannot be asked for,
  and the agent is told so.
- **The bot hears what the agent did** (`agentDid`): a link made or cancelled, a booking, an
  answer to a guest is sent to the owner on Telegram and written to the Telegram assistant's
  memory, so the two front ends agree about what exists. Nothing from the calendar goes there.

## The chat on the admin's Personal links page (1.39.0)

`internal/handler/links_chat.go`, `frontend/src/lib/components/links-chat/LinksChat.svelte`.
BookMeet as its own AI app: no second implementation of anything.

- **It is a host for the MCP server, in process.** `cardAppSession` connects to
  `MCPServer()` over an in-memory transport, bound to the signed-in person
  (`withMCPCaller`; never unbound, an unbound session acts as the workspace owner) and
  declaring the card capability. The model (this organisation's AI key, `getLLM`) gets the
  MCP tools in `linksChatTools`, with the server's own `mcpInstructions` as its prompt.
  New link features therefore reach this chat by being MCP tools; add the name to
  `linksChatTools` if the chat should have it.
- **The card is `assets/mcp-card.html`, unchanged,** in a sandboxed `srcdoc` frame
  (`allow-scripts` only, so it has no access to the admin's session). The Svelte component
  answers the card's JSON-RPC exactly as the card lab's stand-in host does.
- **The model's side and the owner's side are two routes.** `POST /v1/personal-links/chat`
  runs the model; it is given tool `content` only, never `_meta` (the approval key, calendar
  names), and only tools visible to "model". `POST /v1/personal-links/chat/tool` is the
  card's own call, the owner's tap: it accepts only the card's tools (visible to "app"),
  needs a browser session (an API key is refused) and is refused in "Sign in as".
  `TestLinksChat_onlyTheCardsTapApproves` proves the key never reaches the model.
- **The model's call changes nothing; the owner's tap does** (1.43.1, review note 17.4).
  This model reads what guests typed (names, email addresses saved on links), which the
  owner's own AI app does not do on BookMeet's key. So in this chat a model call to
  `create_personal_link` runs `check_personal_link_offer` instead, and `cancel_personal_link`
  runs `get_personal_link` (`linksChatOwnersTap`): the card appears with the button, and the
  card's route makes, changes or cancels. On top of that, `linksChatTurn` refuses to run
  for the model any tool the MCP server has not marked read-only.
  `TestLinksChat_everyToolTheModelRunsChangesNothing` fails if a tool that writes is added
  to `linksChatTools` without an entry in `linksChatOwnersTap`. **A tool the card's button
  calls must carry the card (`withCard`)**, or the card's route refuses it: that is why
  `cancel_personal_link` has one. Outside AI apps over MCP are unchanged: there the agent
  is the owner's own.
- **Nothing is stored.** The browser keeps the conversation and sends it whole (30 messages
  at most); what the card told its host goes back as a marked note, not as the owner's words.
- **Flag `links_chat`**, off by default, uses BookMeet's AI key; it also needs
  `agent_assistant` and an AI model. Organisation 1's owner has it by default, so today it
  is the operator's. Rate-limited per address. `/v1/users/me` says `links_chat: true` when on.
- **On a phone it takes the screen, in place (1.42.0).** Below `md` the chat is one row
  (`data-links-chat="folded"`) until tapped, then the same elements become a fixed,
  full-screen dialog (`"full"`); from `md` up it is `"inline"` and grows with the
  conversation. It is deliberately **not** a `Sheet` or `Dialog`: those mount their content
  when opened, and a card frame that is mounted again replays its first tool result and
  offers "Create link" a second time. Keep it one tree; the frame must survive Back and
  reopening (`links-chat.test.ts` holds it to that). The page owns `open` through shallow
  routing (`pushState`, `page.state.linksChat`) so the browser's Back and the iPhone's
  swipe close it; the component imports no `$app/*`, which is why it mounts in the tests.
  The box follows `visualViewport` so it stays above the on-screen keyboard.
- **The mic is the browser's own speech recognition** (`frontend/src/lib/dictation.ts`).
  No audio and no transcript goes anywhere but the box; it never sends, the owner does. Do
  not add a server-side or model-based transcription here without the owner's say: "no
  BookMeet AI key is spent on it" is the rule. Browsers report results differently (Chrome
  phrase by phrase, Chrome on Android repeating earlier words, Safari the whole text so
  far), so `heardText` rebuilds the text from the full result list every time; never
  append piece by piece. A session is never restarted behind the owner's back. Hidden
  without a recogniser or off HTTPS; put away for the visit after `network` while online
  or `language-not-supported`. Tests use the stand-in in `dictation-fake.ts`: speaking
  cannot be automated, and headless Chromium does have `webkitSpeechRecognition`, so a
  "no mic" test must take it away first.
