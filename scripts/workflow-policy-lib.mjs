// Pure policy checks for GitHub Actions workflow files (.github/workflows/*.yml).
// Keeps pull-request workflows safe if the repository becomes public.

const TRUST_TOKENS = [
  "github.event.pull_request.head.repo.full_name == github.repository",
  "contains(github.event.pull_request.labels.*.name, 'ci-go')",
  "github.event.pull_request.author_association",
];

function stripComment(line) {
  let inSingle = false;
  let inDouble = false;
  for (let i = 0; i < line.length; i += 1) {
    const ch = line[i];
    if (ch === "'" && !inDouble) {
      inSingle = !inSingle;
    } else if (ch === '"' && !inSingle) {
      inDouble = !inDouble;
    } else if (ch === "#" && !inSingle && !inDouble && (i === 0 || /\s/.test(line[i - 1]))) {
      return line.slice(0, i);
    }
  }
  return line;
}

export function isPullRequestWorkflow(content) {
  const lines = content.split(/\r?\n/);
  let inOn = false;
  for (const raw of lines) {
    const line = stripComment(raw);
    if (!line.trim()) continue;
    if (/^on:\s*(.*)$/.test(line)) {
      const rest = line.replace(/^on:\s*/, "").trim();
      if (rest) {
        if (/\bpull_request\b/.test(rest)) return true;
        inOn = false;
      } else {
        inOn = true;
      }
      continue;
    }
    if (inOn) {
      if (/^\S/.test(line)) {
        inOn = false;
        continue;
      }
      if (/^\s+pull_request\b/.test(line)) {
        return true;
      }
    }
  }
  return false;
}

export function checkWorkflowContent(filePath, content) {
  const errors = [];
  const lines = content.split(/\r?\n/);
  const prTriggered = isPullRequestWorkflow(content);

  lines.forEach((raw, idx) => {
    const lineNo = idx + 1;
    const line = stripComment(raw);
    if (!line.trim()) return;

    if (/\bpull_request_target\b/.test(line)) {
      errors.push(`${filePath}:${lineNo}: pull_request_target is forbidden`);
    }

    if (prTriggered) {
      const secretMatches = line.matchAll(/\bsecrets\.([A-Za-z0-9_]+)\b/g);
      for (const m of secretMatches) {
        if (m[1] !== "GITHUB_TOKEN") {
          errors.push(
            `${filePath}:${lineNo}: pull_request workflow must not reference secrets.${m[1]}`,
          );
        }
      }

      if (/^\s*runs-on\s*:/.test(line)) {
        const usesSelfHosted =
          /\bvars\.CI_RUNNER\b/.test(line) ||
          /\bself-hosted\b/.test(line) ||
          /\bopenmanage-ci\b/.test(line);
        if (usesSelfHosted) {
          const missing = TRUST_TOKENS.filter((tok) => !line.includes(tok));
          if (missing.length > 0) {
            errors.push(
              `${filePath}:${lineNo}: self-hosted runs-on in pull_request workflow is missing trust guard (${missing.join(", ")})`,
            );
          }
        }
      }
    }
  });

  return errors;
}
