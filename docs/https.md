# HTTPS deployment (recommended default)

OpenManage serves plain HTTP on its own port. Put a TLS reverse proxy in front for routine use, so logins and session cookies are encrypted in transit.

## Steps

1. Keep `OPENMANAGE_PORT=127.0.0.1:8080` (loopback only). The proxy runs on the same host and is the only thing reachable from the LAN.
2. Set `OPENMANAGE_COOKIE_SECURE=true` in `.env`, then `docker compose up -d`.
3. Set `OPENMANAGE_TRUSTED_PROXY` to the proxy's IP or CIDR (comma-separated for several). Without it every user shares the proxy's address, so ten wrong logins lock everyone out. Only that peer's `X-Forwarded-For` is believed. HSTS is sent when cookies are Secure.
3. Run a reverse proxy with a certificate your browsers trust. Caddy example (`Caddyfile`):

   ```
   openmanage.home.arpa {
       tls internal
       reverse_proxy 127.0.0.1:8080
   }
   ```

   `tls internal` uses Caddy's own CA; install its root certificate on your devices. For a public DNS name, drop `tls internal` and Caddy gets a Let's Encrypt certificate (DNS challenge for LAN-only names). Nginx, Traefik or a Proxmox-side proxy work the same way: terminate TLS, forward to `127.0.0.1:8080`.
4. Open `https://openmanage.home.arpa`. Log in once to confirm the session cookie carries the `Secure` flag (browser dev tools, Application, Cookies).

## Rules

- With `OPENMANAGE_COOKIE_SECURE=true`, plain HTTP login fails (the browser drops the cookie). Use only the HTTPS address.
- Never port-forward the app or the proxy to the internet.
- Direct HTTP on a LAN IP is the less-secure fallback: trusted, isolated LAN only, never guest or shared Wi-Fi.
- Back up proxy config and certificates separately (see [Backup and recovery](backup-recovery.md)).

## Why the cookie default stays `false`

A Secure cookie breaks plain-HTTP installs (login appears to succeed, then the session is lost). The default stays `false` so first-run on loopback or a trusted LAN works. The documented path is HTTPS plus `true`.
