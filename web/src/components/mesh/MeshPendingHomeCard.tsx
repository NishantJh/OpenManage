import { useCallback, useEffect, useState } from "react";
import { navigate } from "../../nav";
import { STATE_REFRESHED_EVENT } from "../../stateRefresh";
import { Button, DeviceArt, GuidedCard, artKind } from "../ui";
import {
  fetchMeshGroups,
  pendingMeshMembers,
  type PendingMeshMember,
} from "./meshGroupViewHelpers";
import type { MeshGroupList } from "./meshGroupTypes";

export function MeshPendingHomeCardView({
  pending,
  onOpenDevice,
  onOpenRoaming,
}: {
  pending: PendingMeshMember[];
  onOpenDevice: (deviceId: string) => void;
  onOpenRoaming: () => void;
}) {
  if (pending.length === 0) return null;

  const first = pending[0];
  const backhaulLabel = (backhaul: "wired" | "wifi") => (backhaul === "wired" ? "Cable" : "Wi-Fi");

  const item =
    pending.length === 1
      ? {
          id: `mesh-pending-${first.group.id}-${first.member.device_id}`,
          title: `Finish setting up ${first.member.device_name}`,
          body: (
            <p>
              {first.member.device_name} was added to <b>{first.group.name}</b> (
              {backhaulLabel(first.member.backhaul)}) and still needs its setup steps.
            </p>
          ),
          primary: {
            label: "Open device setup",
            onClick: () => onOpenDevice(first.member.device_id),
          },
          secondary: {
            label: "Roaming profile",
            onClick: onOpenRoaming,
          },
          art: (
            <DeviceArt
              kind={artKind("access_point")}
              state="attention"
              size={88}
              label={first.member.device_name}
            />
          ),
        }
      : {
          id: "mesh-pending-multi",
          title: `Finish setting up ${pending.length} mesh devices`,
          body: (
            <div className="mesh-pending-multi">
              <p>These devices were added to a mesh group and still need their setup steps.</p>
              <ul className="mesh-pending-list">
                {pending.map((p) => (
                  <li className="mesh-pending-row" key={`${p.group.id}:${p.member.device_id}`}>
                    <div className="mesh-pending-info">
                      <b>Finish setting up {p.member.device_name}</b>
                      <span className="muted">
                        {p.group.name} · {backhaulLabel(p.member.backhaul)}
                      </span>
                    </div>
                    <Button size="sm" onClick={() => onOpenDevice(p.member.device_id)}>
                      Open
                    </Button>
                  </li>
                ))}
              </ul>
            </div>
          ),
          primary: {
            label: `Open ${first.member.device_name}`,
            onClick: () => onOpenDevice(first.member.device_id),
          },
          secondary: {
            label: "Roaming profile",
            onClick: onOpenRoaming,
          },
          art: (
            <DeviceArt
              kind={artKind("access_point")}
              state="attention"
              size={88}
              label="Access point"
            />
          ),
        };

  return (
    <GuidedCard
      warm
      dots="top"
      ariaLabel="Finish setting up mesh"
      label={() => "Mesh setup"}
      items={[item]}
    />
  );
}

export default function MeshPendingHomeCard({
  initialList,
}: {
  initialList?: MeshGroupList | null;
}) {
  const hasInitial = initialList !== undefined;
  const [list, setList] = useState<MeshGroupList | null>(initialList ?? null);

  const load = useCallback(
    async (signal?: AbortSignal) => {
      if (hasInitial) return;
      const next = await fetchMeshGroups(signal);
      if (!signal?.aborted) setList(next);
    },
    [hasInitial],
  );

  useEffect(() => {
    if (hasInitial) return;
    const ac = new AbortController();
    void load(ac.signal);
    const onRefresh = () => void load();
    window.addEventListener(STATE_REFRESHED_EVENT, onRefresh);
    return () => {
      ac.abort();
      window.removeEventListener(STATE_REFRESHED_EVENT, onRefresh);
    };
  }, [hasInitial, load]);

  const pending = pendingMeshMembers(list);
  if (pending.length === 0) return null;

  return (
    <MeshPendingHomeCardView
      pending={pending}
      onOpenDevice={(deviceId) => navigate(`/devices/${encodeURIComponent(deviceId)}`)}
      onOpenRoaming={() => navigate("/wifi?tab=roaming")}
    />
  );
}
