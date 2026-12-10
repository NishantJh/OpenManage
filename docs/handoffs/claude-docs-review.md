# Handoff: docs review fixes and done-work cleanup (Claude)

Written 2026-11-19 by GLM 5.3 (OpenCode) from a full documentation review of all 42 markdown files (~190k words), run with the `humanize` and `simple-english` skills: a mechanical scan (AI-vocabulary tiers, em/en dashes, curly quotes, bold-lead-in bullets, hedges) plus full reads of the core docs. Findings were taken at `c19ffa7e` on branch `ext/layout-guard-rules`; `origin/main` is 5 commits ahead (AGENTS.md gained a "Design skills" section; `plan.md`, `docs/ui.md`, `docs/ui-redesign.md` got small edits). So Phase 0 (verify) is mandatory before any edit: line numbers below may have shifted, and one or two findings may have changed shape.

Verdict of the review, so you know what this is: the corpus is clean of AI writing (zero tier-1 vocabulary except literal words like "underscores"), except one section of `docs/ui.md`. The real problems are cross-reference integrity, rules buried in the wrong file, and build-plan detail kept for work that is already merged. This handoff has two phases: fixes, then done-work cleanup. All docs-only.

## Global rules (break one = stop and report)

1. Branch from latest `main` as `docs/<name>`. Never commit to `main`, never force-push, never merge your own PR; Nishant OKs every merge.
2. Docs-only PRs (every changed file under `docs/` or ending `.md`) still run the `validate` check; it must be green on the exact final head before you call a PR ready. Batch small related tasks into one PR where sensible (AGENTS.md rule: every PR costs a CI run); never mix docs and code.
3. Verify before editing (Phase 0). A finding that does not reproduce gets reported, not fixed around. Cite current `file:line` in each PR body, not this file's numbers.
4. Smallest change; edit in place; never append new sections at file end.
5. Do not touch: any Go file, `web/`, migrations, scripts, workflows, `LICENSE`, `AGENTS.md` except where a task names it, `docs/reviews/error-strings.md` (generated), the raw deep-dive transcripts, `README.md` paragraph 2.
6. Prose you write or rewrite contains no em or en dashes and no curly quotes. Use a period, colon, comma, or parentheses. (This is both the repo voice and a review finding.)
7. Nothing here removes a feature or changes a rule. Where a task says "compress", the normative content survives as status plus pointer. Deletions need Nishant's explicit OK in the PR.

## Phase 0: verify (read-only, no PR)

Re-run these checks on latest `main` and record confirmed, shifted, or refuted for each numbered finding:

- V1 (dangling stable-section IDs): `grep -rn "[Pp]lan\.md Section\|[Pp]lan Section\|[Pp]illar [0-9]*, Section" --include="*.md" .` should still find ~27 hits across AGENTS.md and 10 docs (api, addresses, bandwidth, firmware, guest-wifi, guided-care, radius, settings, vlans, wifi). `grep -rn "Section [0-9]" --include="*.go" cmd/openmanage` (my run truncated at 25 hits; expect more) confirms Go comments cite plan.md Sections 1, 3, 11, 12, 14, 17 and the "Section 3 workflow". `plan.md` has only sections 1-5 plus a docs map, so every one of those resolves to missing or wrong content, while AGENTS.md line ~87 declares the numbers stable and `docs/roadmap.md` line ~5 says code comments use them.
- V2 (ui.md "Design principles", roughly lines 16-129): the only AI-pattern cluster in the repo. Count em dashes and curly quotes in the section (all 30 curly quotes in the file live there). Check the specific lines quoted in T2 still read the same.
- V3 (S0 burial): `docs/reviews.md` holds "### S0. Build-in rules" and "### S0-HOWTO" (around lines 879 and 925, inside the dated UI review), while `docs/ui.md` line ~134 and `docs/guided-care.md` section 0.3 point to them as the canonical build standard.
- V4 (plan.md giant bullets): three "Planned, not built" bullets (UI redesign v3, unified network state, code cleanup) each exceed 2000 characters in one line, carrying audit-level detail that duplicates `docs/ui-redesign.md`, the store review, and the code-review file. Violates AGENTS.md ("Keep detail in the topic docs, not in plan.md").
- V5 (stale currency claim): `docs/ui.md` line ~7 says the v3 plan "is in ui-redesign.md (not built)", but `plan.md` says UX0-UX3 are built and ui.md itself contains v3 kit, foundation and shell sections.
- V6 (dead self-names): `docs/guided-care.md` calls itself "updateplan-build.md" and "updateplan.md" (link text and the precedence rule near its top and build-guide header; around lines 20-21 and 620-623) and cites "project file reviews/pillar11-audit-2026-11-12.md", which is not in the repo.
- V7 (bandwidth status): `docs/bandwidth.md` line ~16 says "B2 and B3 remain", but `docs/roadmap.md` Done lists B2a, B2b, B2c as built. Check the code (`GET /api/usage/devices` handler) and decide which is true.
- V8 (merged slices kept as instructions): `docs/roadmap.md` 6b says UI review slices S1-S16a are all merged; their step-by-step instructions still sit in `docs/reviews.md`.
- V9 (handoff completion state): check `docs/handoffs/structure-quick-wins.md` (Q1-Q4), `glm-tasks.md` (H1-H11; #683-#685 were assigned elsewhere), `deepseek-easy-tasks.md` against merged PRs. Note: branch `ext/layout-guard-rules` (the H11 guard work) is still checked out locally and unmerged; coordinate before touching anything near it.

Report the V1-V9 results (terse) before opening PRs, or attach the report to the first PR body. Refuted findings are dropped, not adapted.

## Phase 1: fixes from the review

### T1. plan.md: restore the stable-section contract, compress the three giant bullets

- Add a small "## Stable section IDs" table after the docs map: one row per old ID, target doc and anchor. Recover the mapping from `docs/roadmap.md` Done list parentheses: 1 device management, 5 firmware, 8 and 12 Wi-Fi and floor plan, 10 VLANs, 11 IPAM, 13 bandwidth, 9 and 14 central settings, 15 guest Wi-Fi, 17 guided care, 18 unified network state. Also map: 3 (safe-change workflow) to the plan.md principles bullet that describes it (preview, diff, backup, 60 s rollback, read-back, confirm, audit) and `docs/settings.md`; 4 (key rotation) to the roadmap Planned device-management entry; 7 (RADIUS first-device test) to `docs/radius.md`. Verify each target before writing it; if a target is genuinely ambiguous, mark the row "retired" rather than guessing. State in the table: old IDs stay valid for existing references, including code comments; new writing links the topic doc directly.
- Compress the three 2000+ character bullets (V4) to status plus pointer. For the code cleanup bullet keep the remaining-work facts (C4 steps 2-3, the auto-channel preview background-run note) and link the review file for the done list.
- One PR, `plan.md` only (plus this handoff's own status mark, C5, if you batch).
- Done when: every old ID in the V1 greps resolves through the map; no plan.md bullet exceeds about 600 characters; `git diff` shows nothing else.

### T2. docs/ui.md: rewrite "Design principles" in the repo voice; fix the stale v3 line

- The section is pasted guidance, not repo prose. Patterns to remove, with current examples to check against V2: em dashes ("Every element, label, icon, button, heading, should tell the user" style; "leading to repeated clicks, frustration, and errors"); negative parallelisms ("Accessibility isn't an afterthought; it's a fundamental design requirement"; "built into the process, not layered on afterward"; "you're not removing features, you're organizing them"); aphorisms ("Consistent interfaces are predictable interfaces"; "Control creates confidence"; "predictability wins"); rule-of-three lists used for rhythm; the Title Case heading "Closure - Sequences Should Have Clear Endpoints"; curly quotes.
- Constraints: all 14 principles stay, by their current names and numbering, with their normative content intact; add no new facts; keep the section findable as "the 14 principles" because AGENTS.md and docs elsewhere cite "docs/ui.md (14 principles, development rules, element checklist)". Target voice: the same file's "Development rules" section, terse and imperative, one principle per short block, a concrete do and a concrete don't where useful. Aim for a third to half the current length.
- Fix line ~7: the v3 plan is partially built (UX0-UX3 per plan.md); say that in one line.
- One PR, ui.md only. Do not touch Development rules, Element checklist, Design system, or anything under "Working on the UI" (that is T3's scope).
- Done when: the section has zero em/en dashes and zero curly quotes (`grep -P "[\x{2014}\x{2013}\x{201C}\x{201D}\x{2018}\x{2019}"` on the file returns nothing outside quoted UI copy in the examples, which you may also normalize), all 14 principles present, and the AGENTS.md citation still reads true.

### T3. Move the UI build standard out of the dated review

- Move "S0. Build-in rules" and "S0-HOWTO" from `docs/reviews.md` into `docs/ui.md` under "Working on the UI", lightly edited to read as current rules (drop "apply to every slice above" framing; keep every rule).
- Leave a two-line tombstone at the old location: built standard moved to docs/ui.md, date. Update the pointers in ui.md line ~134 and guided-care.md section 0.3.
- One PR, two files.
- Done when: `grep -rn "S0-HOWTO\|reviews.md#.*S0" --include="*.md" .` shows only the tombstone; the standard text is in ui.md and unchanged in substance.

### T4. guided-care.md: self-names and external artifacts

- Replace every "updateplan-build.md" / "updateplan.md" self-reference with "this file" (the precedence rule should read "if this file's build guide and design sections disagree, the build guide wins for build steps...").
- Label out-of-repo artifacts explicitly: "reviews/pillar11-audit-2026-11-12.md (owner's project library, not in this repo)" and the same for any "project Library" or `designs/` reference.
- One PR, one file. Done when: `grep -n "updateplan" docs/guided-care.md` is empty and every external path is labeled.

### T5. api.md: one route delimiter

- Route entries mix an em dash and a bare hyphen as the separator between route and description (compare the "Health and sessions" block with the "Devices and inventory" block). Pick one convention (a colon reads best) and apply it to every entry; touch nothing else. The en-dash numeric ranges (1-100, 12-72) are correct and stay.
- One PR, one file. Done when: `grep -cP "\x{2014}" docs/api.md` is 0 (or constant-by-convention if you keep ranges' en dashes, which are U+2013 and separate) and the diff is delimiters only.

### T6. development.md: normative modals

- The "Device-operation model" prose (roughly lines 45-74) uses advisory modals where the doc means invariants: "The system should use one reusable operation engine", "The workflow should expose a preview/diff", "Audit events should be durable", "whenever feasible" twice. Line by line: invariant becomes "must", genuinely advisory stays. The security-invariants list below is already correct; do not restyle anything else.
- One PR, one file. Done when: the diff is a handful of words.

## Phase 2: done-work cleanup

Default action is compress to status plus pointer, edited in place. Offer deletions in the PR description for Nishant to approve; never delete silently.

### C1. guided-care.md: built workstreams

- Its own Section 10 status table says G1 (attention feed) and G8 (simple mode) are built. Their Section 5 specs (SQL, API design, file lists) are pre-implementation plans; the built behavior is already documented in `docs/api.md` (`/api/attention`, `/api/preferences/ui`) and roadmap 11.
- Compress the G1 and G8 spec blocks to a few as-built lines each with pointers; keep the full spec for G2-G9, which are not started.
- Fix the stale conditional in the build guide per-PR checklist: "ui-control-gate.sh (once PR #443 is merged...)" states a gate that is already in PR validation (development.md); write it as fact or drop the parenthetical.
- Compress Section 9 open decisions that its own note marks answered (2, 3, 4); keep every open one.
- Done when: the file's length drops by the G1/G8 spec bulk, the status table still matches reality, and nothing needed for G2-G9 is lost.

### C2. plan.md and reviews.md done-list sediment

- The code cleanup bullet: fold into T1's compression (A1 through W3 done; remaining work kept; pointer to `docs/reviews/code-review-2026-11-15.md`).
- `docs/reviews.md` "UI review against docs/ui.md (2026-11-13)": S1-S16a are all merged (roadmap 6b, V8). Add a status line at the top of that section: all slices merged, kept as the record of what changed. Do not delete the slice bodies unless Nishant says so in the PR.
- Done when: a reader of reviews.md can tell, before scrolling, which sections are closed.

### C3. bandwidth.md: status line vs roadmap

- Resolve V7. If B2a-B2c are built: fix the status line, compress the B2 build-plan handoff section (six-PR instructions) to as-built pointers, keep B3 planning. If the doc is right and roadmap is wrong: fix roadmap instead and say so in the PR.
- Done when: the two files agree and the remaining work is obvious.

### C4. handoffs: completion marks

- From V9: mark each completed task DONE with date, in place, in the three handoff files. Fully completed handoffs: propose deletion in the PR description (owner decides). Leave open tasks alone. Do not touch anything belonging to the open `ext/layout-guard-rules` work.
- Done when: each handoff's state is readable from its first lines.

### C5. this file

- Mark Tn and Cn items DONE with dates as their PRs merge, in place. If a finding was refuted in Phase 0, note that too, so the review's claims stay auditable.

### C6. wifi.md "Update:" layering (optional, owner OK first, own PR)

- For features whose "### Update:" sections say implemented (roaming advisor R5, room stays R4, room calibration R6), fold each Update into its feature's main section as one as-built paragraph. Largest rewrite here; do it last and only if Nishant wants it.

## Do-not-fix list (review false positives; changing these makes the docs worse)

- `docs/api.md` en-dash numeric ranges (1-100, 12-72): correct typography.
- `docs/guided-care.md` S-M / M-L effort ranges and SQL `--` comments: correct.
- `docs/reviews/raw-*-deep-dive-2026-11-18.md`: agent transcripts kept as records; leave.
- `docs/reviews/error-strings.md`: generated table; leave.
- `README.md` paragraph 2 (lowercase "openwrt", a sentence missing its subject): human writing, not AI slop; owner's call only, not a task here.
- `plan.md` bold-lead-in bullets: functional summary form, not a style tell.
- `docs/development.md` lab and runner instructions: already exemplary procedural writing; only T6's modals are in scope.

## Report format

Per task: `Tn/Cn: PR link, Phase 0 verdict for its findings (confirmed/shifted/refuted with current lines), validate check green on final head, what was left out.` Anything you could not verify: say so plainly; do not smooth over gaps. Nishant merges.
