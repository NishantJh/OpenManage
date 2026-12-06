import { useState } from "react";
import { isApOnlyMode } from "../networkMode";
import { useOptionalNetworkState } from "../networkState";
import type { Device, NetworkState, Role } from "../types";
import GuestWifiQR from "./GuestWifiQR";
import RouterRequiredCard from "./RouterRequiredCard";
import GuestVlanCheck from "./guest/GuestVlanCheck";
import SharedGuestNetwork from "./guest/SharedGuestNetwork";
import SettingsLink from "./SettingsLink";

export default function GuestWifiPage({
  devices,
  role,
  simple = true,
  onAddRouter,
  networkState: networkStateProp,
}: {
  devices: Device[];
  role: Role;
  simple?: boolean;
  onAddRouter?: () => void;
  networkState?: NetworkState | null;
}) {
  const canWrite = role === "admin" || role === "operator";
  const netCtx = useOptionalNetworkState();
  const apOnly = isApOnlyMode(networkStateProp !== undefined ? networkStateProp : netCtx?.state);
  const [guestVersion, setGuestVersion] = useState(0);
  return (
    <div>
      <SharedGuestNetwork
        devices={devices}
        role={role}
        onChanged={() => setGuestVersion((v) => v + 1)}
      />
      {apOnly && (
        <RouterRequiredCard
          action="preview_guest_wizard"
          role={role}
          simple={simple}
          primaryVariant="secondary"
          onAddRouter={onAddRouter}
        />
      )}
      {canWrite ? (
        <section className="audit-section">
          <GuestWifiQR devices={devices} role={role} refreshKey={guestVersion} />
        </section>
      ) : (
        <div className="notice">Only administrators and operators can show the guest Wi-Fi QR.</div>
      )}
      {role === "admin" && !apOnly && (
        <section className="audit-section">
          <GuestVlanCheck />
        </section>
      )}
      {role === "admin" && (
        <SettingsLink tab="notifications">
          Device alerts and the chat destinations for guest QR codes
        </SettingsLink>
      )}
    </div>
  );
}
