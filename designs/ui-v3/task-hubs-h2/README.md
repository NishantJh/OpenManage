# Task hubs H2 (Internet) — build screenshots

Build captures of the Internet hub at 1440 and 390, light and dark, Simple and Expert:
Connection, Dual WAN, Speed & smart queue, Dynamic DNS, IPv6.

The mockup side of the side-by-side compare is pending: the `designs/ui-v3/task-hubs-ia/`
mockups live in the project files, not in this repo. Add the mockup column when they
are available.

Capture: `VITE_DEMO=1 npx vite build`, then Playwright at each size, theme and mode.
