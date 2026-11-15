import { useEffect, useState } from "react";
import { ArrowLeft, Download, Link2, Printer, QrCode, X } from "lucide-react";
import { navigate } from "../../nav";
import { radioRestartOutcome } from "../../outcomes";
import type { Role } from "../../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  EmptyState,
  Menu,
  Segmented,
  Select,
  Skeleton,
  Stepper,
  shortTime,
  useConfirm,
} from "../ui";
import { shareExpiries, useShareGuest } from "./useShareGuest";

const stepLabels = ["Network", "What to share", "Code", "Send", "Done"];
const phaseIndex: Record<string, number> = { network: 0, choice: 1, qr: 2, send: 3, done: 4 };

// S6c: a newbie with a guest network can share a working QR in one flow. Shared-password
// codes only read the saved configuration; a personal pass reloads the guest radio once
// and, because keys are written per access point, is offered only for one-device networks.
export default function ShareGuestFlow({ role, onClose }: { role: Role; onClose: () => void }) {
  const s = useShareGuest();
  const { confirm, dialog } = useConfirm();
  const [confirmLeaves, setConfirmLeaves] = useState(false);
  const current = phaseIndex[s.phase] ?? 0;
  const groups =
    s.groups.phase === "ready"
      ? s.groups.data.groups.filter((g) => g.uniform && g.qr_device_id && g.qr_section)
      : [];
  const member = s.group?.devices[0];
  const singleDevice = s.group?.devices.length === 1;
  const ready = s.mode === "shared" || (s.ack && singleDevice);

  useEffect(() => {
    setConfirmLeaves(false);
  }, [s.phase]);

  function printQR() {
    document.body.classList.add("print-qr");
    const done = () => document.body.classList.remove("print-qr");
    window.addEventListener("afterprint", done, { once: true });
    window.print();
  }

  async function removePass() {
    if (
      !(await confirm({
        title: "Remove this guest pass?",
        body: "It stops working for new joins. Guests already connected stay on until they reconnect. The guest Wi-Fi restarts once more.",
        confirmLabel: "Remove pass",
        danger: true,
      }))
    )
      return;
    await s.remove();
  }

  return (
    <Card
      icon={<QrCode size={16} />}
      tone="violet"
      title="Share guest Wi-Fi"
      subtitle="Make a code a visitor can scan. Nothing about the network name or main password changes."
      action={<Button variant="ghost" ariaLabel="Close" icon={<X size={15} />} onClick={onClose} />}
    >
      <Stepper
        steps={stepLabels.map((label, i) => ({
          label,
          state: i < current ? "done" : i === current ? "current" : "next",
        }))}
      />

      {s.error && <Callout tone="error">{s.error}</Callout>}
      {s.notice && <Callout tone="ok">{s.notice}</Callout>}

      {s.phase === "network" && (
        <>
          {s.groups.phase === "loading" && <Skeleton rows={2} label="Loading guest networks" />}
          {s.groups.phase === "error" && (
            <Callout tone="error">
              {s.groups.message}{" "}
              <Button variant="secondary" size="sm" onClick={() => void s.load()}>
                Retry
              </Button>
            </Callout>
          )}
          {s.groups.phase === "ready" && groups.length === 0 && (
            <>
              {s.groups.data.note && <Callout tone="info">{s.groups.data.note}</Callout>}
              {!s.groups.data.note && (
                <EmptyState
                  icon={<Link2 size={20} />}
                  tone="violet"
                  title="No guest network yet. Create one first; this flow only shares it."
                  action={
                    <Button onClick={() => navigate("/network/plan")}>Create guest network</Button>
                  }
                />
              )}
            </>
          )}
          {s.groups.phase === "ready" && groups.length > 0 && (
            <Select
              label="Guest network"
              value=""
              onChange={(key) => {
                const next = groups.find((g) => g.key === key);
                if (next) s.choose(next);
              }}
              options={[
                { value: "", label: "Choose a guest network" },
                ...groups.map((g) => ({
                  value: g.key,
                  label:
                    g.ssid +
                    " (" +
                    g.devices.length +
                    (g.devices.length === 1 ? " device)" : " devices)"),
                })),
              ]}
            />
          )}
        </>
      )}

      {s.phase === "choice" && s.group && (
        <>
          <p>
            <b>{s.group.ssid}</b> is on {s.group.devices.map((d) => d.device_name).join(", ")}.
          </p>
          <Segmented
            label="What to share?"
            value={s.mode}
            onChange={(v) => {
              s.setMode(v as "shared" | "personal");
              s.setAck(false);
            }}
            options={[
              { value: "shared", label: "Shared password" },
              ...(singleDevice ? [{ value: "personal", label: "Personal pass" }] : []),
            ]}
          />
          {s.mode === "shared" ? (
            <Callout tone="info">
              Uses the guest network's saved password. Nothing on a device changes.
            </Callout>
          ) : (
            <>
              {!s.personalOff && (
                <Select
                  label="Pass works for"
                  value={s.expiry}
                  onChange={s.setExpiry}
                  options={shareExpiries}
                />
              )}
              <Callout tone="warn">
                {radioRestartOutcome([member?.device_name ?? s.group.ssid]).notice} The network name
                and the shared password stay the same.
              </Callout>
              <Checkbox
                checked={s.ack}
                onChange={s.setAck}
                label="I understand the guest Wi-Fi restarts once"
              />
            </>
          )}
          {!singleDevice && s.mode === "shared" && (
            <Callout tone="info">
              Personal passes are written to one access point, so they are offered only for a guest
              network that runs on a single device. This one runs on {s.group.devices.length}; use
              the shared code, which works everywhere.
            </Callout>
          )}
          <div className="tools">
            <Button
              variant="primary"
              icon={<QrCode size={14} />}
              disabled={s.busy || !ready || s.personalOff}
              onClick={() => void s.create()}
            >
              {s.busy ? "Making the code." : "Show the code"}
            </Button>
            <Button
              variant="secondary"
              icon={<ArrowLeft size={14} />}
              disabled={s.busy}
              onClick={() => s.setPhase("network")}
            >
              Back
            </Button>
          </div>
        </>
      )}

      {s.phase === "qr" && (
        <>
          <div className="guest-share-qr">
            <img
              src={s.qr ?? ""}
              alt={"Wi-Fi QR code for " + (s.group?.ssid ?? "the guest network")}
              width={256}
              height={256}
            />
            <b>{s.group?.ssid}</b>
          </div>
          <div className="tools">
            <Button
              variant="primary"
              icon={<Download size={14} />}
              disabled={!s.qr}
              onClick={s.download}
            >
              Download
            </Button>
            <Button
              variant="secondary"
              icon={<Printer size={14} />}
              disabled={!s.qr}
              onClick={printQR}
            >
              Print
            </Button>
            <Button variant="secondary" onClick={() => void s.openSend()}>
              Send to chat
            </Button>
          </div>
          <div className="tools">
            <Button variant="ghost" onClick={() => s.setPhase("done")}>
              Done
            </Button>
          </div>
        </>
      )}

      {s.phase === "send" && (
        <>
          {s.dests?.phase === "loading" && <Skeleton rows={2} label="Loading chats" />}
          {s.dests?.phase === "error" && (
            <Callout tone="error">
              {s.dests.message}{" "}
              <Button variant="secondary" size="sm" onClick={() => void s.openSend()}>
                Retry
              </Button>
            </Callout>
          )}
          {s.dests?.phase === "ready" && s.dests.data.length === 0 && (
            <Callout tone="info">
              {role === "admin" ? (
                <>
                  Add a chat destination in Settings to send codes.{" "}
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() => navigate("/preferences?tab=notifications")}
                  >
                    Open Notifications
                  </Button>
                </>
              ) : (
                "No chat destination is set up. Ask an administrator to add one in Settings."
              )}
            </Callout>
          )}
          {s.dests?.phase === "ready" && s.dests.data.length > 0 && (
            <>
              <Select
                label="Send to"
                value={s.destID}
                onChange={s.setDestID}
                options={[
                  { value: "", label: "Choose a chat" },
                  ...s.dests.data.map((d) => ({
                    value: d.id,
                    label: d.label + " (" + (d.kind === "telegram" ? "Telegram" : "Discord") + ")",
                  })),
                ]}
              />
              <Callout tone="warn">
                The chat service will store this Wi-Fi password. Anyone in that chat can join.
              </Callout>
              <Checkbox
                checked={confirmLeaves}
                onChange={setConfirmLeaves}
                label="I understand the Wi-Fi password leaves my network"
              />
              <Checkbox
                checked={s.includeText}
                onChange={s.setIncludeText}
                label="Also send the password as text"
              />
            </>
          )}
          {s.sent && <Callout tone="ok">{s.sent}</Callout>}
          <div className="tools">
            {s.dests?.phase === "ready" && s.dests.data.length > 0 && !s.sent && (
              <Button
                variant="primary"
                disabled={s.sentBusy || !s.destID || !confirmLeaves}
                onClick={() => void s.send()}
              >
                {s.sentBusy ? "Sending." : "Send"}
              </Button>
            )}
            <Button variant="secondary" onClick={() => s.setPhase("done")}>
              {s.sent ? "Done" : "Skip"}
            </Button>
          </div>
        </>
      )}

      {s.phase === "done" && (
        <>
          <Callout tone="ok">
            <b>Shared. Guests scan the code to join.</b>
          </Callout>
          {s.pass && <p>This pass works until {shortTime(s.pass.expires_at)}.</p>}
          <div className="tools">
            {s.pass && (
              <Menu
                label="Pass options"
                items={[{ label: "Remove pass", danger: true, onSelect: () => void removePass() }]}
              />
            )}
            <Button variant="secondary" onClick={s.reset}>
              Share another
            </Button>
            <Button variant="ghost" onClick={onClose}>
              Close
            </Button>
          </div>
        </>
      )}
      {dialog}
    </Card>
  );
}
