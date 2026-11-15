import { Plus, AlertTriangle } from "lucide-react";
import { useEffect, useId, useState } from "react";
import type { FormEvent } from "react";
import { apiFetch } from "../api";
import { useDialog, Checkbox, Field, Segmented, TextInput } from "./ui";
import { looksEnrollable } from "../guidance";
export type DeviceForm = {
  name: string;
  address: string;
  model: string;
  firmware: string;
  role?: "access_point" | "router";
  dhcp_host?: boolean;
  radius?: boolean;
};

export default function AddDeviceModal({
  form,
  setForm,
  saving,
  add,
  onClose,
}: {
  form: DeviceForm;
  setForm: (f: DeviceForm) => void;
  saving: boolean;
  add: (e: FormEvent) => void;
  onClose: () => void;
}) {
  const titleId = useId(),
    dialogRef = useDialog<HTMLFormElement>(onClose);
  const [radiusOn, setRadiusOn] = useState(false);
  useEffect(() => {
    apiFetch("/api/radius")
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d?.enabled) setRadiusOn(true);
      })
      .catch(() => {});
  }, []);
  return (
    <div
      className="overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <form
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="modal"
        onSubmit={add}
      >
        <div className="modal-head">
          <div>
            <div className="eyebrow">INVENTORY</div>
            <h2 id={titleId}>Add a device</h2>
            <p>Register an OpenWrt router or access point.</p>
          </div>
          <button type="button" className="close" aria-label="Close" onClick={() => onClose()}>
            ×
          </button>
        </div>
        <Field label="Device name">
          <TextInput
            required
            autoFocus
            value={form.name}
            onChange={(v) => setForm({ ...form, name: v })}
            placeholder="e.g. Hall access point"
          />
        </Field>
        <Field
          label="IP address or hostname"
          help="This can be saved as inventory, but SSH enrollment only accepts private IP addresses (10.x, 172.16–31.x, 192.168.x, or fc00::/7)."
        >
          <TextInput
            required
            value={form.address}
            onChange={(v) => setForm({ ...form, address: v })}
            placeholder="192.168.1.1"
          />
        </Field>
        <div className="form-row">
          <Field label="Model">
            <TextInput
              value={form.model}
              onChange={(v) => setForm({ ...form, model: v })}
              placeholder="e.g. JIDU AX6000"
            />
          </Field>
          <Field label="Firmware">
            <TextInput
              value={form.firmware}
              onChange={(v) => setForm({ ...form, firmware: v })}
              placeholder="e.g. OpenWrt 25.12"
            />
          </Field>
        </div>
        <div
          style={{
            display: "flex",
            alignItems: "center",
            gap: 12,
            flexWrap: "wrap",
            marginBottom: 15,
          }}
        >
          <span style={{ fontSize: 11, fontWeight: 600, color: "var(--gray-124)" }}>Role</span>
          <Segmented
            label="Device role"
            value={form.role ?? "access_point"}
            onChange={(v) => setForm({ ...form, role: v })}
            options={[
              { value: "access_point", label: "Access point" },
              { value: "router", label: "Router / gateway" },
            ]}
          />
          <Checkbox
            checked={!!form.dhcp_host}
            onChange={(v) => setForm({ ...form, dhcp_host: v })}
            label="DHCP host"
          />
        </div>
        {radiusOn && (
          <Checkbox
            checked={!!form.radius && radiusOn}
            onChange={(v) => setForm({ ...form, radius: v })}
            label="Also let this device check Wi-Fi sign-ins (RADIUS). OpenManage creates the shared secret and shows it once, with the steps to set it on the device."
          />
        )}
        <div className="warning">
          <AlertTriangle size={15} /> This records the device only. It does not connect to or change
          it. To manage it over SSH afterwards, use the key icon on its row.
        </div>
        <div className="modal-actions">
          <button type="button" className="secondary" onClick={() => onClose()}>
            Cancel
          </button>
          <button className="primary" disabled={saving}>
            {saving ? (
              "Saving…"
            ) : (
              <>
                <Plus size={16} /> Add device
              </>
            )}
          </button>
        </div>
      </form>
    </div>
  );
}
