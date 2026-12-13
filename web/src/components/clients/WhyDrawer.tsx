import DeviceDetailDrawer from "./DeviceDetailDrawer";

// Extends the existing client diagnosis drawer with the unified DeviceDetailDrawer (B1)
// so every existing caller (including WifiClients) opens Signal + Why & health without
// duplicating diagnosis logic.
export default function WhyDrawer({
  clientId,
  label,
  simple = false,
  onClose,
}: {
  clientId: string;
  label: string;
  simple?: boolean;
  onClose: () => void;
}) {
  return (
    <DeviceDetailDrawer
      clientId={clientId}
      label={label}
      simple={simple}
      initialTab="diagnosis"
      onClose={onClose}
    />
  );
}
