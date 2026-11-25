# W5 duplicate CSS: decided handoff (Neon, launch round 2)

Decision: **option (c)**. Merge only selectors with no cascade risk. Keep the layering. Leave base, shell and theme-layer rules alone. Why: `theme.css` is the intended later-loaded visual layer (`docs/development.md`); a blind merge changes pages outside the five checked. Duplicates cost nothing at runtime, so the win is small and the risk is not. Gate is measured, not eyeballed. (a) rejected: too wide for no user gain. (b) rejected: leaves an easy safe subset undone.

Branch `ext/css-dedupe`. Draft PR, title `[ext] W5: merge duplicate CSS selectors with no cascade risk`. Never self-merge. Before start: check open + last-5-days merged PRs touching `web/src/*.css` or `scripts/ui-*`; stop if one is open.

## T1. List (read-only, 1 commit)
`web/src/theme.css` vs `web/src/styles.css`: 36 selector names appear in both (not 65; fix the number in docs). Script `scripts/ui-css-dupes.mjs` prints each name, both file:line, and whether declarations conflict. Class: SAFE = every property in the earlier copy is overridden or identical in the later copy, same media query, same specificity, and no other rule between them touches the selector. RISK = everything else.
Done when: script runs, output pasted in PR body, SAFE/RISK counts stated.

## T2. Merge SAFE only (1 commit)
Fold the SAFE earlier copy into the later copy (cascade result unchanged), delete the dead earlier block. Never touch: `*`, `body`, `a`, `h1`-`h3`, `table`, `td`, `summary`, `label`, `textarea`, `warning`, `error`, `notice`, `topbar`, `sidebar`, `mobile-nav`, or anything RISK. List every kept RISK name in PR body with a one-line why.
Done when: computed styles identical (below).

## T3. Pixel gate
Use the existing deterministic harness (fixed clock, paused motion). Routes: all routes the layout guard covers, not only the five. 1440 and 390, light and dark, Simple and Expert, `?stress`. Before = main, after = branch. Gate: zero differing pixels. Any diff: revert that selector to RISK. Also compare `getComputedStyle` of every element on Home, Devices, Wi-Fi, Map, Settings (script dumps JSON, diff must be empty).
Done when: gate output in PR body; screenshots in Library `designs/ui-v3/css-dedupe/` (mockup|build rule: the "mockup" is main; "Differs" list empty).

## T4. Dead-CSS tool fix (1 commit)
`scripts/ui-dead-css.mjs` does not scan `theme.css` or `settings.css`, and flags `m-press`, `m-lift`, `m-shimmer`, which `docs/ui.md` documents as the motion kit. Add `scripts/ui-dead-css.allow` (those three + reason), make the script skip names in it, add `theme.css` and `settings.css` to `cssFiles`. Remove from main's dead list only after `grep -rn` confirms no use. Do not delete documented motion classes.
Done when: `node scripts/ui-dead-css.mjs` exits clean (dead list empty or allow-listed).

## T5. Baseline
Layout guard reports 4 baseline findings that no longer occur: drop those four lines from `scripts/ui-layout-baseline.txt`. Done when: guard passes with the smaller baseline.

## Docs (same PR, in place)
`docs/ui-redesign.md` and `docs/ui.md`: CSS layering note (styles.css base, theme.css later visual layer, kept duplicates are intentional); fix "65" to the real SAFE/RISK numbers. `docs/device-data.md`: no change, say so. `docs/handoffs/ext-round-12.md` G4: mark decided (c), done. `plan.md`: one line.

## Gates before marking ready
`npm run format`, lint, `npm test`, `npm run build`; `VITE_DEMO=1 npx vite build --outDir /tmp/d` then `node scripts/ui-layout-guard.mjs --serve /tmp/d /tmp/lg`; `bash scripts/ui-control-gate.sh`. Ask queue thread "Merge open external agent PRs" for the ci-go slot. Label ci-go before ready.

## Report
Branch, PR, commit hashes, SAFE/RISK counts, kept-RISK list, pixel-gate result, dead-css output, baseline lines removed.
