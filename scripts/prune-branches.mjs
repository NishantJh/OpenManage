// Prunes stale Git branches and old workflow runs.
//
// A remote branch is deleted only when its latest merged pull request still
// points at the branch tip (so nothing was pushed after the merge), or when it
// has no commits outside main. Local branches are deleted only when they are
// merged into main or match such a remote branch. Open pull requests, their base
// branches, `main`, and branches checked out in any worktree are never touched.
//
// Dry-run by default. Backup refs under refs/backup/prune-<stamp>/ are written
// before anything is deleted, so a mistaken deletion can be restored with
// `git push origin refs/backup/prune-<stamp>/<branch>:refs/heads/<branch>`.
// These refs are local; push the namespace if you need them on the remote.
//
// Usage:
//   node scripts/prune-branches.mjs
//   node scripts/prune-branches.mjs --apply
//   node scripts/prune-branches.mjs --apply --prune-runs=14
//
// --prune-runs=N also works on its own: it deletes completed runs older than N
// days, even when no branch is deleted. Runs on branches with open pull requests
// are kept.
import { execFileSync } from "node:child_process";
import { classifyLocal, classifyRemote, parseRunDays, pruneRunIds } from "./prune-branches-lib.mjs";

const args = process.argv.slice(2);
const known = new Set(["--apply", "--prune-runs"]);
const unknown = args.filter(
  (arg) => !known.has(arg) && !/^--prune-runs=\d+$/.test(arg),
);
if (unknown.length) {
  console.error(`Unknown option(s): ${unknown.join(" ")}`);
  process.exit(1);
}
const apply = args.includes("--apply");
let runDays;
try {
  runDays = parseRunDays(args);
} catch (error) {
  console.error(error.message);
  process.exit(1);
}

const BASE = "origin/main";
const MAX_BUFFER = 32 * 1024 * 1024;

function git(...argv) {
  return execFileSync("git", argv, { encoding: "utf8", maxBuffer: MAX_BUFFER }).trim();
}

function gh(...argv) {
  return execFileSync("gh", argv, { encoding: "utf8", maxBuffer: MAX_BUFFER }).trim();
}

function count(from, to) {
  return Number(git("rev-list", "--count", `${from}..${to}`));
}

function isAncestor(ref, of) {
  try {
    execFileSync("git", ["merge-base", "--is-ancestor", ref, of], { stdio: "ignore" });
    return true;
  } catch {
    return false;
  }
}

function loadPullRequests() {
  const rows = gh(
    "pr", "list", "--state", "all", "--limit", "2000",
    "--json", "number,state,headRefName,baseRefName,mergedAt,headRefOid",
    "--jq", '.[] | [.headRefName, .baseRefName, (.number|tostring), .state, (.mergedAt // ""), (.headRefOid // "")] | @tsv',
  ).split("\n").filter(Boolean);
  const byBranch = new Map();
  const openBases = new Set();
  for (const row of rows) {
    const [head, base, number, state, mergedAt, headRefOid] = row.split("\t");
    if (!byBranch.has(head)) byBranch.set(head, []);
    byBranch.get(head).push({ number: Number(number), state, mergedAt, headRefOid });
    if (state === "OPEN" && base) openBases.add(base);
  }
  return { byBranch, openBases };
}

function planBranches(byBranch, openBases) {
  const remote = git("for-each-ref", "--format=%(refname)", "refs/remotes/origin")
    .split("\n").filter(Boolean)
    .map((ref) => ref.replace(/^refs\/remotes\/origin\//, ""))
    .filter((name) => name && name !== "HEAD" && name !== "main");

  const remotePlan = remote.map((name) => {
    const ref = `refs/remotes/origin/${name}`;
    const sha = git("rev-parse", ref);
    const unique = count(BASE, ref);
    const prs = byBranch.get(name) ?? [];
    const decision = classifyRemote({ sha, unique, prs, protectedRemote: openBases.has(name) });
    return { name, sha, unique, prs, ...decision };
  });

  const worktrees = new Set(
    git("worktree", "list", "--porcelain").split("\n")
      .filter((line) => line.startsWith("branch refs/heads/"))
      .map((line) => line.slice("branch refs/heads/".length)),
  );
  const current = git("rev-parse", "--abbrev-ref", "HEAD");
  const protectedLocal = new Set([current, "main", ...worktrees]);

  const localPlan = [];
  for (const name of git("for-each-ref", "--format=%(refname:short)", "refs/heads").split("\n").filter(Boolean)) {
    if (protectedLocal.has(name)) continue;
    const ref = `refs/heads/${name}`;
    const remoteEntry = remotePlan.find((entry) => entry.name === name && entry.action === "delete");
    const decision = classifyLocal({
      isMerged: isAncestor(ref, BASE),
      matchesDeletedRemote: Boolean(remoteEntry) && (remoteEntry.sha === git("rev-parse", ref) || isAncestor(ref, remoteEntry.sha)),
      isOpenPr: (byBranch.get(name) ?? []).some((pr) => pr.state === "OPEN"),
    });
    localPlan.push({ name, sha: git("rev-parse", ref), ...decision });
  }
  return { remotePlan, localPlan };
}

// Loaded before any deletion so a dry run can preview the irreversible part and
// an API failure happens before branches are touched.
function loadRuns() {
  if (runDays === null) return { repo: null, runs: [], cutoffMs: 0 };
  const repo = gh("repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner");
  const runs = [];
  for (let page = 1; page <= 100; page++) {
    const rows = gh(
      "api", `repos/${repo}/actions/runs?per_page=100&page=${page}`,
      "--jq", '.workflow_runs[] | [.id, .head_branch, .status, .created_at] | @tsv',
    );
    if (!rows) break;
    for (const row of rows.split("\n").filter(Boolean)) {
      const [id, branch, status, createdAt] = row.split("\t");
      runs.push({ id, branch, status, createdAt });
    }
  }
  return { repo, runs, cutoffMs: Date.now() - runDays * 86_400_000 };
}

function pruneRuns({ repo, runs, cutoffMs }, openPrBranches) {
  if (runDays === null) return;
  const doomed = pruneRunIds(runs, cutoffMs, openPrBranches);
  if (!apply) {
    console.log(`Would delete ${doomed.length} completed workflow run(s) older than ${runDays} day(s).`);
    return;
  }
  let removed = 0;
  for (const id of doomed) {
    try {
      gh("api", "-X", "DELETE", `repos/${repo}/actions/runs/${id}`);
      removed++;
    } catch {
      console.error(`Failed to delete workflow run ${id}`);
    }
  }
  console.log(`Deleted ${removed}/${doomed.length} workflow runs older than ${runDays} day(s).`);
}

git("fetch", "--prune", "origin");
const runs = loadRuns();
const { byBranch, openBases } = loadPullRequests();
const openPrBranches = new Set(
  [...byBranch].filter(([, prs]) => prs.some((pr) => pr.state === "OPEN")).map(([name]) => name),
);
const { remotePlan, localPlan } = planBranches(byBranch, openBases);
const toDelete = remotePlan.filter((entry) => entry.action === "delete");
const toDeleteLocal = localPlan.filter((entry) => entry.action === "delete");
const keptRemote = remotePlan.filter((entry) => entry.action === "keep");

console.log(`${apply ? "Delete" : "Would delete"} ${toDelete.length} remote and ${toDeleteLocal.length} local branches.`);
for (const entry of toDelete.slice(0, apply ? Infinity : 20)) console.log(`  remote ${entry.name} (${entry.reason})`);
if (!apply && toDelete.length > 20) console.log(`  ... and ${toDelete.length - 20} more`);
for (const entry of toDeleteLocal.slice(0, apply ? Infinity : 20)) console.log(`  local  ${entry.name} (${entry.reason})`);
if (!apply && toDeleteLocal.length > 20) console.log(`  ... and ${toDeleteLocal.length - 20} more`);

const unmerged = keptRemote.filter((entry) => entry.reason === "no pull request" || entry.reason === "pull request closed without merging");
if (unmerged.length) {
  console.log(`\nKept ${unmerged.length} remote branch(es) with unmerged work:`);
  for (const entry of unmerged.slice(0, 20)) console.log(`  ${entry.name} (${entry.reason}, ${entry.unique} unique commit(s))`);
  if (unmerged.length > 20) console.log(`  ... and ${unmerged.length - 20} more`);
}

if (!apply) {
  pruneRuns(runs, openPrBranches);
  console.log("\nDry run: nothing changed. Re-run with --apply to delete.");
  process.exit(0);
}

// Back up every remote tip first. Abort rather than delete without a restore path.
if (toDelete.length) {
  const backupNs = `refs/backup/prune-${new Date().toISOString().replace(/[:.]/g, "-").slice(0, 19)}`;
  for (const entry of toDelete) {
    try {
      git("update-ref", `${backupNs}/${entry.name}`, entry.sha);
    } catch {
      console.error(`Backup failed for ${entry.name}; aborting before any deletion.`);
      process.exit(1);
    }
  }
  console.log(`\nBackup refs: ${backupNs}/ (${toDelete.length})`);
}

// A lease per ref deletes only the commit that was inspected. If a branch moved
// after the fetch, the push is rejected and the branch stays.
const deletedNames = new Set();
for (const entry of toDelete) {
  try {
    git("push", `--force-with-lease=refs/heads/${entry.name}:${entry.sha}`, "origin", `:refs/heads/${entry.name}`);
    deletedNames.add(entry.name);
  } catch {
    console.error(`Skipped remote branch ${entry.name}: it changed after the check.`);
  }
}
let deletedLocal = 0;
for (const entry of toDeleteLocal) {
  try {
    git("branch", "-D", entry.name);
    deletedLocal++;
  } catch {
    console.error(`Failed to delete local branch ${entry.name}`);
  }
}
console.log(`Deleted ${deletedNames.size}/${toDelete.length} remote and ${deletedLocal}/${toDeleteLocal.length} local branches.`);

pruneRuns(runs, openPrBranches);
