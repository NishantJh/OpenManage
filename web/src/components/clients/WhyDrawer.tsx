import DeviceDetailDrawer from "./DeviceDetailDrawer";

// Extends the existing client diagnosis drawer with the unified DeviceDetailDrawer (B1)
// so every existing caller (including WifiClients) opens Signal + Why & health without
// duplicating diagnosis logic.
export default function WhyDrawer({
  clientId,
  label,
  type,
  vendor,
  onClose,
}: {
  clientId: string;
  label: string;
  type?: string;
  vendor?: string;
  onClose: () => void;
}) {
  return (
    <DeviceDetailDrawer
      clientId={clientId}
      label={label}
      type={type}
      vendor={vendor}
      initialTab="diagnosis"
      onClose={onClose}
    />
  );
}
