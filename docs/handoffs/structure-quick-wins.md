# Handoff: structure quick wins (4 PRs)

Written 2026-11-18 from the [structure open items](../reviews/structure-open-items-2026-11-18.md). Web only, no device needed. One task per PR, any order. Follow the global rules in [glm-tasks.md](glm-tasks.md) (branch `ext/<function>`, draft PR, `[ext]` title, checks, docs sync, never self-merge). Docs sync here: `plan.md` none; mark the item in the open-items file as DONE with date, in place.

**Status 2026-11-19: all four tasks merged (#694-#697). Nothing left to do; file kept as the record.**

## Q1 App-root error boundary (FS9) (DONE 2026-11-19, #694)
- Add one small component (e.g. `web/src/components/AppBoundary.tsx`) using the same pattern as `WidgetBoundary`; wrap the app in `web/src/App.tsx`.
- Fallback: plain sentence "Something went wrong on this page", Reload button (kit `Button`), no stack trace.
- Done when: a thrown render error in any page shows the fallback, shell stays usable; Vitest or demo check proves it; checks green.

## Q2 Ratchet counts raw input/textarea (FS6) (DONE 2026-11-19, #695)
- `scripts/ui-control-gate.sh`: add `raw_input` (`<input\b`) and `raw_textarea` (`<textarea\b`) to `count`, `now`, `keys`.
- Run `--update`; baseline gets today's numbers (known raw inputs: `Login.tsx`, `Setup.tsx`, `EnrollModal.tsx`, `DeviceTable.tsx`, `DeviceSettings.tsx`, `AdminPasswordPrompt.tsx`, `RadiusSetupSteps.tsx`, `SoftwareSources.tsx`). Do NOT convert them here.
- Done when: gate passes; adding a raw input fails it; `docs/ui.md` rule 0 mentions input/textarea.

## Q3 One `useReservationChange` hook (FS3) (DONE 2026-11-19, #696)
- Flow is preview -> 409 ack-required -> typed ack -> apply, copied in `IpamReservations.tsx:107-148`, `IpamReservationHistory.tsx:77-116`, `IpamPoolSuggest.tsx:26-53`, `DhcpCheck.tsx:124-150`.
- Add `web/src/useReservationChange.ts` (state: preview, ack needed, ack text, busy, error; actions: preview, apply). Convert all four. No behaviour or wording change.
- Done when: the four files lose their copies; Vitest covers the hook's state machine (preview, 409, ack, apply, error); layout guard unchanged.

## Q4 Type `role` once (FS8) (DONE 2026-11-19, #697)
- `web/src/App.tsx:26` and `Login.tsx:32` set `role` as `string`; `PageRouter.tsx` casts `as Role` 16 times.
- Narrow once at the source (guard function `toRole(s): Role` with a safe fallback to the least-privileged role), pass `Role` down, delete all casts in `PageRouter.tsx` and `UsersSection.tsx` where possible.
- Done when: `grep "as Role" web/src` hits only the guard; `tsc -b` clean; tests green.
