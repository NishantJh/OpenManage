import { useState } from "react";
import { QrCode } from "lucide-react";
import type { Device, Role } from "../types";
import GuestWifiQR from "./GuestWifiQR";
import ShareGuestFlow from "./guest/ShareGuestFlow";
import { Button } from "./ui";
import SettingsLink from "./SettingsLink";

export default function GuestWifiPage({ devices, role }: { devices: Device[]; role: Role }) {
  const canWrite = role === "admin" || role === "operator";
  const [share, setShare] = useState(false);
  return (
    <div>
      {canWrite ? (
        <section className="audit-section">
          <div className="section-head">
            <div>
              <h2>Guest Wi-Fi QR</h2>
              <p>
                Show a code visitors can scan to join your guest Wi-Fi. This only reads the saved
                configuration.
              </p>
            </div>
            <Button variant="primary" icon={<QrCode size={15} />} onClick={() => setShare(true)}>
              Share guest Wi-Fi
            </Button>
          </div>
          {share && <ShareGuestFlow role={role} onClose={() => setShare(false)} />}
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
