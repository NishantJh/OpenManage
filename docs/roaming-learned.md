# Learned roaming settings (R8)

Advice only. `GET /api/wifi/roaming-learned` (admin, operator) reads the hourly signal summaries and roaming history that the advisor (R5) uses, over the last 30 days. It contacts no device, writes nothing and adds no table (no migration).

- **Collecting data:** no suggestion until there are at least 3 days of signal history, 10 roams and 3 devices that roamed. The panel shows the progress.
- **Suggestion:** once ready, if there are back-and-forth roams or client-hours stuck on a weak access point, it suggests the R1 roaming profile (802.11r/k/v) for each network (personal security, 2 or more access points) that has no applied profile. Evidence is shown. Applying goes through the Roaming profile panel: preview, one confirmation, backup, undo.
- **Before/after:** for the newest applied, not undone, profile run per network: trouble per day (back-and-forth roams plus stuck client-hours) in the 7 days before versus since. A verdict (better, worse, similar, at 20 %) needs 3 days of history after the change. Signal history is not stored per network, so the figures cover all networks.
- **Not included:** usteer thresholds and transmit power (no managed write path yet).

Not yet checked against real APs (Saturday AX23 validation).
