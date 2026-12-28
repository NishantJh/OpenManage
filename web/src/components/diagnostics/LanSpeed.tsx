import { useState } from "react";
import { Gauge } from "lucide-react";
import type { Device, Role } from "../../types";
import ApSpeedCard from "../apspeed/ApSpeedCard";
import { AP_SPEED_COPY, canRunApSpeed } from "../apspeed/apSpeedHelpers";
import { Card, Select } from "../ui";

// The AP speed test in Diagnostics: the same card, with the first device pickable too.
export default function LanSpeed({
  role,
  devices,
  deviceId,
}: {
  role: Role;
  devices: Device[];
  deviceId: string;
}) {
  const [picked, setPicked] = useState(deviceId);
  if (role !== "admin") return null;
  const sources = devices.filter((d) => canRunApSpeed(role, d, devices));
  const from = sources.find((d) => d.id === picked) ?? sources[0];
  if (!from)
    return (
      <Card
        icon={<Gauge size={16} aria-hidden="true" />}
        tone="violet"
        title={AP_SPEED_COPY.title}
        subtitle={AP_SPEED_COPY.subtitle}
      >
        <p className="empty-line">Add and connect a second online device to run this test.</p>
      </Card>
    );
  return (
    <ApSpeedCard
      key={from.id}
      role={role}
      device={from}
      devices={devices}
      sourcePicker={
        <Select
          label="From"
          value={from.id}
          onChange={setPicked}
          options={sources.map((d) => ({ value: d.id, label: d.name }))}
        />
      }
    />
  );
}
