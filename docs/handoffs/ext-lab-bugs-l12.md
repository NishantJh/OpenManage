# Lab bugs from L12 Wi-Fi link, handoff (2026-12-01)

Source: [lab report](../tests/lab-l12-2026-12-01.md). Rules: [ext-round-12](ext-round-12.md) "Base rules". One PR per slice, branch `ext/<function>`, title `[ext] LMn: ...`, draft, never self-merge. Update docs in place, `plan.md` one line. Local tests on touched packages only. Line numbers from main 2026-12-01: re-check. Code stays behind `wifiLinkUnlocked` (closed).

## Slices
- **LM1 STP set before the mesh apply** (BLOCKER).
  Where: `cmd/openmanage/mesh_sae.go:546-611` stages `stp=1` together with the mesh; `staged_apply.go:299` (`settleSteps.run`) reconnects once at about +5 s.
  Fix: apply STP first as its own staged step (or as a pre-step with its own confirm), wait until `br-lan` is back (SSH + `brctl`/`bridge` shows ports up, up to 60 s), then apply the mesh. If STP is already on, skip. Rollback window for the STP step must cover the 30 s rebuild.
  Done when: fake-device test shows STP step, wait, then mesh step; test where the device drops 30 s after STP does not roll back; lab L12 repeat from stp=0 passes without manual pre-set.
- **LM2 roll back earlier nodes when a later node fails.**
  Where: `mesh_sae.go:471-486` (loop breaks on first non-applied node).
  Fix: on failure, undo each already-applied node (staged undo, reverse order) and report per node `rolled_back`.
  Done when: test with node 2 failing leaves node 1 on its old config and response lists both nodes.
- **LM3 `unplug_ready` after both nodes are up.**
  Where: `mesh_sae.go:480-482`, `:501`, `:645`.
  Fix: after the last node applies, re-probe every node once (peer count > 0, signal ok) and compute `unplug_ready` from that, not from each node's first verify.
  Done when: test with two nodes where node 1 had 0 peers at its own verify returns `unplug_ready: true` once both see a peer.
- **LM4 refresh stores the mesh probe.**
  Where: `devicestate_live.go:66-78` (`ingestMeshUplink` only runs on some paths; `mesh_peers` read at `mesh_sae.go:318`); `link_health` built at `:353`.
  Fix: run the mesh probe in the router/AP refresh and store `mesh_peers`, signal and `mesh_seen` in the typed store bucket ([device-data](../device-data.md)); consumers read the store only.
  Done when: refresh on a fake device with a mesh peer makes `link_health` ok (not unknown); with no mesh stays "No Wi-Fi link has been set up yet."
- **L12-5** is LB5 in [ext-lab-bugs-2026-11-29](ext-lab-bugs-2026-11-29.md); do not duplicate.

## Report
`LMn: PR link, commit hash, what the lab run must check.` Claude reruns L12 later, one lab run at a time; gate flips only after that.
