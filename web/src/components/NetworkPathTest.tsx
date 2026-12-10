import ReserveAddress from "./ReserveAddress";
import { useEffect, useRef, useState } from "react";
import { isApOnlyMode } from "../networkMode";
import { useNetworkState } from "../networkState";
import { startPoll } from "../useApi";
import { AlertTriangle, Cable, CheckCircle2, Play, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, NetworkPathTest as PathTest, Role } from "../types";
import RouterRequiredCard from "./RouterRequiredCard";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  DataTable,
  Field,
  Select,
  StatusPill,
  TextInput,
  fullTime,
  timeAgo,
} from "./ui";
import ConfigDiff from "./ConfigDiff";

const statusText: Record<string, string> = {
  previewed: "Previewed",
  running: "Running",
  passed: "Passed",
  failed: "Failed",
  blocked: "Blocked",
};

function statusTone(s: string) {
  return s === "passed"
    ? ("ok" as const)
    : s === "failed" || s === "blocked"
      ? ("bad" as const)
      : s === "running"
        ? ("info" as const)
        : ("mute" as const);
}

// Tagged-path test, phase V3 (pillar 8). Writes a temporary VLAN interface on the router
// and one wired AP, pings across, then rolls both back within 60 seconds. Admin only.
export default function NetworkPathTest({
  role,
  simple = false,
  onAddRouter,
}: {
  role: Role;
  simple?: boolean;
  onAddRouter?: () => void;
}) {
  const isAdmin = role === "admin";
  const netState = useNetworkState().state;
  const apOnly = isApOnlyMode(netState);
  const devices: Device[] = netState?.devices ?? [];
  const [vlanID, setVLANID] = useState("");
  const [apID, setAPID] = useState("");
  const [preview, setPreview] = useState<PathTest | null>(null);
  const [tests, setTests] = useState<PathTest[]>([]);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [loading, setLoading] = useState(false);
  const [running, setRunning] = useState(false);
  const [ack, setAck] = useState(false);
  const poll = useRef<(() => void) | null>(null);

  async function load() {
    if (!isAdmin || apOnly) return;
    try {
      const [list] = await Promise.all([
        apiJSON<PathTest[]>(
          "/api/network/vlan-path-tests",
          "GET",
          undefined,
          "Could not load path tests",
        ),
      ]);
      setTests(list);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load the network state");
    }
  }
  useEffect(() => {
    void load();
  }, [isAdmin, apOnly]);
  useEffect(
    () => () => {
      if (poll.current) poll.current?.();
    },
    [],
  );

  const aps = devices.filter((d) => d.role === "access_point");

  async function buildPreview() {
    const id = Number(vlanID.trim());
    if (!Number.isInteger(id) || id < 1 || id > 4094) {
      setError("Enter the VLAN id to test (1-4094).");
      return;
    }
    setLoading(true);
    setError("");
    setNotice("");
    setAck(false);
    setPreview(null);
    try {
      const body: Record<string, unknown> = { vlan_id: id };
      if (apID) body.ap_device_id = apID;
      setPreview(
        await apiJSON<PathTest>(
          "/api/network/vlan-path-tests/preview",
          "POST",
          body,
          "Could not preview the path test",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the path test");
    } finally {
      setLoading(false);
    }
  }

  async function start() {
    if (!preview || preview.id === 0 || !ack) return;
    setLoading(true);
    setError("");
    setNotice("");
    try {
      const started = await apiJSON<PathTest>(
        `/api/network/vlan-path-tests/${preview.id}/run`,
        "POST",
        { accept_lan_drop: ack },
        "Could not start the path test",
      );
      setPreview(started);
      setRunning(true);
      poll.current = startPoll(() => {
        void check(started.id);
      }, 2000);
      setNotice(
        "Test started. Both devices roll back within two minutes even if this page is closed.",
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not start the path test");
    } finally {
      setLoading(false);
    }
  }

  async function check(id: number) {
    try {
      const list = await apiJSON<PathTest[]>(
        "/api/network/vlan-path-tests",
        "GET",
        undefined,
        "Could not load path tests",
      );
      setTests(list);
      const row = list.find((t) => t.id === id);
      if (!row) return;
      setPreview(row);
      if (row.status === "passed" || row.status === "failed" || row.status === "blocked") {
        setRunning(false);
        if (poll.current) {
          poll.current?.();
          poll.current = null;
        }
        setNotice(
          row.status === "passed"
            ? "Path works. The temporary configuration was removed."
            : "Test finished: " + (row.detail || "no tagged path"),
        );
        void load();
      }
    } catch {
      /* keep polling; the list is retried */
    }
  }

  if (apOnly) {
    return (
      <div className="network-path-test">
        <RouterRequiredCard
          action="preview_vlan_path_test"
          role={role}
          simple={simple}
          onAddRouter={onAddRouter}
        />
      </div>
    );
  }
  if (!isAdmin)
    return <div className="notice">Only administrators can run a tagged-path test.</div>;

  const findings = preview?.findings ?? [];
  const warned = findings.some((f) => f.code === "lan_drop");
  const blockers = findings.filter((f) => f.severity === "blocker");
  const notes = findings.filter((f) => f.severity === "note" || f.severity === "warning");
  return (
    <div className="network-path-test">
      <Card
        icon={<Cable size={18} />}
        title="Test a tagged path"
        tone="green"
        subtitle="OpenManage writes a temporary VLAN interface on the router and one wired access point, pings across, then rolls both back. Nothing else changes."
      >
        <Callout tone="info" title="Temporary by design.">
          Both devices get a rollback timer before the first change. If OpenManage stops, loses the
          device or fails the ping, the old configuration comes back on its own within two minutes.
        </Callout>
        {/* The kit row (audit P1 pattern): fields stack label-over-control at min 200 px, wrap
            instead of shrinking, and the button aligns with the control bottoms; the phone
            stacks to one column and the form uses the whole card width (audit P12, H7). */}
        <div className="ui-controls-row">
          <Field label="VLAN id">
            <TextInput
              value={vlanID}
              inputMode="numeric"
              placeholder="for example 20"
              onChange={(v) => setVLANID(v.replace(/\D/g, "").slice(0, 4))}
            />
          </Field>
          <Select
            label="Access point"
            value={apID}
            onChange={setAPID}
            options={[
              { value: "", label: "First wired access point" },
              ...aps.map((d) => ({ value: d.id, label: d.name })),
            ]}
          />
          <Button
            variant="primary"
            icon={<Play size={15} />}
            busy={loading && !running}
            onClick={() => void buildPreview()}
          >
            Preview test
          </Button>
        </div>
        {error && (
          <div className="error">
            <AlertTriangle size={16} />
            {error}
          </div>
        )}
        {notice && <div className="notice">{notice}</div>}
      </Card>

      {preview && (
        <Card
          icon={<RefreshCw size={18} />}
          title={`VLAN ${preview.vlan_id} path test`}
          tone="indigo"
          subtitle={`${preview.router_name} port ${preview.router_port} → ${preview.ap_name} port ${preview.ap_port}. The preview expires at ${fullTime(preview.expires_at)}.`}
        >
          <div className="network-plan-findings">
            {[...blockers, ...notes].map((f, i) => (
              <div key={f.code + i}>
                <div className={f.severity === "blocker" ? "error" : "notice"}>
                  {f.severity === "blocker" ? (
                    <AlertTriangle size={15} />
                  ) : (
                    <CheckCircle2 size={15} />
                  )}
                  {f.text}
                </div>
                {f.code === "dhcp_duid" && f.device_id && (
                  <ReserveAddress deviceId={f.device_id} deviceName={f.device_name} />
                )}
              </div>
            ))}
            {preview.status !== "previewed" && preview.detail && (
              <div className={preview.status === "passed" ? "notice" : "error"}>
                {preview.detail}
              </div>
            )}
          </div>
          {preview.status === "previewed" && preview.id > 0 && blockers.length === 0 && (
            <>
              <div className="network-plan-device">
                <b>{preview.router_name}</b>
                <ConfigDiff changes={preview.router_changes} />
              </div>
              <div className="network-plan-device">
                <b>{preview.ap_name}</b>
                <ConfigDiff changes={preview.ap_changes} />
              </div>
              <Checkbox
                checked={ack}
                onChange={setAck}
                label={
                  warned
                    ? "I understand VLAN filtering will be switched on and off, and the device address moves to its VLAN 1 interface, so it does not answer for a few seconds each time."
                    : "I understand this temporarily writes a VLAN interface on both devices and rolls back within two minutes."
                }
              />
              <Button
                variant="primary"
                icon={<Play size={15} />}
                disabled={!ack || running}
                busy={loading}
                onClick={() => void start()}
              >
                Run test
              </Button>
            </>
          )}
          {preview.status === "running" && (
            <div className="muted">
              Running. The router is pinging the access point over the test VLAN; both devices roll
              back automatically.
            </div>
          )}
          {preview.status !== "previewed" && preview.status !== "running" && preview.cleanup && (
            <div className="muted">
              Cleanup:{" "}
              {preview.cleanup === "verified"
                ? "verified on both devices"
                : "the device rollback timer will finish within two minutes"}
              .
            </div>
          )}
        </Card>
      )}

      {preview && (
        <Callout tone="info" title="Managed switch?">
          Set VLAN {preview.vlan_id} <b>tagged</b> on both switch ports and keep VLAN 1{" "}
          <b>untagged</b>. On switches with Access, Trunk and Hybrid modes, use Hybrid, or a trunk
          that keeps VLAN 1 as its native VLAN. A Trunk mode that tags VLAN 1 cuts management.
        </Callout>
      )}

      <Card
        icon={<Cable size={18} />}
        title="Recent path tests"
        tone="blue"
        subtitle="Latest 20. The temporary configuration is always removed."
      >
        <DataTable
          columns={[
            { key: "id", label: "TEST", render: (t) => "#" + t.id },
            { key: "vlan", label: "VLAN", render: (t) => String(t.vlan_id) },
            {
              key: "path",
              label: "PATH",
              render: (t) => (
                <>
                  {t.router_name} port <code>{t.router_port}</code> → {t.ap_name} port{" "}
                  <code>{t.ap_port}</code>
                </>
              ),
            },
            {
              key: "status",
              label: "RESULT",
              render: (t) => (
                <StatusPill tone={statusTone(t.status)}>
                  {statusText[t.status] ?? t.status}
                </StatusPill>
              ),
            },
            {
              key: "detail",
              label: "DETAIL",
              render: (t) => t.detail || <span className="muted">—</span>,
            },
            {
              key: "when",
              label: "WHEN",
              render: (t) => timeAgo(t.finished_at || t.started_at || t.created_at),
            },
          ]}
          rows={tests}
          rowKey={(t) => t.id}
          empty="No path tests yet."
        />
      </Card>
    </div>
  );
}
