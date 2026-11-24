# Tasks for an outside agent, round 11: settings shell L6 and L7 (2026-11-24)

Rules, report format and PR hygiene: [ext-settings-engine-l3-l5.md](ext-settings-engine-l3-l5.md) header, plus [ext-ui-leftovers.md](ext-ui-leftovers.md) "Rules for this round". UI PRs need real before | after (or mockup | build) side-by-sides at 1440 and 390, light and dark, Simple and Expert, saved to `/mnt/project-files/designs/ui-v3/round11/<task>/` or your temp folder with a "Differs from mockup" list in the PR body (empty list is fine).

Start only after L3 (#793) is merged to `main` (L7 uses its section ops). L4 (`managementImpact`) is done by Claude and not required for L6 or L7; do not build L4, L8, L9 or L10 in this round.

Spec: [settings-full.md](../settings-full.md) section 7 rows L6 and L7, section 4 (UX), section 5.1 (write pipeline). Docs in place, same PR: settings-full.md, [ui.md](../ui.md), [ui-redesign.md](../ui-redesign.md), [device-data.md](../device-data.md), `plan.md` one line.

Hard rules: no client disconnect without opt-in ack; existing SSIDs and passwords untouched; RADIUS off; DFS refused; no hardcoded IPs or SSIDs; no GPL, no CDN; plain words in Simple (no UCI names).

## PR A. L6: one basket for every settings write. Branch `ext/settings-basket`

- Where: `web/src/components/DeviceSettings.tsx` (split into `web/src/settings/`), `ChangeSettingPanel.tsx`, `ConfigModal.tsx`, the single-change route in `cmd/openmanage/config_changes.go`.
- Fix: hostname goes through the batch like every other field; remove `ChangeSettingPanel.tsx`, `ConfigModal.tsx` and the old single-change route. One shared basket, review drawer and apply progress in all modes. A stale config (409) keeps the user's draft and offers reload. Background refresh never wipes unsaved basket edits. Apply shows live steps (Backup, Sent, Waiting, Reachable, Kept); rollback shows the exact reason; the result card has Undo.
- Tests: Vitest for the basket (stale 409 keeps draft, refresh keeps edits); Go test that the removed route is gone and hostname batch works.
- Done when: two edits on different sub-pages go in one batch in the demo; no import of the removed files.

## PR B. L7: generic section form and list. Branch `ext/settings-section-form`

- Where: `web/src/settings/` (`SectionForm`, `SectionList`), `/api/config-schema` consumers.
- Fix: a catalog section renders with zero custom TSX. Per-row syntax and `Depends` rules enforced in the browser, re-validated by the server. `Ref` dropdowns come from stored sections. Add drawer, Delete in the basket, Up/Down reorder via L3 real ids. Advanced left list (System, Network, Services, Expert) and a top search that matches the plain label or the UCI name; Expert shows technical key badges. Tables owned elsewhere (Addresses, Wi-Fi Networks, VLANs) link out, never duplicated.
- Tests: Vitest for Depends, Ref, add, reorder, search; demo data for the sections used.
- Done when: a firewall rule can be added, reordered and saved in the demo with no custom component; search finds it by label and by UCI name.

## Report

Per PR: commits, test output, screenshots path, "Differs from design/mockup" list. Ask in the PR, not the chat.
