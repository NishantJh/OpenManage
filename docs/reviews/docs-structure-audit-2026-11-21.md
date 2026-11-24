# Docs structure audit, 2026-11-21

Part of the [plan](../../plan.md) · [all docs](../../plan.md#docs-map) · [reviews](../reviews.md)

**Status: proposal for review.** A read-only audit of the documentation tree at `main` `b623a0f1`. No fix is applied by this file. Approve the actions in section 7 before any doc changes.

## 1. Summary

The tree has 46 tracked Markdown files under `docs/`, plus the root `README.md`, `plan.md` and `AGENTS.md`. Body-level duplication is not a problem: no two docs share paragraphs. The real issues are mechanical and structural:

1. **13 broken links.** Eleven come from one rename of the three structure reviews, three `../plan.md` links point at `docs/plan.md`, and one anchor is one hyphen short.
2. **The docs map is incomplete.** `device-data.md`, `connections.md` and `ap-only-mode.md` are major topics with no entry, and the process folders (`handoffs/`, `ideas/`, `tests/`, `mockups/`) are not described at all.
3. **UI facts have two owners.** `ui.md` and `ui-redesign.md` both carry per-page status rows, with no stated rule for which one wins.
4. **One generated report dominates the tree.** `reviews/error-strings.md` is 189 KB, 70 % larger than the next file, and is a snapshot table, not a topic doc.
5. **The handoff chain depends on done briefs.** Rounds 5-8 cite the rules in round 4, which cites round 3 and round 1. Those three are finished, so the rules must be consolidated before the briefs can be deleted.
6. **The review index misses one file.** `reviews/ui-mockup-diff-2026-11-21.md` is not listed in `reviews.md`.

Stable references are healthy; see section 6.

## 2. Method and limits

Read-only, on `main` `b623a0f1`:

- file list, size and last commit per file (`git ls-files`, `git log -1`);
- local Markdown link and anchor check with a GitHub-slug approximation (keeps `-` and `_`, drops other punctuation, spaces to hyphens);
- heading-set and long-line comparison across all pairs to find duplication;
- inbound-link count per doc;
- `gh pr list --state all` to judge each handoff's state;
- `plan.md Section N` references in Go, TypeScript and scripts.

Limits: external URLs are not fetched, rendered HTML is not checked, GitHub's exact slug rules can differ on unusual headings, and a doc's "meaning" here comes from its title and last commit, not a full read.

## 3. Inventory

### 3.1 Topic docs (22 files in `docs/`)

| File | KB | Last change | Meaning |
|---|---|---|---|
| `api.md` | 72.5 | 2026-11-21 | every HTTP route |
| `device-data.md` | 43.3 | 2026-11-21 | one device-data store, one update path |
| `development.md` | 29.1 | 2026-11-19 | architecture, CI, test lab |
| `operations.md` | 33.2 | 2026-11-17 | install, backup, HTTPS, monitoring |
| `roadmap.md` | 21.1 | 2026-11-21 | per-pillar detail and test checklists |
| `reviews.md` | 62.6 | 2026-11-19 | index of audits and reviews |
| `firmware.md` | 69.6 | 2026-11-21 | firmware and packages |
| `addresses.md` | 47.6 | 2026-11-15 | IPAM |
| `wifi.md` | 63.1 | 2026-11-20 | Wi-Fi, roaming, channels, floor plan |
| `guest-wifi.md` | 26.4 | 2026-11-21 | guest Wi-Fi |
| `vlans.md` | 40.7 | 2026-11-17 | VLANs |
| `bandwidth.md` | 17.3 | 2026-11-20 | bandwidth and flow tracking |
| `radius.md` | 14.8 | 2026-11-15 | built-in RADIUS |
| `settings.md` | 58.4 | 2026-11-16 | central settings |
| `settings-full.md` | 42.1 | 2026-11-21 | full device settings |
| `guided-care.md` | 73.7 | 2026-11-19 | guided network care |
| `one-button-setup.md` | 40.5 | 2026-11-21 | first AP, next APs, fresh router |
| `offload.md` | 8.6 | 2026-11-20 | NSS, SFE, PPE, flow offload |
| `connections.md` | 21.6 | 2026-11-18 | one store for what is plugged into what |
| `ap-only-mode.md` | 22.5 | 2026-11-17 | non-OpenWrt main router |
| `ui.md` | 96.5 | 2026-11-21 | design system and page composition |
| `ui-redesign.md` | 120.1 | 2026-11-21 | v3 review, slices, build plan |

### 3.2 Reviews (13 files in `docs/reviews/`)

| File | KB | Last change |
|---|---|---|
| `error-strings.md` | 189.1 | 2026-11-18 |
| `store-review-2026-11-16.md` | 31.4 | 2026-11-17 |
| `code-review-2026-11-15.md` | 29.5 | 2026-11-19 |
| `ui-v3-audit-2026-11-17.md` | 26.4 | 2026-11-20 |
| `raw-backend-deep-dive-2026-11-18.md` | 25.0 | 2026-11-18 |
| `raw-frontend-deep-dive-2026-11-18.md` | 24.6 | 2026-11-18 |
| `security-review-2026-11-16.md` | 13.9 | 2026-11-17 |
| `goal-review-2026-11-16.md` | 13.0 | 2026-11-17 |
| `backend-structure-2026-11-18.md` | 11.9 | 2026-11-18 |
| `frontend-structure-2026-11-18.md` | 10.5 | 2026-11-18 |
| `project-structure-2026-11-18.md` | 9.5 | 2026-11-18 |
| `ui-mockup-diff-2026-11-21.md` | 6.6 | 2026-11-21 |
| `structure-open-items-2026-11-18.md` | 3.2 | 2026-11-19 |

### 3.3 Handoffs (7 files in `docs/handoffs/`)

| File | KB | Last change | State (PR evidence) |
|---|---|---|---|
| `ext-map-fixes-round8.md` | 14.1 | 2026-11-21 | active: #744 open, rounds 8 tasks in #747-#751 |
| `ext-lab-fixes-round7.md` | 11.9 | 2026-11-21 | active: #745 and #746 open; #739 merged |
| `ext-ui-mockup-fixes.md` | 6.6 | 2026-11-21 | active: #747-#751 open |
| `ext-ui-round5.md` | 8.2 | 2026-11-21 | active: #740-#742 open |
| `ext-ui-leftovers.md` | 12.8 | 2026-11-21 | tasks done (#727, #729, #730 merged), **still the rules base** |
| `ext-audit-leftovers-map-coverage.md` | 15.5 | 2026-11-19 | done (#715, #719 merged), still cited for rules |
| `glm-tasks.md` | 13.6 | 2026-11-19 | done (#688-#706 merged); deleted 2026-11-24, rules moved to `development.md` |

### 3.4 Other

| File | KB | Last change | Note |
|---|---|---|---|
| `ideas/forum-ideas.md` | 5.5 | 2026-11-21 | raw input |
| `ideas/openuf-ideas.md` | 8.0 | 2026-11-17 | raw input |
| `tests/lab-proof-2026-11-21.md` | 10.7 | 2026-11-21 | lab evidence |
| `mockups/ui-v3/README.md` | 0.4 | 2026-11-18 | mockup note |

## 4. Findings

### 4.1 Duplication and ownership

- **No duplicated body text.** The pairwise comparison found no shared long lines above the threshold. The only heading overlap is among the three structure reviews (shared section names), which is expected.
- **UI facts have two owners.** `ui.md` has "Map", "Device", "Wi-Fi" and "Home" rows; `ui-redesign.md` has UX slice rows for the same pages, each with built status. There is no rule for which file answers "what does the page look like now".
- **`plan.md` and `roadmap.md`** both carry per-pillar done lists. The split is deliberate (summary versus detail), but `plan.md` lines have grown into detail that already lives in `roadmap.md`.
- **`reviews/error-strings.md`** is a generated table of 1,610 `writeError` calls. It is a report snapshot, not a topic doc, and it is 189 KB.

### 4.2 Orphans and docs-map gaps

- `ideas/forum-ideas.md` has no inbound link from any Markdown file.
- `mockups/ui-v3/README.md` has no inbound link; the images are referenced from PR bodies.
- The docs map lists 12 topic docs. It omits `device-data.md`, `connections.md` and `ap-only-mode.md`, and it does not describe `handoffs/`, `ideas/`, `tests/` or `mockups/`.

### 4.3 Broken links (13)

| From | Target | Cause |
|---|---|---|
| `api.md` | `firmware.md#step-6--staged-firmware-rollout` | heading is "Step 6 - staged…", slug needs three hyphens |
| `backend-structure-2026-11-18.md` | `../plan.md` | resolves to `docs/plan.md` |
| `frontend-structure-2026-11-18.md` | `../plan.md` | same |
| `project-structure-2026-11-18.md` | `../plan.md` | same |
| `backend-structure-2026-11-18.md` | `project-structure-review-2026-11-18.md` | file renamed without the word "review" |
| `backend-structure-2026-11-18.md` | `frontend-structure-review-2026-11-18.md` | same |
| `frontend-structure-2026-11-18.md` | `project-structure-review-2026-11-18.md` | same |
| `frontend-structure-2026-11-18.md` | `backend-structure-review-2026-11-18.md` | same |
| `project-structure-2026-11-18.md` | `backend-structure-review-2026-11-18.md` | same |
| `project-structure-2026-11-18.md` | `frontend-structure-review-2026-11-18.md` | same |
| `raw-backend-deep-dive-2026-11-18.md` | `backend-structure-review-2026-11-18.md` | same |
| `raw-frontend-deep-dive-2026-11-18.md` | `frontend-structure-review-2026-11-18.md` | same |
| `code-review-2026-11-15.md` | `docs/reviews/structure-open-items-2026-11-18.md` | path repeated under `docs/reviews/` |

### 4.4 Index drift

`reviews.md` lists every review except `reviews/ui-mockup-diff-2026-11-21.md`.

### 4.5 Handoff lifecycle

The briefs form a dependency chain: round 8 cites rounds 7, 6 and 5; rounds 5-8 cite round 4; round 4 cites round 3 and round 1. Rounds 1, 3 and 4 are finished, but their rule sections are still the base for active rounds. Deleting them now would break the active briefs.

**Consequence:** consolidate the durable rules first, then delete the done briefs. The durable rules are branch naming, one PR per area, draft PRs, never merge, the check list, mockup evidence, and the "never touch" list. Those belong in a lasting doc (`AGENTS.md`'s workflow section or `docs/development.md`), not in a finished task brief.

### 4.6 Stable references

Code comments use plan sections 1, 10, 11, 12, 13, 14, 17 and 18. All eight appear in the stable ID table in `plan.md`, and no code comment cites a retired ID (2, 6, 16). No action needed.

## 5. Proposed target tree

No file moves or renames. The tree stays as it is; the map and link fixes make it usable.

```
README.md                     what it is, install
plan.md                       done / planned / tested summary, docs map, stable IDs
AGENTS.md                     contributor and agent rules
docs/
  <22 feature docs>           one topic each, unchanged
  reviews/                    13 review files plus the index; generated reports labeled
  handoffs/                   active rounds only (4 files now)
  ideas/                      raw input, described in the map
  tests/                      lab evidence
  mockups/                    images and note
```

## 6. Ownership rules to add to the docs map

One short block, no new file:

- A feature doc owns design and as-built behaviour. `api.md` owns request and response shapes; feature docs link to it instead of restating them.
- `ui.md` owns the current design system, page composition and UI rules. `ui-redesign.md` owns the v3 slice history and remaining work, and links to `ui.md` for the present state.
- `plan.md` owns the summary; `roadmap.md` owns per-slice detail and checklists.
- `reviews.md` indexes audits; a review records findings, never product truth.
- `handoffs/` holds task briefs for rounds in flight. A brief is deleted when its round's PRs merge, and its durable rules live in `AGENTS.md` or `development.md`.
- `ideas/` is input, not a decision. `tests/` records lab evidence. `mockups/` holds reference images.

## 7. Proposed actions

Each item is one commit in one docs-only PR. None of these is applied yet.

| # | Action | Files | Risk / rollback |
|---|---|---|---|
| 1 | Fix the 13 links; add `ui-mockup-diff` to `reviews.md` | 8 review files, `api.md`, `reviews.md` | mechanical; revert the commit |
| 2 | Add the three missing topics and the process folders to the docs map, plus the ownership rules | `plan.md` only | text only; no section IDs change |
| 3 | Mark `reviews/error-strings.md` as generated, with the command that rebuilds it | 1 file | text only; keep the data until the owner decides whether to script it |
| 4 | Link `ideas/forum-ideas.md` and `mockups/ui-v3/README.md` from the docs map | `plan.md` or the relevant topic doc | text only |
| 5 | Consolidate the outside-agent rules, then delete the done briefs (rounds 1, 3, 4) and clear the links | `AGENTS.md` or `development.md`, `handoffs/` | gated on rounds 5-8 merging; deleting briefs is recoverable from git |

Not proposed: moving or renaming docs, splitting large docs, deleting the error-string snapshot, renumbering sections. Each needs its own decision.

## 8. Decisions requested

- [ ] Approve action 1 (link and index fixes).
- [ ] Approve action 2 (docs map topics and ownership rules).
- [ ] Approve action 3 (label the generated report).
- [ ] Approve action 4 (link the ideas and mockup notes).
- [ ] Approve action 5, or defer it until rounds 5-8 merge.
- [ ] Confirm where the durable outside-agent rules should live: `AGENTS.md` or `docs/development.md`.
- [ ] Confirm whether `ui.md` is the owner of current page state, with `ui-redesign.md` limited to slice history and remaining work.

## 9. Not checked

- External URLs and rendered HTML.
- Whether each doc still describes the code correctly (this is a structure audit, not a content review).
- The mockup images and the Library `designs/` folders.
- The untracked local file `docs/handoffs/claude-docs-review.md`, whose work merged in #712-#714; it is not in git and can be deleted from the working copy.
