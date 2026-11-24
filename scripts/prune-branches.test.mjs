import assert from "node:assert/strict";
import test from "node:test";
import { classifyLocal, classifyRemote, parseRunDays, pruneRunIds } from "./prune-branches-lib.mjs";

const merged = (number, headRefOid, mergedAt = "2026-11-20T10:00:00Z") => ({
  number, state: "MERGED", headRefOid, mergedAt,
});

test("parseRunDays accepts only explicit day counts", () => {
  assert.equal(parseRunDays([]), null);
  assert.equal(parseRunDays(["--apply"]), null);
  assert.equal(parseRunDays(["--prune-runs"]), 7);
  assert.equal(parseRunDays(["--prune-runs=14"]), 14);
  assert.equal(parseRunDays(["--prune-runs=0"]), 0);
  assert.throws(() => parseRunDays(["--prune-runs="]), /--prune-runs/);
  assert.throws(() => parseRunDays(["--prune-runs=abc"]), /--prune-runs/);
  assert.throws(() => parseRunDays(["--prune-runs", "14"]), /--prune-runs=<days>/);
  assert.throws(() => parseRunDays(["--prune-runsfoo"]), /--prune-runs/);
});

test("classifyRemote deletes a branch whose merged pull request still points at it", () => {
  assert.deepEqual(
    classifyRemote({ sha: "abc", unique: 2, prs: [merged(1, "abc")] }),
    { action: "delete", reason: "merged pull request #1" },
  );
});

test("classifyRemote keeps a branch pushed after the merge", () => {
  const decision = classifyRemote({ sha: "moved", unique: 3, prs: [merged(1, "abc")] });
  assert.equal(decision.action, "keep");
  assert.match(decision.reason, /pushed after pull request #1/);
});

test("classifyRemote keeps open pull requests even when an older one merged", () => {
  const decision = classifyRemote({
    sha: "abc",
    unique: 1,
    prs: [merged(1, "abc"), { number: 2, state: "OPEN", headRefOid: "abc", mergedAt: "" }],
  });
  assert.equal(decision.action, "keep");
  assert.match(decision.reason, /open pull request #2/);
});

test("classifyRemote keeps a branch reused by a closed, unmerged pull request", () => {
  const decision = classifyRemote({
    sha: "new-tip",
    unique: 1,
    prs: [merged(1, "old-tip"), { number: 2, state: "CLOSED", headRefOid: "new-tip", mergedAt: "" }],
  });
  assert.equal(decision.action, "keep");
  assert.match(decision.reason, /pushed after pull request #1/);
});

test("classifyRemote keeps closed pull requests and unknown work", () => {
  assert.equal(
    classifyRemote({ sha: "abc", unique: 1, prs: [{ number: 3, state: "CLOSED", mergedAt: "", headRefOid: "abc" }] }).action,
    "keep",
  );
  assert.equal(classifyRemote({ sha: "abc", unique: 4, prs: [] }).action, "keep");
});

test("classifyRemote deletes only branches with no commits outside main", () => {
  assert.deepEqual(classifyRemote({ sha: "abc", unique: 0, prs: [] }), { action: "delete", reason: "matches main" });
});

test("classifyRemote protects bases of open pull requests", () => {
  const decision = classifyRemote({ sha: "abc", unique: 0, prs: [], protectedRemote: true });
  assert.equal(decision.action, "keep");
  assert.match(decision.reason, /base of an open pull request/);
});

test("classifyLocal never deletes an open pull request branch", () => {
  assert.deepEqual(
    classifyLocal({ isMerged: true, matchesDeletedRemote: true, isOpenPr: true }),
    { action: "keep", reason: "open pull request" },
  );
});

test("classifyLocal deletes merged branches and local copies of deleted remotes", () => {
  assert.equal(classifyLocal({ isMerged: true, matchesDeletedRemote: false, isOpenPr: false }).action, "delete");
  assert.equal(classifyLocal({ isMerged: false, matchesDeletedRemote: true, isOpenPr: false }).action, "delete");
  assert.equal(classifyLocal({ isMerged: false, matchesDeletedRemote: false, isOpenPr: false }).action, "keep");
});

test("pruneRunIds selects old completed runs without needing a branch deletion", () => {
  const cutoff = Date.parse("2026-11-10T00:00:00Z");
  const runs = [
    { id: 1, branch: "old", status: "completed", createdAt: "2026-11-03T10:00:00Z" },
    { id: 2, branch: "recent", status: "completed", createdAt: "2026-11-20T10:00:00Z" },
    { id: 3, branch: "open-pr", status: "completed", createdAt: "2026-11-03T10:00:00Z" },
    { id: 4, branch: "running", status: "in_progress", createdAt: "2026-11-03T10:00:00Z" },
  ];
  assert.deepEqual(pruneRunIds(runs, cutoff, new Set(["open-pr"])), [1]);
});

test("pruneRunIds keeps every open pull request branch", () => {
  const cutoff = Date.parse("2026-11-10T00:00:00Z");
  const runs = [
    { id: 1, branch: "a", status: "completed", createdAt: "2026-11-01T00:00:00Z" },
    { id: 2, branch: "b", status: "completed", createdAt: "2026-11-01T00:00:00Z" },
  ];
  assert.deepEqual(pruneRunIds(runs, cutoff, new Set(["a", "b"])), []);
});
