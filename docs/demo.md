# Web demo

A no-backend copy of the UI with mock data. It is not published online; run it locally.

- Run locally: `cd web && VITE_DEMO=1 npm run dev`.
- `web/src/demo.ts` replaces `fetch` for `/api/*` with in-memory data. It loads only when built with `VITE_DEMO=1`; the normal build is unchanged.
- Any sign-in works (you are signed in as `demo`). Changes live in memory and reset on reload. Nothing contacts a device.
- Unmocked endpoints return empty data; add handlers to `route()` in `demo.ts` as pages need them.
