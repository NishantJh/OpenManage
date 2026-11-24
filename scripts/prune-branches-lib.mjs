// Pure decisions for scripts/prune-branches.mjs, kept separate so they can be
// tested without touching a repository.

export const DEFAULT_RUN_DAYS = 7;

// `--prune-runs` prunes completed runs from the past 7 days by default. Only the
// `--prune-runs=<days>` form carries a value; anything else is a usage error, so
// `--prune-runs 14` can never silently fall back to 7.
export function parseRunDays(args) {
  const flag = args.find((arg) => arg.startsWith("--prune-runs"));
  if (!flag) return null;
  const match = /^--prune-runs(?:=(\d+))?$/.exec(flag);
  if (!match) throw new Error("use --prune-runs or --prune-runs=<days>");
  if (flag === "--prune-runs" && /^\d+$/.test(args[args.indexOf(flag) + 1] ?? "")) {
    throw new Error("use --prune-runs=<days>, not a separate value");
  }
  return match[1] === undefined ? DEFAULT_RUN_DAYS : Number(match[1]);
}

// A remote branch is safe to delete only when its latest merged pull request
// still points at the branch tip, or when it has no commits outside main. Open
// pull requests, base branches of open pull requests, and pull requests closed
// without merging are always kept.
export function classifyRemote({ sha, unique, prs = [], protectedRemote = false }) {
  if (protectedRemote) return { action: "keep", reason: "base of an open pull request" };
  const open = prs.find((pr) => pr.state === "OPEN");
  if (open) return { action: "keep", reason: `open pull request #${open.number}` };
  const merged = prs
    .filter((pr) => pr.mergedAt)
    .sort((a, b) => Date.parse(b.mergedAt) - Date.parse(a.mergedAt))[0];
  if (merged) {
    if (merged.headRefOid && sha !== merged.headRefOid) {
      return { action: "keep", reason: `pushed after pull request #${merged.number} merged` };
    }
    return { action: "delete", reason: `merged pull request #${merged.number}` };
  }
  if (prs.length) return { action: "keep", reason: "pull request closed without merging" };
  return unique === 0
    ? { action: "delete", reason: "matches main" }
    : { action: "keep", reason: "no pull request" };
}

export function classifyLocal({ isMerged, matchesDeletedRemote, isOpenPr }) {
  if (isOpenPr) return { action: "keep", reason: "open pull request" };
  if (isMerged) return { action: "delete", reason: "merged into main" };
  if (matchesDeletedRemote) return { action: "delete", reason: "matches merged remote branch" };
  return { action: "keep", reason: "local-only" };
}

// Run pruning stands alone: it does not depend on a branch being deleted in the
// same pass. Completed runs older than the cutoff go, except runs whose branch
// still has an open pull request.
export function pruneRunIds(runs, cutoffMs, openPrBranches) {
  return runs
    .filter((run) => run.status === "completed" && !openPrBranches.has(run.branch) && Date.parse(run.createdAt) < cutoffMs)
    .map((run) => run.id);
}
