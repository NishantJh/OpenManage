# Structure reviews: open items (2026-11-18)

Part of the [reviews](../reviews.md). Sources: [project](project-structure-2026-11-18.md), [frontend](frontend-structure-2026-11-18.md), [backend](backend-structure-2026-11-18.md), raw dives ([frontend](raw-frontend-deep-dive-2026-11-18.md), [backend](raw-backend-deep-dive-2026-11-18.md)). Resolved in the reviews: PS1-PS4 (debris, worktrees), PS1/PS6 file fixes (this PR). Mostly structure debt, nothing broken.

## Quick wins (one PR each, [handoff](../handoffs/structure-quick-wins.md))

| ID | Item |
|---|---|
| FS9 | App-root error boundary (one render crash blanks the app now). DONE 2026-11-18: `components/AppBoundary.tsx` wraps the app in `App.tsx` — plain sentence + kit Reload button, no stack trace; demo check in the PR. |
| FS6 | `ui-control-gate.sh` ratchet also counts raw `<input>` and `<textarea>`. DONE 2026-11-18: `raw_input` (14) and `raw_textarea` (9) added and baselined with `--update`; adding a raw input fails the gate; known raw inputs left as-is; `docs/ui.md` rule 0 names textarea. |
| FS3 | One `useReservationChange` hook for the 4 copied DHCP ack flows. DONE 2026-11-18: `web/src/useReservationChange.ts` owns preview/409-ack/apply; `IpamReservations`, `IpamReservationHistory`, `IpamPoolSuggest` and `DhcpCheck` lost their copies (no behaviour or wording change); the state machine is a pure classifier + transition covered by `useReservationChange.test.ts`. |
| FS8 | Type `role` once at `App.tsx` (16 `as Role` casts in `PageRouter.tsx`). DONE 2026-11-18: `toRole` guard in `permissions.ts` (unknown value falls back to read-only) narrows the role at the `/me` and sign-in responses; `Role` flows through `App`, `Dashboard`, `AppShell`, `PageRouter` and `Login`'s `onLogin`; all 16 `PageRouter` casts and the `UsersSection` casts are gone (`git grep "as Role" -- web/src` is empty); `permissions.test.ts` covers the guard. |

## Do when touched (no bulk work)

| ID | Item | When |
|---|---|---|
| BS1 | Split `main.go` (1347 lines) into `routes.go`, `auth.go`, `audit.go`; move code only. | Next `main.go` edit; pure move PR. |
| BS5 | New permission keys hand-written (no `get_r_a_d_i_u_s_status`); one rename of old keys later with a backend+web list. | New keys now; rename later. |
| BS2 | Device-data store as a real package. | When store code is next touched. |
| BS3/BS4 | 13 Go files over 800 lines; `_api.go` shard for `shared_settings`, `wifi_clients`, `ipam`. | Per feature. |
| BS6 | Merge reservation file stems. | Next reservation work. |
| BS7 | Self-noted debt (`handler_helpers`, `fleet_run` C4, `.deadcode-allow`). | With C3/C4/G10. |
| BS10 | `enrollment.go:313` direct audit INSERT -> `insertAuditEvent`. | Next enrollment edit. |
| FS1 | 61 web files over the size rule; `MapPage.tsx` first (UX10). | Per feature. |
| FS2 | Pages fetch own data (Home, Map, Usage, Device, Ipam, Wifi) -> `NetworkStateProvider`/`useApi`. | Known store leftover. |
| FS4/FS5 | State testing trade-off (logic tests + Playwright; no render tests) and 3-rule lint in `docs/development.md`. | Next docs batch. |
| FS7 | `demo.ts` 3092 lines, split by area. | When touched. |
| FS10/PS5 | Small duplications; rename `components/coverage/` and drop `.gitignore` negation. | When touched. |
| PS4 | 24 stale git worktrees on his PC (6 dirty). | His call. |
