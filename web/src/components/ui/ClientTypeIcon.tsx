import { Box, Cable, Laptop, Plug, Smartphone, Tablet, Tv } from "lucide-react";

// A small, consistent tile for a connected device's guessed type. The type comes from the
// server (a guess from the name, never stored), so renaming a device fixes the icon.
const ICONS = {
  phone: Smartphone,
  tablet: Tablet,
  laptop: Laptop,
  tv: Tv,
  "smart-home": Plug,
  wired: Cable,
  other: Box,
} as const;

export type ClientType = keyof typeof ICONS;

export function ClientTypeIcon({ type, size = 15 }: { type?: string; size?: number }) {
  const key = (type && type in ICONS ? type : "other") as ClientType;
  const Icon = ICONS[key];
  return (
    <span className={`ui-client-type ui-client-type-${key}`} aria-hidden="true">
      <Icon size={size} />
    </span>
  );
}
