---
name: readme-setup
description: Write or edit README.md or install/setup instructions for OpenManage. Use only when asked to create, review or fix a README or setup guide. Not for code work.
---

# README and setup

Original, short skill. No scripts.

## Rules (project rules win)
- Layout: README -> plan.md -> docs/<topic>.md. README stays short and links out; do not copy plan or topic detail into it.
- Edit in place. Never append at file end.
- Every command must be copy-pasteable and run from a stated directory. Verify commands against the repo (Dockerfile, compose.yaml, .env.example, package.json) before writing them. Never invent flags or env vars.
- Never put real secrets, keys or IPs of the owner's network. Use placeholders.

## README order
1. One-line what it is + status.
2. Quick start (shortest working path, 5 steps max).
3. Configuration: link to `.env.example`, list only required vars.
4. Develop / test: commands from AGENTS.md checks.
5. Docs map + license.

Say "device", not "router". Plain words, short sentences.
