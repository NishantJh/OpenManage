#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import { checkWorkflowContent } from "./workflow-policy-lib.mjs";

const dir = process.argv[2] || path.join(process.cwd(), ".github", "workflows");
const files = fs
  .readdirSync(dir)
  .filter((name) => name.endsWith(".yml") || name.endsWith(".yaml"))
  .sort();

const errors = [];
for (const name of files) {
  const full = path.join(dir, name);
  const rel = path.relative(process.cwd(), full);
  const content = fs.readFileSync(full, "utf8");
  errors.push(...checkWorkflowContent(rel, content));
}

if (errors.length > 0) {
  for (const err of errors) {
    console.error(err);
  }
  process.exit(1);
}

console.log(`workflow-policy: checked ${files.length} workflow(s), 0 violations`);
