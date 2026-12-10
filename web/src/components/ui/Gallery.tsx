import { useState } from "react";
import type { ReactNode } from "react";
import { Button, Card } from "./index";
import { DeviceArt } from "./DeviceArt";
import type { ArtKind, ArtState } from "./DeviceArt";
import { Illustration } from "./Illustration";
import type { IllustrationName } from "./Illustration";
import { SignalBars, Sparkline } from "./Sparkline";
import { GuidedCard } from "./GuidedCard";
import { Drawer } from "./Drawer";
import { BottomSheet } from "./BottomSheet";
import { ToastProvider, useToast } from "./Toast";
import { FieldRow } from "./FieldRow";
import { BasketBar } from "./BasketBar";
import MeshWpadCard from "../mesh/MeshWpadCard";
import { CopyBlock } from "./CopyBlock";
import { SubSteps } from "./SubSteps";
import { CheckButton } from "./CheckButton";

const kinds: ArtKind[] = ["router", "ap-disc", "ap-desk", "switch", "unknown"];
const states: ArtState[] = ["online", "attention", "offline"];
const pics: IllustrationName[] = ["empty", "setup", "success", "error", "offline", "search"];

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card title={title}>
      <div className="kit-row">{children}</div>
    </Card>
  );
}

function Toasts() {
  const toast = useToast();
  return (
    <>
      <Button onClick={() => toast("Saved.", "ok")}>Success</Button>
      <Button onClick={() => toast("Heads up.", "info")}>Info</Button>
      <Button onClick={() => toast("That did not work.", "bad")}>Error</Button>
    </>
  );
}

// Demo-only page at /kit (VITE_DEMO=1). Shows every UX1 part in every state; pages do not use it.
export default function Gallery() {
  const [drawer, setDrawer] = useState(false),
    [sheet, setSheet] = useState(false),
    [count, setCount] = useState(2),
    [guided, setGuided] = useState("");
  return (
    <ToastProvider>
      <div className="kit-page m-stagger">
        <h1>UI kit</h1>
        <Section title="DeviceArt">
          {kinds.map((k) => (
            <div key={k} className="kit-col">
              {states.map((s) => (
                <DeviceArt key={s} kind={k} state={s} traffic />
              ))}
              <code>{k}</code>
            </div>
          ))}
        </Section>
        <Section title="MeshWpadCard (OB6a)">
          <div className="kit-wide">
            <MeshWpadCard
              view={{
                ready: false,
                message:
                  "Both access points must run the same full mesh Wi-Fi package. Living room has wpad-mesh-mbedtls 2025.01.1; Upstairs has wpad-basic-mbedtls 2025.01.1.",
                target: "wpad-mesh-mbedtls",
                target_build: "2025.01.1",
                nodes: [
                  {
                    device_id: "a",
                    name: "Living room",
                    state: "ok",
                    detail: "wpad-mesh-mbedtls 2025.01.1",
                  },
                  {
                    device_id: "b",
                    name: "Upstairs",
                    state: "basic_or_mini",
                    detail: "wpad-basic-mbedtls 2025.01.1 is not a full mesh build",
                  },
                ],
              }}
              onUpgrade={() => {}}
            />
            <MeshWpadCard
              view={{
                ready: false,
                message:
                  "Every mesh access point must run the same full mesh Wi-Fi package. Router has wpad-mesh-openssl 2025.08.26~ca266cc2-r7; AP has wpad-mesh-openssl 2025.09.10~ab12cd34-r1. Wi-Fi package builds that differ only in the -rN revision are fine; a different release needs a firmware update on that device first.",
                target: "wpad-mesh-openssl",
                target_build: "2025.08.26~ca266cc2",
                nodes: [
                  {
                    device_id: "a",
                    name: "Router",
                    state: "ok",
                    detail: "wpad-mesh-openssl 2025.08.26~ca266cc2-r7",
                  },
                  {
                    device_id: "b",
                    name: "AP",
                    state: "mixed_build",
                    detail:
                      "wpad-mesh-openssl 2025.09.10~ab12cd34-r1, others run wpad-mesh-openssl 2025.08.26~ca266cc2; update this device's firmware to match",
                  },
                ],
              }}
              onUpgrade={() => {}}
            />
          </div>
        </Section>
        <Section title="Illustration">
          {pics.map((p) => (
            <Illustration key={p} name={p} />
          ))}
        </Section>
        <Section title="Sparkline and SignalBars">
          <Sparkline values={[3, 5, 4, 8, 6, 9]} label="Trend up" />
          <Sparkline values={[9, 7, 8, 3, 2]} tone="bad" />
          <Sparkline values={[]} tone="warn" />
          {[-50, -60, -70, -80, -90].map((d) => (
            <span key={d} className="kit-col">
              <SignalBars dbm={d} />
              <code>{d}</code>
            </span>
          ))}
          <SignalBars dbm={null} />
        </Section>
        <Section title="GuidedCard">
          <div className="kit-wide">
            <GuidedCard
              items={[
                {
                  id: "a",
                  title: "Channel clash on Living room",
                  body: "Two access points share channel 36.",
                  primary: { label: "Fix it", onClick: () => setGuided("fix a") },
                  secondary: { label: "Show me", onClick: () => setGuided("show a") },
                },
                {
                  id: "b",
                  title: "Update ready",
                  body: "OpenWrt 24.10.3 is out.",
                  primary: { label: "Review", onClick: () => setGuided("review b") },
                },
              ]}
            />
            <p>Last action: {guided || "none"}</p>
          </div>
        </Section>
        <Section title="Drawer, BottomSheet, Toast">
          <Button onClick={() => setDrawer(true)}>Open drawer</Button>
          <Button onClick={() => setSheet(true)}>Open bottom sheet</Button>
          <Toasts />
        </Section>
        <Section title="FieldRow">
          <div className="kit-wide">
            <FieldRow
              label="Wi-Fi name"
              help="What people see when they join."
              technical="wireless.default_radio0.ssid"
              showTechnical
              state="changed"
              render={({ labelId, describedBy }) => (
                <input
                  aria-labelledby={labelId}
                  aria-describedby={describedBy}
                  defaultValue="Home"
                />
              )}
            />
            <FieldRow
              label="Channel"
              error="Pick a channel your country allows."
              render={({ labelId, describedBy }) => (
                <input aria-labelledby={labelId} aria-describedby={describedBy} defaultValue="14" />
              )}
            />
            <FieldRow label="Country" state="locked" render={() => <span>GB</span>} />
          </div>
        </Section>
        <Section title="BasketBar">
          <Button onClick={() => setCount(count + 1)}>Add change</Button>
          <Button onClick={() => setCount(0)}>Clear</Button>
        </Section>
        <Section title="CopyBlock">
          <div className="kit-wide">
            <CopyBlock
              tabs={[
                {
                  key: "command",
                  label: "One command",
                  text: "ssh root@192.168.1.1 sh /tmp/prepare.sh",
                },
                {
                  key: "luci",
                  label: "LuCI paste",
                  text: "Network > Interfaces > LAN > Edit\nChange the IPv4 address, then Save & Apply.",
                },
              ]}
            />
          </div>
        </Section>
        <Section title="SubSteps">
          <div className="kit-wide">
            <SubSteps
              steps={[
                { label: "Copy the command", state: "done" },
                { label: "Unplug this computer", state: "current" },
                { label: "Run it and check", state: "todo" },
              ]}
            />
          </div>
        </Section>
        <Section title="CheckButton">
          <CheckButton
            variant="primary"
            label="Check the device"
            onCheck={() => new Promise((ok) => setTimeout(ok, 600))}
          />
          <CheckButton
            variant="secondary"
            label="Check that fails"
            onCheck={() => Promise.reject(new Error("The device did not answer."))}
          />
        </Section>
      </div>
      <BasketBar count={count} onReview={() => setCount(count)} onDiscard={() => setCount(0)} />
      {drawer && (
        <Drawer
          title="Device details"
          onClose={() => setDrawer(false)}
          footer={
            <Button variant="primary" onClick={() => setDrawer(false)}>
              Done
            </Button>
          }
        >
          <p>Drawer content.</p>
        </Drawer>
      )}
      {sheet && (
        <BottomSheet title="More" onClose={() => setSheet(false)}>
          <p>Sheet content.</p>
        </BottomSheet>
      )}
    </ToastProvider>
  );
}
