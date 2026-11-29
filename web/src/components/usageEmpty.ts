// The Usage page's one empty state. `collecting` means a baseline counter read already exists
// but no hourly row has been written yet, so the next reading (about a minute away) will make
// numbers appear. Keeping the wording here makes the wait testable without rendering the page.
export function usageEmptyTitle(enabled: boolean, collecting: boolean): string {
  if (!enabled)
    return "Usage tracking is off. Turn it on to count bytes per port and per Wi-Fi device.";
  if (collecting) {
    return "Collecting. The first hour appears after the next reading, about a minute from now.";
  }
  return "No readings yet. Waiting for the first device read.";
}
