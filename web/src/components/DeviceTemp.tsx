import type { Device } from "../types";
import { tempWarnC } from "./deviceHealth";

// The temperature as the device lists show it: rounded, red at the warning point, and nothing
// when the list carries no reading (no sensor, offline or not read recently).
export default function DeviceTemp({
  device,
}: {
  device: Pick<Device, "temperature_c" | "temperature_limit_c">;
}) {
  const t = device.temperature_c;
  if (t === undefined || !Number.isFinite(t)) return null;
  const hot = Math.round(t) >= tempWarnC(device.temperature_limit_c);
  return (
    <span className={"ui-device-temp num" + (hot ? " is-hot" : "")} title="Temperature">
      {Math.round(t)} °C
    </span>
  );
}
