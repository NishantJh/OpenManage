import { Router } from "lucide-react";
import type { Device, Role } from "../../types";
import { GuidedCard } from "../ui";
import { DeviceArt } from "../ui/DeviceArt";
import { findRouterCandidate } from "./routerSetupHelpers";

// Dark-gated OB3 guided card for Home (docs/one-button-setup.md section 6).
// Returns null whenever the user is not admin or routerSetupUnlocked is false.
export default function RouterSetupHomeCard({
  role,
  unlocked,
  devices,
  onStart,
}: {
  role: Role;
  unlocked: boolean;
  devices: Device[];
  onStart: (device: Device | null) => void;
}) {
  if (role !== "admin" || !unlocked) return null;
  const candidate = findRouterCandidate(devices);
  const title = candidate ? `Set up ${candidate.name}` : "Set up your main router";
  const body = candidate
    ? "Guide internet type, home address range, Wi-Fi and device password in one safe flow."
    : "Prepare an OpenWrt router with an address plan, check connectivity, and set up internet and Wi-Fi safely.";
  return (
    <GuidedCard
      ariaLabel="Router setup"
      label={() => (
        <>
          <Router size={14} aria-hidden="true" /> Guided router setup
        </>
      )}
      items={[
        {
          id: candidate ? `ob3-${candidate.id}` : "ob3-new",
          title,
          body: <p>{body}</p>,
          primary: {
            label: "Set up this router",
            onClick: () => onStart(candidate),
          },
          art: <DeviceArt kind="router" state="attention" size={88} label={title} />,
        },
      ]}
    />
  );
}
