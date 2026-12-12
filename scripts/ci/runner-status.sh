#!/bin/sh
# Show self-hosted runner state from GitHub (needs a token with repo admin; the cloud proxy blocks it).
# Run on the PC/VM: scripts/ci/runner-status.sh [owner/repo]
repo="${1:-NishantJh/OpenManage}"
gh api "repos/$repo/actions/runners" --jq '.runners[]|"\(.name)\t\(.status)\tbusy=\(.busy)"'
# From anywhere: queued runs with no runner picking them up mean runners are offline.
gh api "repos/$repo/actions/runs?status=queued&per_page=5" --jq '.workflow_runs[]|"queued: \(.name) \(.created_at)"'
