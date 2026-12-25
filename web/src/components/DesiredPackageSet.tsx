import { History, Package } from "lucide-react";
import {
  Button,
  Callout,
  Card,
  DataTable,
  Select,
  TextArea,
  actorLabel,
  shortTime,
  useConfirm,
  Loading,
} from "./ui";
import { useEffect, useMemo, useRef, useState } from "react";
import { apiJSON } from "../api";
import type { DevicePackageSet, DevicePackageSetRevision, PackageSource, Role } from "../types";

type DraftSource = { name: string; mode: "pinned" | "latest"; source_id?: number };
const splitNames = (value: string) =>
  value
    .split(/[\s,]+/)
    .map((x) => x.trim())
    .filter(Boolean);
const sourceLabel = (s: PackageSource) =>
  s.name + " " + s.version + " · " + s.arch + " · " + s.format;

export default function DesiredPackageSet({
  deviceId,
  deviceName,
  role,
  onChanged,
}: {
  deviceId: string;
  deviceName: string;
  role: Role;
  onChanged: () => void;
}) {
  const admin = role === "admin",
    canReadSources = admin || role === "operator";
  const [data, setData] = useState<DevicePackageSet | null>(null);
  const [sources, setSources] = useState<PackageSource[]>([]);
  const [official, setOfficial] = useState(""),
    [removed, setRemoved] = useState("");
  const [draftSources, setDraftSources] = useState<DraftSource[]>([]);
  const [selectedSource, setSelectedSource] = useState("");
  const [trackingMode, setTrackingMode] = useState<"pinned" | "latest">("pinned");
  const [loading, setLoading] = useState(true),
    [saving, setSaving] = useState(false),
    [restoring, setRestoring] = useState<number | null>(null);
  const [error, setError] = useState(""),
    [notice, setNotice] = useState("");
  const { confirm, dialog } = useConfirm();
  const current = data?.current;
  const requestRef = useRef(0);
  const confirmedSources = useMemo(
    () => sources.filter((s) => s.status === "confirmed"),
    [sources],
  );

  async function load() {
    if (!deviceId) return;
    const request = ++requestRef.current;
    setLoading(true);
    setError("");
    try {
      const [set, available] = await Promise.all([
        apiJSON<DevicePackageSet>(
          "/api/devices/" + deviceId + "/package-set",
          "GET",
          undefined,
          "Could not load the desired package set",
        ),
        canReadSources
          ? apiJSON<PackageSource[]>(
              "/api/package-sources",
              "GET",
              undefined,
              "Could not load confirmed package sources",
            )
          : Promise.resolve([] as PackageSource[]),
      ]);
      if (request === requestRef.current) {
        setData(set);
        setSources(available);
      }
    } catch (e) {
      if (request === requestRef.current)
        setError(e instanceof Error ? e.message : "Could not load the desired package set");
    } finally {
      if (request === requestRef.current) setLoading(false);
    }
  }
  useEffect(() => {
    setData(null);
    setSources([]);
    setNotice("");
    setError("");
    void load();
  }, [deviceId, canReadSources]);
  useEffect(() => {
    setOfficial((current?.official_packages ?? []).join("\n"));
    setRemoved((current?.removed_defaults ?? []).join("\n"));
    setDraftSources(
      (current?.sources ?? []).map((s) => ({
        name: s.name,
        mode: s.mode,
        ...(s.source_id ? { source_id: s.source_id } : {}),
      })),
    );
  }, [data?.current_revision]);

  const addSource = () => {
    const selected = confirmedSources.find((s) => String(s.id) === selectedSource);
    if (!selected) return;
    if (draftSources.some((s) => s.name === selected.name)) {
      setError("That package already has a source entry.");
      return;
    }
    setDraftSources((prev) =>
      [
        ...prev,
        {
          name: selected.name,
          mode: trackingMode,
          ...(trackingMode === "pinned" ? { source_id: selected.id } : {}),
        },
      ].sort((a, b) => a.name.localeCompare(b.name)),
    );
    setSelectedSource("");
    setError("");
  };
  const save = async () => {
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const updated = await apiJSON<DevicePackageSet>(
        "/api/devices/" + deviceId + "/package-set",
        "PUT",
        {
          official_packages: splitNames(official),
          removed_defaults: splitNames(removed),
          sources: draftSources.map((s) => ({
            name: s.name,
            mode: s.mode,
            ...(s.mode === "pinned" ? { source_id: s.source_id } : {}),
          })),
        },
        "Could not save the desired package set",
      );
      setData(updated);
      setNotice(
        "Saved revision " +
          updated.current_revision +
          ". No packages were changed on " +
          deviceName +
          ".",
      );
      setOfficial((updated.current?.official_packages ?? []).join("\n"));
      setRemoved((updated.current?.removed_defaults ?? []).join("\n"));
      setDraftSources(
        (updated.current?.sources ?? []).map((s) => ({
          name: s.name,
          mode: s.mode,
          ...(s.source_id ? { source_id: s.source_id } : {}),
        })),
      );
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the desired package set");
    } finally {
      setSaving(false);
    }
  };
  const restore = async (revision: DevicePackageSetRevision) => {
    if (
      !(await confirm({
        title: "Restore revision?",
        body:
          "Restore revision " +
          revision.revision +
          " for " +
          deviceName +
          "? This creates a new revision; history is not rewritten. It does not change the device.",
        confirmLabel: "Restore revision",
      }))
    )
      return;
    setRestoring(revision.revision);
    setError("");
    setNotice("");
    try {
      const updated = await apiJSON<DevicePackageSet>(
        "/api/devices/" + deviceId + "/package-set/revisions/" + revision.revision + "/restore",
        "POST",
        {},
        "Could not restore this revision",
      );
      setData(updated);
      setNotice(
        "Restored revision " +
          revision.revision +
          " as new revision " +
          updated.current_revision +
          ". No packages were changed on the device.",
      );
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not restore this revision");
    } finally {
      setRestoring(null);
    }
  };
  const dirty =
    official !== (current?.official_packages ?? []).join("\n") ||
    removed !== (current?.removed_defaults ?? []).join("\n") ||
    JSON.stringify(draftSources) !==
      JSON.stringify(
        (current?.sources ?? []).map((s) => ({
          name: s.name,
          mode: s.mode,
          ...(s.source_id ? { source_id: s.source_id } : {}),
        })),
      );
  const revisionNote = data?.current_revision
    ? "Revision " + data.current_revision
    : "Initial revision";
  return (
    <section className="desired-package-set">
      {error ? (
        <Callout tone="error" className="backup-message">
          {error}
        </Callout>
      ) : notice ? (
        <Callout tone="info" className="backup-message">
          {notice}
        </Callout>
      ) : null}
      {loading ? (
        <Card
          icon={<Package size={16} aria-hidden="true" />}
          tone="blue"
          title="Desired package set"
          subtitle={
            "Versioned package intent for " +
            deviceName +
            ". Changes affect future firmware plans, not the running device."
          }
        >
          <p className="empty-line">
            <Loading label="Loading desired package set…" />
          </p>
        </Card>
      ) : (
        <>
          <Card
            icon={<Package size={16} aria-hidden="true" />}
            title="Desired package set"
            subtitle={
              "Versioned package intent for " +
              deviceName +
              ". Changes affect future firmware plans, not the running device."
            }
            action={<span className="firmware-read">{revisionNote}</span>}
            tone="blue"
          >
            <div className="upgrade-body">
              <p>
                Enter package names separated by commas, spaces, or new lines. A package cannot be
                both added and removed.
              </p>
              <div className="desired-set-fields">
                <TextArea
                  label="Official packages to add"
                  help="Included only when available in the target release's official feeds."
                  value={official}
                  onChange={setOfficial}
                  disabled={!admin}
                  placeholder="luci-app-example"
                  rows={4}
                />
                <TextArea
                  label="Firmware defaults to remove"
                  help="Only stock defaults in the target release can be omitted from the image."
                  value={removed}
                  onChange={setRemoved}
                  disabled={!admin}
                  placeholder="ppp"
                  rows={4}
                />
              </div>
              <div className="desired-sources-head">
                <b>Custom package sources</b>
                <span>Confirmed registry entries only</span>
              </div>
              {draftSources.length ? (
                <DataTable<(typeof draftSources)[number]>
                  rowKey={(s) => s.name}
                  rows={draftSources}
                  columns={[
                    { key: "pkg", label: "Package", render: (s) => <b>{s.name}</b> },
                    {
                      key: "track",
                      label: "Tracking",
                      render: (s) => (s.mode === "pinned" ? "Pinned" : "Latest confirmed"),
                    },
                    {
                      key: "src",
                      label: "Version / source",
                      render: (s) => {
                        const src =
                          confirmedSources.find((x) => x.id === s.source_id) ??
                          confirmedSources.find((x) => x.name === s.name);
                        return s.mode === "pinned"
                          ? src
                            ? sourceLabel(src)
                            : "Source #" + s.source_id
                          : src
                            ? "Latest at plan time · " + src.version
                            : "Latest confirmed source at plan time";
                      },
                    },
                    ...(admin
                      ? [
                          {
                            key: "actions",
                            label: "",
                            render: (s: (typeof draftSources)[number]) => (
                              <Button
                                variant="secondary"
                                className="row-action"
                                ariaLabel={"Remove " + s.name + " from desired package set"}
                                onClick={() =>
                                  setDraftSources((prev) => prev.filter((x) => x.name !== s.name))
                                }
                              >
                                Remove
                              </Button>
                            ),
                          },
                        ]
                      : []),
                  ]}
                />
              ) : (
                <p className="empty-line">No custom sources in this desired set.</p>
              )}
              {admin && (
                <div className="snapshot-controls desired-source-controls">
                  <Select
                    label="Confirmed package source"
                    value={selectedSource}
                    onChange={setSelectedSource}
                    options={[
                      { value: "", label: "Choose a confirmed source…" },
                      ...confirmedSources
                        .filter((s) => !draftSources.some((d) => d.name === s.name))
                        .map((s) => ({ value: String(s.id), label: sourceLabel(s) })),
                    ]}
                  />
                  <Select
                    label="Source tracking mode"
                    value={trackingMode}
                    onChange={(v) => setTrackingMode(v as "pinned" | "latest")}
                    options={[
                      { value: "pinned", label: "Pin this exact version" },
                      { value: "latest", label: "Follow latest confirmed version" },
                    ]}
                  />
                  <Button variant="secondary" disabled={!selectedSource} onClick={addSource}>
                    Add source
                  </Button>
                  {confirmedSources.length === 0 && (
                    <small>
                      Register and confirm a package in Extra packages (Updates) before adding it
                      here.
                    </small>
                  )}
                </div>
              )}
              {admin && (
                <div className="modal-actions desired-actions">
                  <span>{dirty ? "Unsaved changes" : "No unsaved changes"}</span>
                  <Button
                    busy={saving}
                    variant="primary"
                    disabled={saving || !dirty}
                    onClick={() => save()}
                  >
                    {saving ? "Saving…" : "Save new revision"}
                  </Button>
                </div>
              )}
              {!admin && (
                <p className="firmware-read">
                  Only administrators can edit or restore a desired package set.
                </p>
              )}
            </div>
          </Card>
          <Card
            className="desired-history"
            icon={<History size={16} aria-hidden="true" />}
            title={"Revision history (" + (data?.revisions?.length ?? 0) + ")"}
            subtitle="Latest 50 revisions"
            tone="slate"
          >
            {!data?.revisions?.length ? (
              <p className="empty-line">No revisions recorded yet.</p>
            ) : (
              <DataTable<NonNullable<typeof data>["revisions"][number]>
                rowKey={(r) => r.revision}
                rows={data.revisions ?? []}
                columns={[
                  {
                    key: "rev",
                    label: "Revision",
                    render: (r) => (
                      <>
                        <b>#{r.revision}</b>
                        {r.revision === data.current_revision && (
                          <span className="drift-tag">CURRENT</span>
                        )}
                      </>
                    ),
                  },
                  {
                    key: "created",
                    label: "Created",
                    render: (r) => (
                      <>
                        {shortTime(r.created_at)}
                        <small>{actorLabel(r.created_by)}</small>
                      </>
                    ),
                  },
                  {
                    key: "based",
                    label: "Based on",
                    render: (r) => (r.based_on_revision ? "#" + r.based_on_revision : "—"),
                  },
                  {
                    key: "contents",
                    label: "Contents",
                    render: (r) => (
                      <small>
                        {(r.official_packages ?? []).length} official additions ·{" "}
                        {(r.removed_defaults ?? []).length} default removals ·{" "}
                        {(r.sources ?? []).length} custom sources
                      </small>
                    ),
                  },
                  ...(admin
                    ? [
                        {
                          key: "actions",
                          label: "",
                          render: (r: NonNullable<typeof data>["revisions"][number]) => (
                            <Button
                              busy={restoring === r.revision}
                              size="sm"
                              variant="secondary"
                              disabled={restoring !== null || r.revision === data.current_revision}
                              onClick={() => restore(r)}
                            >
                              {restoring === r.revision ? "Restoring…" : "Restore"}
                            </Button>
                          ),
                        },
                      ]
                    : []),
                ]}
              />
            )}
          </Card>
        </>
      )}
      {dialog}
    </section>
  );
}
