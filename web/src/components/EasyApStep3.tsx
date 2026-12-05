import type { FirstContactPlan } from "../types";
import {
  FIND_TIMEOUT_SEC,
  FIND_TIPS_AFTER_SEC,
  formatElapsed,
  type DisconnectPlan,
} from "./firstContactHelpers";
import { Button, Callout, CopyBlock } from "./ui";

export default function EasyApStep3({
  plan,
  disconnect,
  elapsedSec,
  findBusy,
  findDone = false,
  lastScanned,
  error,
  onBack,
  onCheckNow,
  onRetrySearch,
  onFallbackManual,
  scannedSubnet = "",
}: {
  plan: FirstContactPlan;
  disconnect: DisconnectPlan;
  elapsedSec: number;
  findBusy: boolean;
  findDone?: boolean;
  lastScanned: number | null;
  error: string;
  onBack: () => void;
  onCheckNow: () => void;
  onRetrySearch: () => void;
  onFallbackManual: () => void;
  scannedSubnet?: string;
}) {
  const timedOut = elapsedSec >= FIND_TIMEOUT_SEC;
  const stoppedEarly = findDone && !timedOut;
  const searching = !timedOut && !stoppedEarly;
  const showTips = elapsedSec >= FIND_TIPS_AFTER_SEC || timedOut || stoppedEarly;

  return (
    <>
      <h3 className="easy-step-title">Plug the new device into a LAN port of your router</h3>

      <Callout tone="info" title="Use a LAN port, not the Internet/WAN port">
        Unplug the cable from this PC and plug the new device into{" "}
        <b>a LAN port (not the Internet/WAN port)</b> on your router.
        {!disconnect.skipDisconnectStep &&
          " Reconnect this PC to your home network so OpenManage can find it."}
      </Callout>

      {searching && (
        <div className="easy-searching">
          <progress aria-label="Looking for the new device" className="easy-spinner" />
          <div className="easy-searching-text">
            <b>Looking for it</b>
            <span className="muted">
              Checking every 5 seconds · Elapsed {formatElapsed(elapsedSec)}
              {lastScanned !== null ? ` · ${lastScanned} checked` : ""}
            </span>
          </div>
          <span className="sr-only" role="status" aria-live="polite">
            Looking for the new device
          </span>
        </div>
      )}

      {stoppedEarly && (
        <Callout tone="warn" title="Nothing found yet">
          <p>
            {lastScanned !== null
              ? `Checked ${lastScanned} addresses on your network and no new OpenWrt device answered.`
              : "Finished scanning your network and no new OpenWrt device answered."}{" "}
            {scannedSubnet ? `The range searched was ${scannedSubnet}. ` : ""}
            Check the cable and tips below, try searching again, or search a different network
            range.
          </p>
        </Callout>
      )}

      {timedOut && (
        <Callout tone="warn" title="Did not find it after 5 minutes">
          <p>
            OpenManage paused automatic searching
            {scannedSubnet ? ` (range searched: ${scannedSubnet})` : ""}. Check the cable and tips
            below, try searching again, or search a different network range.
          </p>
        </Callout>
      )}

      {showTips && (
        <div className="easy-tips">
          <Callout tone="info" title="Helpful tips">
            <ul>
              <li>
                Plug into a <b>LAN port</b> on the router and the new device —{" "}
                <b>not the Internet/WAN port</b>.
              </li>
              <li>Wait two minutes for the new device to finish restarting and get an address.</li>
              <li>
                OpenManage searches from the computer it runs on, so the new device must be on a
                network that computer can reach. If it is on a different range, search that range.
              </li>
            </ul>
          </Callout>
          {plan.undo_command && (
            <div className="easy-undo">
              <p className="muted">
                Prepared a device that was never added? Cable it to this PC only and run this undo
                line to restore its factory network settings:
              </p>
              <CopyBlock tabs={[{ key: "undo", label: "Undo line", text: plan.undo_command }]} />
            </div>
          )}
        </div>
      )}

      {error && <Callout tone="warn">{error}</Callout>}

      <div className="modal-actions">
        <Button onClick={onBack}>Back</Button>
        {searching ? (
          <Button variant="secondary" busy={findBusy} onClick={onCheckNow}>
            Check now
          </Button>
        ) : (
          <>
            <Button variant="secondary" busy={findBusy} onClick={onRetrySearch}>
              {timedOut ? "Try again" : "Check again"}
            </Button>
            <Button variant="primary" onClick={onFallbackManual}>
              Search another network range
            </Button>
          </>
        )}
      </div>
    </>
  );
}
