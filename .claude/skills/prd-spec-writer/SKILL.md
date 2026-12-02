---
name: prd-spec-writer
description: Write or edit a product requirements doc (PRD) or feature spec for OpenManage. Use only when asked to draft, review or update a PRD, spec or design doc. Not for code work.
---

# PRD / spec writer

Original, short skill. No scripts.

## Rules (project rules win)
- Update the existing topic doc in place (`docs/<topic>.md`). Never append a new section at file end, never add a new file if one fits. Plan items go in `plan.md` as one line; detail in the topic doc.
- Also update `docs/dev/ui-redesign.md` and `docs/dev/device-data.md` when the change touches UI or stored facts (see AGENTS.md).
- Plain words. Short. No boilerplate sections that have nothing to say; skip them.

## Shape (use only the parts that apply)
1. Problem: who hurts, how, in two sentences.
2. Goal and non-goals: bullet list, measurable where possible.
3. User flow: numbered steps, newbie path first, expert path after.
4. Requirements: numbered, each testable ("must", one behavior each).
5. Safety: what it writes to a device, undo, opt-in, audit.
6. Open questions: list with owner. Decisions go in the doc once answered.
7. Done when: checks to run, lab/device proof needed.

Check wording: no "should be fast"; give a number or drop it.
