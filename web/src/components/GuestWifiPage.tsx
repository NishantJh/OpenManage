import type { Device, Role } from "../types";
import GuestWifiQR from "./GuestWifiQR";
import SharedGuestNetwork from "./guest/SharedGuestNetwork";
import SettingsLink from "./SettingsLink";

export default function GuestWifiPage({ devices, role }: { devices: Device[]; role: Role }) {
  const canWrite = role === "admin" || role === "operator";
  return (
    <div>
      <SharedGuestNetwork devices={devices} role={role} />
      {canWrite ? (
        <section className="audit-section">
          <GuestWifiQR devices={devices} role={role} />
        </section>
      ) : (
        <div className="notice">Only administrators and operators can show the guest Wi-Fi QR.</div>
      )}
      {role === "admin" && (
        <SettingsLink tab="notifications">
          Device alerts and the chat destinations for guest QR codes
        </SettingsLink>
      )}
    </div>
  );
}
