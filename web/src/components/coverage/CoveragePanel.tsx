import type { CoverageRoom } from "../../types";
import { Button, StatusPill, fullTime } from "../ui";

const tone: Record<CoverageRoom["verdict"], "ok" | "info" | "warn" | "bad" | "mute"> = {
  good: "ok",
  fair: "info",
  weak: "warn",
  none: "bad",
  unknown: "mute",
  uncalibrated: "mute",
};
const label: Record<CoverageRoom["verdict"], string> = {
  good: "Good",
  fair: "Fair",
  weak: "Weak",
  none: "None",
  unknown: "Unknown",
  uncalibrated: "Not calibrated",
};

export default function CoveragePanel({
  room,
  onClose,
  onCalibrate,
  onZoom,
}: {
  room: CoverageRoom;
  onClose: () => void;
  onCalibrate: () => void;
  onZoom: () => void;
}) {
  return (
    <aside className="fp-card fp-side fp-coverage-panel" aria-label={room.name + " coverage"}>
      <div className="fp-side-head">
        <div>
          <h3>{room.name}</h3>
          <small>Coverage estimate</small>
        </div>
        <Button size="sm" variant="ghost" onClick={onClose} ariaLabel="Close coverage details">
          Close
        </Button>
      </div>
      <StatusPill tone={tone[room.verdict]}>{label[room.verdict]}</StatusPill>
      {room.verdict === "uncalibrated" ? (
        <p className="muted">This room has no calibration samples yet.</p>
      ) : (
        <p className="muted">
          Based on {room.samples} sample{room.samples === 1 ? "" : "s"}
          {room.last_sample ? `, last ${fullTime(room.last_sample)}` : ""}
          {room.stale ? ". The newest sample is over 30 days old." : "."}
        </p>
      )}
      {room.aps.length === 0 ? (
        <p className="muted">No access points known.</p>
      ) : (
        <ul className="fp-cov-aps" aria-label="Signal by access point">
          {room.aps.map((ap) => (
            <li key={ap.device_id}>
              <span className="fp-cov-ap-name">
                <b>{ap.name}</b>
                {room.best?.device_id === ap.device_id && <span className="fp-cov-best">best</span>}
              </span>
              <span className="fp-cov-ap-dbm">
                {ap.median_dbm === null ? "Unknown" : `${ap.median_dbm} dBm`}
              </span>
              <small>
                {ap.samples} sample{ap.samples === 1 ? "" : "s"}
              </small>
            </li>
          ))}
        </ul>
      )}
      <div className="fp-cov-actions">
        <Button variant="secondary" onClick={onZoom}>
          Zoom to room
        </Button>
        {room.verdict === "uncalibrated" && (
          <Button variant="primary" onClick={onCalibrate}>
            Calibrate this room
          </Button>
        )}
      </div>
      <small className="muted">
        Estimate from calibration samples. It is not a measured heat map.
      </small>
    </aside>
  );
}
