#!/bin/sh
# Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.
set -e

mkdir -p /data

# A private door on the owner's Tailscale network. Runs only in an image built with
# TAILSCALE=1 and given TAILSCALE_AUTHKEY; without the key the app runs exactly as it does
# without Tailscale. Everything here is in the background and never fatal: the app starts
# the same whether or not the network answers. The node's identity is kept on the data
# volume, so the key is spent once, on first start.
#
# What is served there is TAILSCALE_SERVE:
#   app          (default; staging before the console) the app itself, at
#                https://<TAILSCALE_HOSTNAME>.<tailnet>.ts.net
#   console      (production) the operator console's own listener and nothing else, on 443.
#                The app's port is never served on the tailnet.
#   app+console  (staging) the app on 443 as before, and the console on 8443.
# The console is the program's second listener, on 127.0.0.1:BOOKMEET_CONSOLE_PORT, open
# only with BOOKMEET_CONSOLE=tailnet. It trusts the Tailscale-User-Login header that
# `tailscale serve` sets, which is why nothing else may forward to it.
if [ -n "${TAILSCALE_AUTHKEY:-}" ] && command -v tailscaled >/dev/null 2>&1; then
    mkdir -p /data/tailscale
    # Userspace networking: no TUN device or firewall rules needed, and inbound "serve"
    # traffic is all this is for.
    tailscaled --tun=userspace-networking --statedir=/data/tailscale 2>&1 \
        | sed 's/^/tailscaled: /' &
    (
        app="http://127.0.0.1:${PORT:-3000}"
        console="http://127.0.0.1:${BOOKMEET_CONSOLE_PORT:-3001}"
        n=0
        until tailscale status --json >/dev/null 2>&1 || [ "$n" -ge 20 ]; do
            n=$((n + 1)); sleep 1
        done
        if ! tailscale up --auth-key="$TAILSCALE_AUTHKEY" \
                --hostname="${TAILSCALE_HOSTNAME:-bookmeet-staging}" --timeout=60s; then
            echo "tailscale: could not join the tailnet; the app runs without it" >&2
            exit 0
        fi
        # Serve settings made with --bg are kept in the state directory across restarts.
        # Start from nothing each time, so what is served is only what is asked for below
        # (a console-only machine must never keep an older "serve the app" setting).
        tailscale serve reset >/dev/null 2>&1 || true
        case "${TAILSCALE_SERVE:-app}" in
            app)
                tailscale serve --bg "$app" >/dev/null \
                    && echo "tailscale: serving the app on the tailnet" ;;
            console)
                tailscale serve --bg --https=443 "$console" >/dev/null \
                    && echo "tailscale: serving the console, and only the console, on the tailnet" ;;
            app+console)
                tailscale serve --bg "$app" >/dev/null \
                    && tailscale serve --bg --https=8443 "$console" >/dev/null \
                    && echo "tailscale: serving the app (443) and the console (8443) on the tailnet" ;;
            *)
                echo "tailscale: TAILSCALE_SERVE is not app, console or app+console; serving nothing" >&2
                false ;;
        esac || echo "tailscale: could not serve on the tailnet; the app runs without it" >&2
    ) &
fi

if [ -n "$LITESTREAM_REPLICA_URL" ]; then
    # Restore the latest snapshot only if the DB file doesn't already exist.
    # -if-replica-exists prevents an error when the replica bucket is empty
    # (e.g. very first deploy).
    if [ ! -f /data/calnode.db ]; then
        litestream restore \
            -config /etc/litestream.yml \
            -if-replica-exists \
            /data/calnode.db
    fi

    # Start calnode under Litestream so WAL changes are streamed continuously.
    exec litestream replicate \
        -config /etc/litestream.yml \
        -exec "/calnode"
else
    # No replica configured — run directly (local dev or first-time setup).
    exec /calnode
fi
