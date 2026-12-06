# Zoom integration

## BookMeet's hosted service (since 1.48.0)

BookMeet has **one Zoom app of its own**, shared by every account, the way its Google app
is. Its keys live in the server's secrets, never in a database or this repository:

| Secret | What it is |
|---|---|
| `ZOOM_CLIENT_ID`, `ZOOM_CLIENT_SECRET` | The app's client id and secret |
| `ZOOM_SECRET_TOKEN` | The app's Secret Token, which signs Zoom's removal notice |

The app is a **General app, user-managed**, with the scopes `meeting:write:meeting`,
`meeting:update:meeting`, `meeting:delete:meeting` and `user:read:user` (to read the Zoom
user id that a removal notice names). In the Zoom app:

- Redirect URL and allow list: `<BASE_URL>/v1/zoom/callback`
- Deauthorisation notification URL: `<BASE_URL>/v1/zoom/deauthorized`

Each person connects their own Zoom account on the **Calendar** page. Who sees Zoom at all
is the `zoom` feature flag: off for a new account, switched on per account in the
operator's console. Until Zoom has approved the app, only people Zoom lets authorize an
unpublished app can connect (see below), which is why the flag starts off.

- **Disconnect** in BookMeet revokes the token at Zoom and deletes it here.
- **Removing the app on Zoom's side** makes Zoom call the deauthorisation URL; BookMeet
  checks Zoom's signature and deletes that person's Zoom connection in every account they
  connected in. Their meeting types and bookings stay; a meeting type left on Zoom then
  shows "Connect Zoom" in its location list.
- A booking on a Zoom meeting type whose host is no longer connected is still made, with
  no meeting link, as before.

The rest of this file is Calnode's original text for a self-hosted install.

## Self-hosted: one app per install

One Zoom OAuth app per Calnode instance (entered in **Settings → Zoom**), then each
host connects their **own** Zoom account through that app from the **Calendar** page.
Bookings with a Zoom location get a real meeting link minted under the assigned host's
account. The settings page shows the exact Redirect URL and required scope
(`meeting:write`); the app can stay unpublished for a single-account team.

## Multi-member teams: read this before inviting people

Zoom — not Calnode — decides who may authorize your app. An **unpublished** app can
only be authorized by users on the **same Zoom account** as the app owner. A member on
a different Zoom account clicks Connect and Zoom itself refuses; no callback, token,
or error ever reaches Calnode, so there is nothing to retry or work around in settings.

Your options, ranked honestly:

1. **Use the video already in the box.** Built-in LiveKit needs no per-user OAuth, no
   Zoom app, and no publication — see [VIDEO.md](VIDEO.md). For most teams hitting this
   wall, this is the answer: it converts "Zoom won't let us" into "we don't need Zoom".
2. **Work within Zoom's distribution rules.** Same-account joining, beta sharing, or
   publishing — with their real costs, spelled out in [DEPLOY.md](../DEPLOY.md) under
   "Zoom meeting links". That section is the reference for the Zoom-side mechanics;
   this file's recommendation is step 1 above.

What does **not** work: re-entering credentials, reinstalling, different hosting
(Docker vs Railway vs Render all behave identically), or having the member confirm
they own an active Zoom account. The refusal happens on Zoom's consent page under all
of them.

## Note for contributors

Per-member BYO Zoom apps (each host registers their own app) would technically work —
a member always authorizes their own app — and a PR doing it would be welcome if built
within these bounds: the instance app stays the default and fallback; per-user
credentials live entirely inside `internal/zoom` (storage + client routing) with no
changes to booking or meeting-mint flows; secrets use the existing envelope encryption.
That said, it is explicitly **not on the maintainers' roadmap**: it is a big chunk of
work that asks the least technical users to do the most technical thing (register a
Zoom Marketplace app each), while LiveKit already covers the need with zero
configuration. If you build it, build it within the bounds above.
