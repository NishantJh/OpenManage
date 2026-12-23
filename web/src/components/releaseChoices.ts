import type { FirmwareRelease } from "../types";

export type ReleaseKind = "stable" | "candidate" | "snapshot";

export const releaseKind = (r: FirmwareRelease): ReleaseKind =>
  r.snapshot ? "snapshot" : r.release_candidate ? "candidate" : "stable";

// Compares dotted release numbers ("24.10.2" against "23.05.5"); a non-number part sorts low.
export function compareReleases(a: string, b: string): number {
  const pa = a.split(/[.-]/).map((n) => parseInt(n, 10));
  const pb = b.split(/[.-]/).map((n) => parseInt(n, 10));
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const x = Number.isNaN(pa[i]) || pa[i] === undefined ? -1 : pa[i];
    const y = Number.isNaN(pb[i]) || pb[i] === undefined ? -1 : pb[i];
    if (x !== y) return x < y ? -1 : 1;
  }
  return 0;
}

const groupWords: Record<ReleaseKind, string> = {
  stable: "Release",
  candidate: "Release candidate",
  snapshot: "Snapshot, not final",
};

// One flat list is hard to read: installed release first, then final releases, then release
// candidates, then snapshots, each named by its group.
export function releaseChoices(
  releases: FirmwareRelease[],
  current: string,
): { value: string; label: string }[] {
  const order: ReleaseKind[] = ["stable", "candidate", "snapshot"];
  const rank = (r: FirmwareRelease) => (r.version === current ? -1 : order.indexOf(releaseKind(r)));
  return [...releases]
    .sort((a, b) => rank(a) - rank(b))
    .map((r) => ({
      value: r.version,
      label:
        r.version === current
          ? `${r.version} (installed)`
          : `${groupWords[releaseKind(r)]}: ${r.version}`,
    }));
}

// A plain warning for a choice that is the same release or an older one, or "" when none.
export function releaseWarning(
  releases: FirmwareRelease[],
  version: string,
  current: string,
): string {
  if (!version || !current) return "";
  if (version === current)
    return "This is the release already installed. Updating to it reinstalls the same release.";
  const r = releases.find((x) => x.version === version);
  if (r && releaseKind(r) !== "stable")
    return "This is not a final release. Use it only if you know you need it.";
  // A branch snapshot moves along its branch, so only the plan (which has revision numbers)
  // can say whether a release of that branch is older.
  if (current.endsWith("-SNAPSHOT") && version.startsWith(current.slice(0, -"SNAPSHOT".length)))
    return "";
  if (compareReleases(version, current) < 0)
    return "This is older than the installed release. Going back can lose settings or features.";
  return "";
}
