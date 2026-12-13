# Task hubs H0 (shell) — build screenshots

Build captures of the H0 shell at 1440 and 390, light and dark, Simple and Expert:
Home (sidebar), Internet, Local network, Security, Health & logs.

The mockup side of the side-by-side compare is pending: the `designs/ui-v3/task-hubs-ia/`
mockups live in the project files, not in this repo. Add the mockup column when they
are available.

Capture: `VITE_DEMO=1 npx vite build`, then Playwright at each size, theme and mode.
