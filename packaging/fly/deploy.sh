#!/bin/sh
# Deploy the checked-out commit to Fly.io and confirm the app reports it.
#
#   packaging/fly/deploy.sh staging      any pushed commit that contains origin/bookmeet; test it on the tailnet (bookmeet-staging.<tailnet>.ts.net)
#   packaging/fly/deploy.sh production   only a commit on origin/bookmeet that staging is running
#
# Needs: flyctl signed in (fly auth login) and a clean checkout. Bump VERSION (1.N) in the push.
# Ask the owner before a production deploy: it replaces the live app.
# Before a production deploy it snapshots every volume of the app, waits for each snapshot to
# finish and prints its ID; if any snapshot fails, nothing is deployed (J, 2026-12-08).
# After a production deploy it adds a release line to the venture's LOG.md in the owner's
# Obsidian vault, Tokamak Labs Hub (BOOKMEET_VAULT, else the laptop or iMac location below).
# No vault on this machine: it says so, and the line must be added by hand.
set -eu
cd "$(dirname "$0")/../.."
target=${1:-}
case "$target" in
  staging)    app=bookmeet-staging; config=packaging/fly/fly.staging.toml ;;
  production) app=bookmeet;         config=packaging/fly/fly.toml ;;
  *) echo "Usage: packaging/fly/deploy.sh staging|production" >&2; exit 2 ;;
esac
# The vault syncs between machines but sits in a different place on each: in Documents on a
# laptop, shared on the iMac. BOOKMEET_VAULT overrides both.
vault=${BOOKMEET_VAULT:-}
if [ -z "$vault" ]; then
  vault="$HOME/Documents/Tokamak Labs Hub/10 Ventures/bookmeet"
  [ -d "$vault" ] || vault="/Users/Shared/ObsidianVault/10 Ventures/bookmeet"
fi
version=$(tr -d '[:space:]' < VERSION)
commit=$(git rev-parse HEAD)

# versionURL <app>: where to ask that app's /version. Production at its fly.dev address;
# staging has no public address since Jonah's lockdown (2026-12-07), only its tailnet name,
# so it is asked there. The tailnet's name is read from this machine's Tailscale, never
# written in this public repo; BOOKMEET_STAGING_URL overrides it.
versionURL() {
  if [ "$1" = bookmeet-staging ]; then
    if [ -n "${BOOKMEET_STAGING_URL:-}" ]; then echo "$BOOKMEET_STAGING_URL/version"; return; fi
    suffix=$(tailscale status --json 2>/dev/null | sed -n 's/.*"MagicDNSSuffix": *"\([^"]*\)".*/\1/p' | head -1)
    [ -n "$suffix" ] || { echo "Staging is on the tailnet only: connect Tailscale, or set BOOKMEET_STAGING_URL." >&2; return 1; }
    echo "https://bookmeet-staging.$suffix/version"
  else
    echo "https://$1.fly.dev/version"
  fi
}

# running <app>: the /version answer of that app. A sleeping machine starts on the request,
# hence the retries.
running() {
  url=$(versionURL "$1") || return 1
  n=0
  while [ "$n" -lt 30 ]; do
    if out=$(curl -fsS -m 8 "$url" 2>/dev/null); then echo "$out"; return 0; fi
    n=$((n + 1)); sleep 4
  done
  return 1
}

# snapshotIDs <volume>: the IDs of that volume's snapshots, one per line, each followed by its
# status ("vs_... created"). flyctl prints one JSON field per line; no jq needed.
snapshotIDs() {
  list=$(fly volumes snapshots list "$1" --app "$app" --json) || return 1
  printf '%s\n' "$list" |
    awk -F'"' '/"id":/ { id = $4 } /"status":/ { if (id != "") print id, $4; id = "" }'
}

# snapshot: an on-demand snapshot of every volume of $app, before production is replaced.
# flyctl returns once a snapshot is scheduled, so this waits until the new one is "created".
# Prints "<volume>=<snapshot>" pairs in $snapshots; any failure exits, and nothing is deployed.
snapshot() {
  vols=$(fly volumes list --app "$app" --json) ||
    { echo "Could not list the volumes of $app. Not deploying." >&2; exit 1; }
  vols=$(printf '%s\n' "$vols" | sed -n 's/.*"id": *"\(vol_[^"]*\)".*/\1/p')
  [ -n "$vols" ] || { echo "$app has no volumes to snapshot. Not deploying." >&2; exit 1; }
  snapshots=""
  for vol in $vols; do
    before=$(snapshotIDs "$vol") || { echo "Could not list the snapshots of $vol. Not deploying." >&2; exit 1; }
    echo "Snapshotting $vol before the deploy"
    fly volumes snapshots create "$vol" --app "$app" >/dev/null ||
      { echo "The snapshot of $vol failed. Not deploying." >&2; exit 1; }
    id=""; n=0
    while [ "$n" -lt 60 ]; do
      sleep 10; n=$((n + 1))
      now=$(snapshotIDs "$vol") || continue
      new=$(printf '%s\n' "$now" | while read -r sid status; do
        printf '%s\n' "$before" | grep -q "^$sid " || echo "$sid $status"
      done | tail -1)
      [ -n "$new" ] || continue
      case "${new#* }" in
        created) id=${new%% *}; break ;;
        failed|error|deleted) echo "The snapshot of $vol ended as '${new#* }' (${new%% *}). Not deploying." >&2; exit 1 ;;
      esac
    done
    [ -n "$id" ] || { echo "The snapshot of $vol did not finish within 10 minutes. Not deploying." >&2; exit 1; }
    echo "Snapshot of $vol: $id"
    snapshots="${snapshots:+$snapshots }$vol=$id"
  done
}

[ -z "$(git status --porcelain)" ] || { echo "Uncommitted changes: commit them first." >&2; exit 1; }
git fetch --quiet origin
[ -n "$(git branch -r --contains "$commit")" ] || { echo "This commit is not on GitHub: push first." >&2; exit 1; }
if [ "$target" = production ]; then
  git merge-base --is-ancestor "$commit" origin/bookmeet || { echo "Production takes commits on origin/bookmeet only." >&2; exit 1; }
  case "$(running bookmeet-staging || true)" in
    *"$commit"*) ;;
    *) echo "Staging is not running $commit. Run 'packaging/fly/deploy.sh staging' and check it first." >&2; exit 1 ;;
  esac
  # Production's console sits behind Cloudflare Access (J, 2026-12-07). Without its settings
  # this release has no console at all, so it waits until Jonah's Access app and Fly's
  # certificate are in place and the settings are set: on fly.toml's [env] or as Fly
  # secrets (names only are read here, never values). BOOKMEET_OPERATOR_EMAIL is who the
  # console's owner is recorded as at the first start: without it nobody is on the staff list.
  if [ -f internal/orgs/console_cloudflare.go ]; then
    have="$(fly secrets list --app "$app" --json 2>/dev/null || true) $(sed -n '/^\[env\]/,/^\[/p' "$config")"
    for name in BOOKMEET_OPERATOR_EMAIL BOOKMEET_CONSOLE BOOKMEET_CONSOLE_HOST BOOKMEET_CF_ACCESS_TEAM_DOMAIN BOOKMEET_CF_ACCESS_AUD; do
      case "$have" in
        *"\"$name\""*|*"$name ="*|*"$name="*) ;;
        *) echo "Production has no $name. Set the console's Cloudflare settings first (docs/agent-notes/operator-console.md)." >&2; exit 1 ;;
      esac
    done
  fi
else
  # Staging takes any pushed branch, but only one that already holds everything on bookmeet.
  # A branch cut before a release would put staging back to before it, and its database has
  # already run that release's migrations. This is how staging lost work three times on
  # 2026-11-13. Fix: git merge origin/bookmeet, test, push. STAGING_BEHIND_OK=1 overrides,
  # for deliberately testing an older commit.
  if ! git merge-base --is-ancestor origin/bookmeet "$commit" && [ "${STAGING_BEHIND_OK:-}" != 1 ]; then
    echo "This commit does not contain origin/bookmeet. Merge it in first: git merge origin/bookmeet" >&2
    exit 1
  fi
fi

snapshots=""
[ "$target" = production ] && snapshot

branch=$(git rev-parse --abbrev-ref HEAD)
echo "Deploying $version ($commit, branch $branch) to $target ($app)${snapshots:+, snapshot $snapshots}"
# Staging never gets a public address back (Jonah's lockdown, 2026-12-07): a plain deploy
# of a config with an http_service would allocate one.
public=""
[ "$target" = staging ] && public="--no-public-ips"
fly deploy . --config "$config" --app "$app" --ha=false $public \
  --build-arg "VERSION=$version" --build-arg "COMMIT=$commit"

if [ "$target" = staging ] && [ -n "$(fly ips list --app "$app" --json 2>/dev/null | tr -d '[:space:][]')" ]; then
  echo "Staging has a public address again. Release it now: fly ips list --app $app, then fly ips release." >&2
  exit 1
fi

case "$(running "$app" || true)" in
  *"$commit"*) echo "$target now runs $version ($commit)" ;;
  *)
    echo "$target does not report $commit. Check: fly logs --app $app" >&2
    echo "To go back: fly releases --app $app --image, then fly deploy --app $app --config $config --image <previous image>." >&2
    [ -z "$snapshots" ] || echo "Data from before this deploy: $snapshots (fly volumes create data --snapshot-id <id> --app $app)." >&2
    exit 1 ;;
esac

if [ "$target" = staging ]; then
  echo "Check it at $(versionURL bookmeet-staging | sed 's#/version$##'), then: packaging/fly/deploy.sh production"
  exit 0
fi
line="- $(date +%F) release $version ($(git rev-parse --short HEAD)) deployed to Fly.io, snapshot $snapshots: $(git log -1 --format=%s)"
if [ -w "$vault/LOG.md" ]; then
  printf '%s\n' "$line" >> "$vault/LOG.md"
  echo "Logged in $vault/LOG.md. If this release changed hosting, settings or how to release, correct CONTEXT.md there too."
else
  echo "No vault at $vault. Add this line to the venture's LOG.md by hand:"
  echo "$line"
fi
