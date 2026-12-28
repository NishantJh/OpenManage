import { Callout } from "../ui";
import type { CalibrationCapture } from "../../types";

// What one Capture did, and what to do next. Every outcome ends here with a reason.
export default function CalibrateResult({ result }: { result: CalibrationCapture }) {
  const aps = result.access_points;
  const heard = aps.filter((a) => a.status === "heard"),
    failed = aps.filter((a) => a.status === "failed"),
    blind = aps.filter((a) => a.status === "no_usteer"),
    // Access points that could have heard the phone, had they been in range.
    able = aps.length - blind.filter((a) => !heard.includes(a)).length;
  const two = heard.length >= 2;
  const title = two
    ? "Captured. " + heard.length + " access points heard your phone."
    : heard.length === 1
      ? "Saved for the coverage map only. Only " + heard[0].name + " heard your phone."
      : "Not saved. No access point heard your phone.";
  const retry =
    "In the phone's settings, turn Wi-Fi off and on, wait 10 seconds, then press Capture again.";
  const next = two
    ? "Move to another spot and capture again."
    : aps.length === 0
      ? "No device with Wi-Fi is set up. Add your access points under Devices."
      : aps.length === 1
        ? "Telling rooms apart needs two access points."
        : heard.length === 0
          ? "Check that the phone is on your Wi-Fi with its screen on. " + retry
          : able < 2
            ? "Telling rooms apart needs a second access point that can hear the phone."
            : "Telling rooms apart needs two. " +
              retry +
              " If it stays one, no other access point reaches this spot.";
  return (
    <Callout tone={two ? "ok" : "warn"} title={title}>
      <ul className="fp-cal-aps">
        {aps.map((a) => (
          <li key={a.name}>
            <b>{a.name}</b>
            <span>
              {a.status === "heard"
                ? Math.round(a.dbm ?? 0) + " dBm"
                : a.status === "failed"
                  ? "Could not be read"
                  : a.status === "no_usteer"
                    ? "Sees only its own devices"
                    : "Did not hear it"}
            </span>
          </li>
        ))}
      </ul>
      <p className="fp-cal-next">{next}</p>
      {failed.length > 0 && (
        <p className="fp-cal-next">Check that {failed.map((a) => a.name).join(", ")} is online.</p>
      )}
      {blind.length > 0 && !two && (
        <p className="fp-cal-next">
          <a href="/wifi?tab=roaming">Set up roaming</a> so access points can hear nearby phones.
        </p>
      )}
    </Callout>
  );
}
