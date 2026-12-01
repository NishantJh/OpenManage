# Handoff: pick a mesh when adding a device (MJ1-MJ3, 2026-12-01)

Written against `main` (62576fa). Ask (Nishant, 2026-12-01): while adding a new device, offer **join an existing mesh** or **start a new mesh**, with **wired** or **wireless** backhaul. Design: [one-button-setup](../one-button-setup.md) section 12 (new). Rules: [ext-launch-neon.md](ext-launch-neon.md) "Extra rules" 1-6, [ext-ob-ui-neon.md](ext-ob-ui-neon.md) "Rules for every slice".

## What "mesh" means here (decided in this handoff; Nishant may change it)
- **Mesh group** = a named set of APs that act as one Wi-Fi network. Two kinds of backhaul:
  - **Wired**: APs joined by cable, one shared Wi-Fi profile, uniform 11r/k/v roaming. No 802.11s. Already built as AP setup ("Next AP: copy the network", design 5) plus the roaming profile (`POST /api/wifi/roaming-profile/preview`, `main.go:458`). Wired is always the first suggestion.
  - **Wireless**: OB6 "Link by Wi-Fi" (802.11s, SAE only), `mesh_sae.go`, gate `wifiLinkUnlocked` (`wifi_link_gate.go:8`).
- **Join** = new device becomes a member of an existing group. **New** = the new device plus one chosen existing AP form a new group (a group needs two members, so with zero other APs "New" is hidden and the card says why).

## Rules
- Dark: new routes and the wizard step sit behind a new const `meshJoinUnlocked` in `wifi_link_gate.go` (same file, no new gate file). Locked = `/api/first-contact/*`, enrol routes and the Add wizard byte-identical to today (golden test + Vitest). Tests run both values. `wifiLinkUnlocked` stays false until the lab (L12, needs `wpad-mesh` on both lab devices, his OK).
- The wizard **never writes Wi-Fi settings itself**. It records the choice, then hands off to the existing flows (AP setup, roaming profile, Link by Wi-Fi), each with its own preview, ticks and rollback.
- Wireless is always **cable first**: the new device is enrolled over a cable (that is how enrol works today), then the Link by Wi-Fi flow runs with the cable still plugged in, then "Unplug the cable now". Never ask to enrol over Wi-Fi.
- Never disconnect clients without the ticked opt-in. SSIDs and passwords never change. Mesh key: sealed path, never shown, never in a plan, audit or log.
- Wireless needs the same full `wpad-mesh-*` on every member (`mesh_wpad_check.go`). If not met, the card shows the existing swap-first step; no apply.
- Mixed groups (some wired members, some wireless) are allowed: the group is one profile; each member has its own backhaul.

## MJ1. Mesh group record and plan (backend, DeepSeek)
- Files: new `mesh_group.go` next to `mesh_sae.go`; routes registered beside `main.go:458`; store bucket per [device-data](../device-data.md).
- Build:
  - Table `mesh_groups(id, name, created_at)` and `mesh_group_members(group_id, device_id, backhaul 'wired'|'wifi', parent_device_id null, added_at)`. Group name default "Home Wi-Fi", editable. Typed rows, read only from the store.
  - First run: derive groups from the store (APs that share a roaming profile or `network_links` rows with evidence kind `mesh`); never write on read.
  - `GET /api/network/mesh-groups` (any signed-in role): groups, members, backhaul, link health from existing `link_health`.
  - `POST /api/network/mesh-groups/plan` (admin, read-only): body `{device_id, mode:"join"|"new", group_id?, partner_device_id?, backhaul:"wired"|"wifi", name?}`. Answer: the ordered hand-off steps (`ap_setup`, `roaming_profile`, `link_by_wifi`) with each step's own preview route, blockers (no second AP for "new", wpad mismatch, 5 GHz too weak, device has no 5 GHz radio and 2.4 GHz fallback too weak), warnings (two or more wireless hops, channel spread undone: design 8.2). No key, no write.
  - `POST /api/network/mesh-groups/commit` (admin): body = plan answer + `{ack}`. Writes only the group rows and an audit event `mesh_group.change`; returns the step list to run. A skipped or failed step leaves the member row `pending`; Home shows "Finish setting up [name]".
- Done when: golden test for locked; table tests: join wired, join wifi, new needs a partner, no second AP hides "new", wpad mismatch blocks wifi, 2.4 GHz fallback line, two-hop warning, no secret in plan/audit; read derives groups without writing; the store guard test (S13 coverage) still passes.

## MJ2. Add wizard step (UI, Neon, after MJ1 and #884 O4)
- Files: `web/src/components/AddApWizard.tsx` (steps array `:79`, `isAp` branches, `radiusStep` `:75`, `FlowShell` props `:229-290`), and `PrepareDevice.tsx` once AE4 (#886 area) lands. Only for access points (`isAp`); routers skip it. Reuse the "Link by Wi-Fi" cards from O4 (`web/src/components/setup/`), do not rebuild them.
- Build, one card per question, after "Where it is plugged in" and before RADIUS:
  1. "Join a mesh?" Choices: **No, just add it** (default), **Join [group name]** (one row per existing group), **Start a new mesh**. Hidden entirely while the gate is off or there is no other AP.
  2. "How is it connected?" **By cable (best)** (default, pre-selected) or **By Wi-Fi**. Wi-Fi shows: "Use a cable if you can. Wi-Fi uses half the speed per hop." When the first-contact result shows a cable is present, the Wi-Fi choice reads "Cable now, Wi-Fi later" and says the unplug step comes after the link is tested.
  3. For "new": "Pick the first access point" (list of existing APs with room names).
  4. Plan card from `mesh-groups/plan`: plain sentence per hand-off step, blockers named, Details holds 802.11s/SAE/channel text. Expert: "More choices" shows the step list.
  5. Done card: "Saved. Next: [step]" opens the existing step flow in the same `FlowShell`. Step count in the header grows by the chosen steps only.
- Secrets: none typed here. No key field, no key shown.
- Mockup first: `designs/ui-v3/add-mesh/` (mockup | build, 1440 + 390, light + dark, Simple + Expert, stress demo with 40-char group names and 8 groups), empty "Differs from mockup" list.
- Done when: Vitest for gate off (wizard unchanged), no other AP (card hidden), join wired, join wifi (cable-first text), new group, blocker display, resume after reload (step from server record), refusal when wpad mismatch; docs below updated in place.

## MJ3. Group view and "Finish setting up" (UI, Neon, after MJ2)
- Where: Wi-Fi page "Mesh" card and Home attention card for a `pending` member. List groups, members, backhaul badge (Cable / Wi-Fi, hops), link health. Actions only open existing flows (Link by Wi-Fi, roaming profile). "Leave this mesh" = Expert only, removes the row, changes nothing on the device, says so.
- Done when: Vitest for list, pending card, leave; mockup | build in `designs/ui-v3/mesh-groups/`.

## Docs to update in place (same PRs)
- one-button-setup.md new section 12 "Mesh choice when adding a device" (this handoff's model, 6 lines) and slice table rows MJ1-MJ3.
- ui.md section 12 list: item "Mesh choice in Add wizard"; ui-redesign.md Add wizard step list.
- device-data.md: `mesh_groups` and `mesh_group_members` rows in the Links domain table; read-only derivation rule.
- api.md: the three routes, marked dark.
- plan.md: one line (done in this PR).

## Order and conflicts
MJ1 (DeepSeek) then MJ2 (Neon) then MJ3. Do not start MJ2 before #884 (O4) and #885-#888 (AE1-AE4) are merged: they edit the same wizard and first-contact files. Check open and merged PRs first. Lab: L12 covers the wireless path; MJ ships dark until then.

## Report
Each slice its own PR, `ext/` branch by function, `[ext]` title, draft, one commit per task, never self-merge.
