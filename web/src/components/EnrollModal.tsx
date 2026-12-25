import { AlertTriangle, KeyRound } from "lucide-react";
import type { FormEvent } from "react";
import type { Device } from "../types";
import { enrollGuidance } from "../guidance";
import { Loading, Callout, FlowShell } from "./ui";
import { DeviceArt, artKind } from "./ui/DeviceArt";
export type EnrollForm = { username: string; private_key: string; expected_fingerprint: string };

export default function EnrollModal({
  enrollingDevice,
  enrollForm,
  setEnrollForm,
  enrollError,
  enrollSaving,
  enroll,
  closeEnrollment,
}: {
  enrollingDevice: Device;
  enrollForm: EnrollForm;
  setEnrollForm: (f: EnrollForm) => void;
  enrollError: { message: string; code?: string } | null;
  enrollSaving: boolean;
  enroll: (e: FormEvent) => void;
  closeEnrollment: () => void;
}) {
  return (
    <FlowShell
      eyebrow="SECURE SSH ENROLLMENT"
      title={"Enroll " + enrollingDevice.name}
      subtitle="Verify the router identity, then prove SSH access. The private key is sent once and stored encrypted."
      art={
        <DeviceArt
          kind={artKind(enrollingDevice.role, enrollingDevice.model)}
          state="attention"
          size={72}
        />
      }
      steps={["Verify identity and SSH access"]}
      dirty={Boolean(enrollForm.private_key || enrollForm.expected_fingerprint)}
      onClose={closeEnrollment}
      onSubmit={enroll}
      className="enroll-modal"
    >
      <div className="enroll-target">
        <b>Target</b>
        <code>{enrollingDevice.address}:22</code>
        <small>
          Only private IP literals are accepted by the API. Hostnames, public IPs, and link-local
          addresses are rejected.
        </small>
      </div>
      <label>
        SSH username
        <input
          required
          autoComplete="off"
          value={enrollForm.username}
          onChange={(e) => setEnrollForm({ ...enrollForm, username: e.target.value })}
          placeholder="root"
          maxLength={128}
        />
      </label>
      <label>
        Expected host-key fingerprint
        <input
          required
          autoComplete="off"
          spellCheck={false}
          value={enrollForm.expected_fingerprint}
          onChange={(e) => setEnrollForm({ ...enrollForm, expected_fingerprint: e.target.value })}
          placeholder="SHA256:..."
          maxLength={100}
        />
        <small className="field-help">
          Obtain this fingerprint from a trusted router console or other independent source. Do not
          trust a fingerprint learned only from the network connection being enrolled.
        </small>
      </label>
      <label>
        SSH private key
        <textarea
          required
          spellCheck={false}
          autoComplete="off"
          value={enrollForm.private_key}
          onChange={(e) => setEnrollForm({ ...enrollForm, private_key: e.target.value })}
          placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
          rows={6}
        />
        <small className="field-help">
          Use an unencrypted private key supported by the SSH library. OpenManage does not display
          it again or install/rotate authorized_keys on the router.
        </small>
      </label>
      {enrollError && (
        <Callout tone="error" icon={<AlertTriangle size={16} />} className="enroll-error">
          <div>
            <b>{enrollError.message}</b>
            {enrollError.code && enrollGuidance[enrollError.code] && (
              <p>{enrollGuidance[enrollError.code]}</p>
            )}
          </div>
        </Callout>
      )}
      <Callout tone="warn" icon={<AlertTriangle size={16} />}>
        Use HTTPS for remote access. The key field is cleared after submission; do not submit
        credentials over untrusted plain HTTP.
      </Callout>
      <div className="modal-actions">
        <button type="button" className="secondary" onClick={closeEnrollment}>
          Cancel
        </button>
        <button className="primary" disabled={enrollSaving}>
          {enrollSaving ? (
            <Loading label="Verifying SSH…" />
          ) : (
            <>
              <KeyRound size={15} /> Verify and enroll
            </>
          )}
        </button>
      </div>
    </FlowShell>
  );
}
