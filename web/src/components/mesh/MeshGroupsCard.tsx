import { useCallback, useEffect, useState } from "react";
import { Network } from "lucide-react";
import { apiFetch } from "../../api";
import { navigate } from "../../nav";
import { STATE_REFRESHED_EVENT } from "../../stateRefresh";
import type { FloorPlan, Role } from "../../types";
import { Button, Callout, Card, Disclosure, EmptyState, StatusPill, useConfirm } from "../ui";
import {
  backhaulBadgeText,
  deleteMeshGroup,
  fetchMeshGroups,
  leaveMeshMember,
  linkHealthPill,
  linkHealthSummaryText,
  memberTechnicalDetail,
  removeMemberFromGroups,
  roomNamesFromFloorPlan,
} from "./meshGroupViewHelpers";
import type { MeshGroupList, MeshGroupMemberView, MeshGroupView } from "./meshGroupTypes";

export function MeshGroupsCardView({
  list,
  roomNames = {},
  simple = true,
  role = "admin",
  leaveError = "",
  busyKey = "",
  onOpenDevice,
  onOpenRoaming,
  onRequestLeave,
  onRequestDelete,
}: {
  list: MeshGroupList | null;
  roomNames?: Record<string, string>;
  simple?: boolean;
  role?: Role;
  leaveError?: string;
  busyKey?: string;
  onOpenDevice: (deviceId: string) => void;
  onOpenRoaming: () => void;
  onRequestLeave?: (group: MeshGroupView, member: MeshGroupMemberView) => void;
  onRequestDelete?: (group: MeshGroupView) => void;
}) {
  if (!list) return null;

  const canDelete = role === "admin" && Boolean(onRequestDelete);
  const canLeave = !simple && role === "admin" && Boolean(onRequestLeave);

  return (
    <Card
      className="mesh-groups-card"
      icon={<Network size={16} />}
      tone="indigo"
      title="Mesh"
      subtitle="Access points that share one Wi-Fi network."
    >
      {leaveError && <Callout tone="info" title={leaveError} />}
      {list.groups.length === 0 ? (
        <EmptyState
          icon={<Network size={20} />}
          tone="indigo"
          title={
            list.can_start_new
              ? "No mesh groups yet. Add an access point to start or join a mesh."
              : "Mesh needs at least two access points managed by OpenManage. Add another access point to use it."
          }
        />
      ) : (
        <div className="mesh-groups-list">
          {list.groups.map((group) => {
            const groupHealth = linkHealthPill(group.link_health);
            const hasWifiOrRaw = group.members.some(
              (m) => m.backhaul === "wifi" || m.link_health?.signal_dbm !== undefined,
            );
            const groupSummary = linkHealthSummaryText(group.link_health);
            const detailLines = group.members
              .map((m) => ({ m, text: memberTechnicalDetail(m) }))
              .filter((item) => item.text !== "");

            return (
              <div className="mesh-group-box" key={group.id}>
                <div className="mesh-group-head">
                  <div className="mesh-group-ident">
                    <div className="mesh-group-name-row">
                      <span className="mesh-group-name">{group.name}</span>
                      {!simple && (
                        <StatusPill tone="mute" dot={false}>
                          {group.derived ? "Derived" : "Saved"}
                        </StatusPill>
                      )}
                      <StatusPill tone={groupHealth.tone}>{groupHealth.label}</StatusPill>
                    </div>
                    <span className="mesh-group-sub">
                      {group.members.length} access point{group.members.length === 1 ? "" : "s"}
                    </span>
                  </div>
                  <div className="mesh-group-head-actions">
                    <Button size="sm" onClick={onOpenRoaming}>
                      Roaming profile
                    </Button>
                    {canDelete && !group.derived && (
                      <Button
                        size="sm"
                        variant="ghost"
                        busy={busyKey === group.id}
                        disabled={busyKey !== ""}
                        onClick={() => onRequestDelete?.(group)}
                      >
                        Delete group
                      </Button>
                    )}
                  </div>
                </div>

                <ul className="mesh-member-list">
                  {group.members.map((member) => {
                    const memberHealth = linkHealthPill(member.link_health, member);
                    const room = roomNames[member.device_id];
                    const rowKey = `${group.id}:${member.device_id}`;
                    const rawParts: string[] = [];
                    if (!simple && member.link_health?.signal_dbm !== undefined) {
                      rawParts.push(`${member.link_health.signal_dbm} dBm`);
                    }
                    if (!simple && member.link_health?.peers !== undefined) {
                      rawParts.push(
                        `${member.link_health.peers} peer${member.link_health.peers === 1 ? "" : "s"}`,
                      );
                    }

                    return (
                      <li className="mesh-member-row" key={member.device_id}>
                        <div className="mesh-member-main">
                          <div className="mesh-member-title">
                            <b title={member.device_name}>{member.device_name}</b>
                            {room && <span className="mesh-member-room">{room}</span>}
                            {member.status === "pending" && (
                              <StatusPill tone="warn">Pending</StatusPill>
                            )}
                          </div>
                          <div className="mesh-member-meta">
                            <StatusPill
                              tone={member.backhaul === "wired" ? "mute" : "info"}
                              dot={false}
                            >
                              {backhaulBadgeText(member, group.members)}
                            </StatusPill>
                            <StatusPill tone={memberHealth.tone}>{memberHealth.label}</StatusPill>
                            {rawParts.length > 0 && (
                              <span className="mesh-member-raw">{rawParts.join(" · ")}</span>
                            )}
                          </div>
                        </div>
                        <div className="mesh-member-actions">
                          <Button size="sm" onClick={() => onOpenDevice(member.device_id)}>
                            Link by Wi-Fi
                          </Button>
                          {canLeave && (
                            <Button
                              size="sm"
                              variant="ghost"
                              busy={busyKey === rowKey}
                              disabled={busyKey !== ""}
                              onClick={() => onRequestLeave?.(group, member)}
                            >
                              Leave this mesh
                            </Button>
                          )}
                        </div>
                      </li>
                    );
                  })}
                </ul>

                {hasWifiOrRaw && (
                  <Disclosure title="Details">
                    <div className="mesh-details-list">
                      {detailLines.map(({ m, text }) => (
                        <div key={m.device_id}>
                          <b>{m.device_name}:</b> {text}
                        </div>
                      ))}
                      {detailLines.length === 0 && (
                        <div>
                          {groupSummary || "Uses 802.11s with WPA3 SAE for wireless links."}
                        </div>
                      )}
                    </div>
                  </Disclosure>
                )}
              </div>
            );
          })}
        </div>
      )}
    </Card>
  );
}

export default function MeshGroupsCard({
  simple = true,
  role = "admin",
  initialList,
  initialRoomNames,
  onOpenRoaming,
}: {
  simple?: boolean;
  role?: Role;
  initialList?: MeshGroupList | null;
  initialRoomNames?: Record<string, string>;
  onOpenRoaming?: () => void;
}) {
  const hasInitial = initialList !== undefined;
  const [list, setList] = useState<MeshGroupList | null>(initialList ?? null);
  const [roomNames, setRoomNames] = useState<Record<string, string>>(initialRoomNames ?? {});
  const [leaveError, setLeaveError] = useState("");
  const [busyKey, setBusyKey] = useState("");
  const { confirm, dialog } = useConfirm();

  const load = useCallback(
    async (signal?: AbortSignal) => {
      if (hasInitial) return;
      const [nextList, floorRes] = await Promise.all([
        fetchMeshGroups(signal),
        apiFetch("/api/floor-plan", "GET", undefined, { signal }).catch(() => null),
      ]);
      if (signal?.aborted) return;
      setList(nextList);
      if (floorRes && floorRes.ok) {
        try {
          const plan = (await floorRes.json()) as FloorPlan;
          if (!signal?.aborted) setRoomNames(roomNamesFromFloorPlan(plan));
        } catch {
          /* room labels are optional */
        }
      }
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

  async function handleRequestLeave(group: MeshGroupView, member: MeshGroupMemberView) {
    const ok = await confirm({
      title: "Leave this mesh?",
      body: `Removes ${member.device_name} from the mesh group list only. Nothing changes on the device.`,
      confirmLabel: "Leave this mesh",
    });
    if (!ok) return;
    const key = `${group.id}:${member.device_id}`;
    setBusyKey(key);
    setLeaveError("");
    try {
      const res = await leaveMeshMember(group.id, member.device_id);
      if (res.ok) {
        setList((prev) =>
          prev
            ? { ...prev, groups: removeMemberFromGroups(prev.groups, group.id, member.device_id) }
            : prev,
        );
      } else {
        setLeaveError(res.error);
      }
    } finally {
      setBusyKey("");
    }
  }

  async function handleRequestDelete(group: MeshGroupView) {
    const ok = await confirm({
      title: "Delete this mesh group?",
      body: `Removes "${group.name}" from the mesh group list only. Nothing changes on any device.`,
      confirmLabel: "Delete group",
    });
    if (!ok) return;
    setBusyKey(group.id);
    setLeaveError("");
    try {
      const res = await deleteMeshGroup(group.id);
      if (res.ok) {
        setList((prev) =>
          prev ? { ...prev, groups: prev.groups.filter((g) => g.id !== group.id) } : prev,
        );
      } else {
        setLeaveError(res.error);
      }
    } finally {
      setBusyKey("");
    }
  }

  return (
    <>
      <MeshGroupsCardView
        list={list}
        roomNames={roomNames}
        simple={simple}
        role={role}
        leaveError={leaveError}
        busyKey={busyKey}
        onOpenDevice={(deviceId) => navigate(`/devices/${encodeURIComponent(deviceId)}`)}
        onOpenRoaming={onOpenRoaming ?? (() => navigate("/wifi?tab=roaming"))}
        onRequestLeave={(g, m) => void handleRequestLeave(g, m)}
        onRequestDelete={(g) => void handleRequestDelete(g)}
      />
      {dialog}
    </>
  );
}
