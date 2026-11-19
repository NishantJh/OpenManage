---
name: writing-adr-diagrams
description: Write an architecture decision record (ADR) or a Mermaid diagram for OpenManage docs. Use only when asked to record a design decision or draw an architecture, flow or sequence diagram in docs. Not for code work.
---

# ADRs and Mermaid

Original, short skill (format after Michael Nygard's ADR template). No scripts.

## Rules (project rules win)
- Put a decision inside the matching `docs/<topic>.md`, in place, as a short "Decision" block. Create `docs/decisions/NNNN-title.md` only when no topic doc fits.
- Do not rewrite history: a changed decision gets status "Superseded by ..." plus a link; edit the old block in place.
- Short: an ADR is under 25 lines.

## ADR block
- Title + status (Proposed / Accepted / Superseded).
- Context: forces and constraints, 2-4 lines.
- Decision: one sentence, then "because".
- Consequences: good, bad, what we undo later.
- Alternatives rejected: one line each.

## Mermaid
- Fenced ```mermaid block (renders on GitHub). One idea per diagram, 15 nodes max.
- `flowchart LR` for components, `sequenceDiagram` for device/API flows, `stateDiagram-v2` for job states.
- Plain labels, no styling or colors. Update the diagram when the code changes; stale diagrams are removed.
- Never include secrets, real IPs or hostnames.
