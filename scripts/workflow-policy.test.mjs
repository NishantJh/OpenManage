import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { checkWorkflowContent, isPullRequestWorkflow } from "./workflow-policy-lib.mjs";

const TRUSTED_RUNS_ON =
  "${{ (github.event_name != 'pull_request' || (github.event.pull_request.head.repo.full_name == github.repository && contains(github.event.pull_request.labels.*.name, 'ci-go') && contains(fromJSON('[\"OWNER\",\"MEMBER\",\"COLLABORATOR\"]'), github.event.pull_request.author_association))) && (vars.CI_RUNNER || 'ubuntu-latest') || 'ubuntu-latest' }}";

test("isPullRequestWorkflow detects block and inline pull_request triggers", () => {
  assert.equal(isPullRequestWorkflow("on:\n  pull_request:\n    types: [opened]\n"), true);
  assert.equal(isPullRequestWorkflow("on: [push, pull_request]\n"), true);
  assert.equal(isPullRequestWorkflow("on:\n  push:\n    branches: [main]\n"), false);
  assert.equal(isPullRequestWorkflow("# pull_request\non:\n  push:\n    branches: [main]\n"), false);
});

test("rejects pull_request_target in any workflow", () => {
  const yml = `name: Bad
on:
  pull_request_target:
jobs:
  build:
    runs-on: ubuntu-latest
`;
  const errs = checkWorkflowContent("bad.yml", yml);
  assert.equal(errs.length, 1);
  assert.match(errs[0], /pull_request_target/);
});

test("rejects non-GITHUB_TOKEN secrets in pull_request workflows", () => {
  const yml = `name: Leak
on:
  pull_request:
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: echo ok
        env:
          API_KEY: \${{ secrets.DEPLOY_TOKEN }}
          OK: \${{ secrets.GITHUB_TOKEN }}
`;
  const errs = checkWorkflowContent("leak.yml", yml);
  assert.equal(errs.length, 1);
  assert.match(errs[0], /secrets\.DEPLOY_TOKEN/);
});

test("rejects unguarded vars.CI_RUNNER and self-hosted labels in pull_request workflows", () => {
  const yml = `name: Unguarded
on:
  pull_request:
jobs:
  a:
    runs-on: \${{ vars.CI_RUNNER || 'ubuntu-latest' }}
  b:
    runs-on: [self-hosted, Linux, X64, openmanage-ci]
`;
  const errs = checkWorkflowContent("unguarded.yml", yml);
  assert.equal(errs.length, 2);
  assert.match(errs[0], /missing trust guard/);
  assert.match(errs[1], /missing trust guard/);
});

test("accepts trust-gated runs-on in pull_request workflows and unguarded CI_RUNNER in main-only workflows", () => {
  const prYml = `name: Good PR
on:
  pull_request:
jobs:
  scope:
    runs-on: ubuntu-latest
  validate:
    runs-on: ${TRUSTED_RUNS_ON}
`;
  assert.deepEqual(checkWorkflowContent("good-pr.yml", prYml), []);

  const mainYml = `name: Good Main
on:
  push:
    branches: [main]
jobs:
  build:
    runs-on: \${{ vars.CI_RUNNER || 'ubuntu-latest' }}
`;
  assert.deepEqual(checkWorkflowContent("good-main.yml", mainYml), []);
});

test("repository workflows pass workflow-policy", () => {
  const dir = path.join(process.cwd(), ".github", "workflows");
  const files = fs.readdirSync(dir).filter((f) => f.endsWith(".yml") || f.endsWith(".yaml"));
  assert.ok(files.length > 0);
  for (const f of files) {
    const content = fs.readFileSync(path.join(dir, f), "utf8");
    assert.deepEqual(checkWorkflowContent(f, content), []);
  }
});
