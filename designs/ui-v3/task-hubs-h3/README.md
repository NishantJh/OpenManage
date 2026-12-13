# Task hubs H3 (Local network) — build screenshots

Build captures of the Local network hub at 1440 and 390, light and dark, Simple and Expert:
Addresses, Reservations, DHCP and DNS, Segments.

The mockup side of the side-by-side compare is pending: the `designs/ui-v3/task-hubs-ia/`
mockups live in the project files, not in this repo. Add the mockup column when they
are available.

Capture: `VITE_DEMO=1 npx vite build`, then Playwright at each size, theme and mode.
