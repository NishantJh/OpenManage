# UI launch polish review (2026-12-02)

Part of the plan · all docs

Opus review of the final UI gallery, all pages and dialogs at 1440 light and dark and 390. Fixed by PR #928. Rules that came out of it are in [ui](../ui.md) and the UI v3 plan. Mockup: `docs/mockups/ui-v3/html/launch-polish.html`.

Summary of what was fixed (no open items):

- **One dropdown arrow:** a round chevron chip on the right that turns when open (`Chevron` kit part, `Disclosure`). Raw `<details>` use the same chip. Selects get a square chip. Owner's pick A.
- **Card headers on phones:** action stays top right; only search takes a full row.
- **Tab rows** scroll sideways on phones.
- **Link actions** are primary-coloured by default. Names in tables keep plain link tone.
- **Cards, not bare sections:** Addresses Overview, Usage tables, Guest Wi-Fi sections flattened to one card.
- **Page rhythm:** one page gap (20 px, 16 px on phones). Children have no margins of their own.
- **Optional cards** ("decide later": Wi-Fi fleet settings, mesh link, Watchcat, HTTPS certificate, IGMP snooping, shared Wi-Fi, AP speed test, Customize Home) fold by default and keep their state.
- **Sidebar:** quiet footer rows for collapse and pin. Support unboxed.
- Smaller label, alignment and layout fixes on Wi-Fi, Map, VLAN plan, device health dialog, settings time zone and Connections switch rows.

Checked, no change: add-AP wizard width at 1440 (looked narrow only in the scaled gallery). Device Settings tab keeps the compact header on purpose.
