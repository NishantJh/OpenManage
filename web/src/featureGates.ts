import { useEffect, useState } from "react";
import { apiJSON } from "./api";

export type FeatureGates = {
  vlan2: boolean;
  ap_only: boolean;
  guest_bot_create: boolean;
  led_status: boolean;
  geo_block: boolean;
};

// Compile-time gates from the server. A feature still in lab testing shows "Not available".
export function useFeatureGates(): FeatureGates | null {
  const [gates, setGates] = useState<FeatureGates | null>(null);
  useEffect(() => {
    apiJSON<FeatureGates>("/api/feature-gates", "GET", undefined, "Could not check features")
      .then(setGates)
      .catch(() =>
        setGates({
          vlan2: false,
          ap_only: false,
          guest_bot_create: false,
          led_status: false,
          geo_block: false,
        }),
      );
  }, []);
  return gates;
}

export const notAvailableReason = (what: string) =>
  `${what} is still being tested on real hardware. It turns on in a later release.`;
