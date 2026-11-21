import { DatabaseBackup, SlidersHorizontal } from "lucide-react";
import type { Device } from "../types";
import { navigate } from "../nav";
import { Button, Card, DevicePicker, EmptyState } from "./ui";

export default function DevicePickerPage({
  kind,
  devices,
}: {
  kind: "settings" | "backups";
  devices: Device[];
}) {
  const enrolled = devices.filter((d) => d.status !== "unknown");
  const title =
    kind === "settings" ? "Pick a device to see its settings" : "Pick a device to back up";
  const hint =
    kind === "settings"
      ? "Settings live on the device page, next to its health and backups."
      : "Backups live on the device page, next to its health and settings.";
  return (
    <Card
      icon={kind === "settings" ? <SlidersHorizontal size={17} /> : <DatabaseBackup size={17} />}
      tone={kind === "settings" ? "indigo" : "blue"}
      title={title}
      subtitle={hint}
    >
      {enrolled.length === 0 ? (
        <EmptyState
          picture="devices"
          title="No enrolled devices yet."
          action={<Button onClick={() => navigate("/devices")}>Open Devices</Button>}
        />
      ) : (
        <DevicePicker
          devices={enrolled}
          onPick={(id) =>
            navigate(kind === "settings" ? "/settings/" + id : "/devices/" + id + "/backups")
          }
        />
      )}
    </Card>
  );
}
