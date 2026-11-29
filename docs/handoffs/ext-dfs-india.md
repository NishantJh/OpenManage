# India DFS, handoff (2026-11-29)

Owner decision 2026-11-29: **A now, C later.** Build IN1, IN2, IN3 from [dfs-india](../dfs-india.md) (sections 5 and 6). IN4 (patched regdb on the device) is NOT in this handoff: it waits for the rule text check (dfs-india section 8 step 1) and the owner's region pick.

Rules: [ext-dfs](ext-dfs.md) "Hard rules for DFS" and [ext-round-12](ext-round-12.md) "Base rules". Land dark behind `dfsUnlocked`; with it false behaviour is identical to today. One PR each, branch `ext/dfs-india-<function>`, title `[ext] IN1: ...`, draft, never self-merge. Docs updated in place, `plan.md` one line.

## Order
IN3 (independent, fixes the 150 s HTTP drop) and IN1 can run in parallel; IN2 after IN1.

## Slices
- **IN1** read DFS region per phy from `iw reg get` in the existing channel-scan read, fail closed on UNSET/unknown. Spec: dfs-india section 5 IN1.
- **IN2** plain UI message, Simple and Expert, mockup|build in Library `designs/ui-v3/dfs-india/`. Spec: IN2.
- **IN3** DFS apply returns 202 at once, UI polls change status, server finishes on a detached context. Spec: section 6.

## Done when
Each slice's "Done when" in dfs-india.md, plus: gate output with `dfsUnlocked=false` unchanged, local tests on touched packages only.

## Report
`INn: PR link, commit hash, gate output, what the lab run must check.`

Lab: Claude runs it later (one lab run at a time, AX23 only). No device is touched by these slices.
