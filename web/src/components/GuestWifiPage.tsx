import { useEffect, useState } from "react";
import { ShieldCheck, Wifi } from "lucide-react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import { isApOnlyMode } from "../networkMode";
import { useOptionalNetworkState } from "../networkState";
import type { Device, GuestWifiGroup, GuestWifiGroups, NetworkState, Role } from "../types";
import GuestWifiQR from "./GuestWifiQR";
import RouterRequiredCard from "./RouterRequiredCard";
import SharedGuestNetwork from "./guest/SharedGuestNetwork";
import SettingsLink from "./SettingsLink";
import { Callout, Button, Card } from "./ui";
import VlanWizard from "./vlan/VlanWizard";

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
  const isAdmin = role === "admin";
  const netCtx = useOptionalNetworkState();
  const apOnly = isApOnlyMode(networkStateProp !== undefined ? networkStateProp : netCtx?.state);
  const [guestVersion, setGuestVersion] = useState(0);
  const [guestGroups, setGuestGroups] = useState<GuestWifiGroup[]>([]);
  const [setupMode, setSetupMode] = useState<"shared" | "vlan">("vlan");
  const [showUpgradeVlan, setShowUpgradeVlan] = useState(false);

  useEffect(() => {
    if (!canWrite) return;
    let active = true;
    void apiJSON<GuestWifiGroups>("/api/guest-wifi", "GET")
      .then((res) => {
        if (active) setGuestGroups((res.groups ?? []).filter((g) => !g.disabled));
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [canWrite, guestVersion]);

  const activeLanGuest = guestGroups.find((g) => g.network === "lan");
  const hasAnyGuest = guestGroups.length > 0;

  return (
    <div>
      {isAdmin && !apOnly && !hasAnyGuest && (
        <section className="audit-section">
          <Card
            icon={<Wifi size={18} />}
            tone="teal"
            title="Create guest Wi-Fi"
            subtitle="Choose whether guests get their own separate network (recommended) or share your home LAN."
          >
            <div className="ui-controls-row">
              <Button
                variant={setupMode === "vlan" ? "primary" : "secondary"}
                icon={<ShieldCheck size={15} />}
                onClick={() => setSetupMode("vlan")}
              >
                Separate guest VLAN (recommended)
              </Button>
              <Button
                variant={setupMode === "shared" ? "primary" : "secondary"}
                icon={<Wifi size={15} />}
                onClick={() => setSetupMode("shared")}
              >
                Shared guest Wi-Fi (same LAN)
              </Button>
            </div>
          </Card>
        </section>
      )}

      {isAdmin && !apOnly && !hasAnyGuest && setupMode === "vlan" ? (
        <section className="audit-section">
          <VlanWizard
            isAdmin={isAdmin}
            initialPreset="guest"
            onComplete={() => setGuestVersion((v) => v + 1)}
          />
        </section>
      ) : (
        <SharedGuestNetwork
          devices={devices}
          role={role}
          onChanged={() => setGuestVersion((v) => v + 1)}
        />
      )}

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
        <Callout tone="info">
          Only administrators and operators can show the guest Wi-Fi QR.
        </Callout>
      )}

      {isAdmin && !apOnly && activeLanGuest && (
        <section className="audit-section">
          {showUpgradeVlan ? (
            <VlanWizard
              isAdmin={isAdmin}
              initialPreset="guest"
              initialMoveSsid={activeLanGuest.ssid}
              onComplete={() => {
                setShowUpgradeVlan(false);
                setGuestVersion((v) => v + 1);
              }}
            />
          ) : (
            <Card
              icon={<ShieldCheck size={18} />}
              title={`Separate "${activeLanGuest.ssid}" onto a guest VLAN`}
              tone="green"
              subtitle={`"${activeLanGuest.ssid}" currently shares your home LAN. Move it onto its own isolated guest VLAN without changing its Wi-Fi name or password.`}
            >
              <div className="ui-controls-row">
                <Button
                  variant="primary"
                  icon={<ShieldCheck size={15} />}
                  onClick={() => setShowUpgradeVlan(true)}
                >
                  Move {activeLanGuest.ssid} to a guest VLAN
                </Button>
                {!simple && (
                  <Button
                    variant="secondary"
                    onClick={() => navigate("/local-network?tab=segments")}
                  >
                    Open all VLAN segments
                  </Button>
                )}
              </div>
            </Card>
          )}
        </section>
      )}

      {isAdmin && (
        <SettingsLink tab="notifications">
          Device alerts and the chat destinations for guest QR codes
        </SettingsLink>
      )}
    </div>
  );
}
