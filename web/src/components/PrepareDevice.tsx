import { useCallback, useEffect, useRef, useState } from "react";
import { Check, Copy } from "lucide-react";
import { apiJSON } from "../api";
import { isApOnlyMode } from "../networkMode";
import { useOptionalNetworkState } from "../networkState";
import type {
  Device,
  FirstContactAddressMode,
  FirstContactAdoptResult,
  FirstContactFindFallback,
  FirstContactFindResult,
  FirstContactFoundDevice,
  FirstContactPlan,
  NetworkState,
} from "../types";
import { startPoll } from "../useApi";
import { useOptionalUIPrefs } from "../useUIPrefs";
import EasyApStep1, { AddressModeChoice } from "./EasyApStep1";
import EasyApStep2 from "./EasyApStep2";
import EasyApStep3 from "./EasyApStep3";
import { LuciStartupShots } from "./LuciStartupShots";
import EasyApStep4, { type CheckStep } from "./EasyApStep4";
import {
  EASY_STEPS,
  FIND_POLL_INTERVAL_MS,
  FIND_TIMEOUT_SEC,
  keepPollingAfterTypeAddress,
  classifyFindResult,
  computeDisconnectPlan,
  type FindPollDisposition,
  filterVisibleFound,
  isEasyApUnlocked,
} from "./firstContactHelpers";
import {
  Button,
  Callout,
  Disclosure,
  Field,
  FlowShell,
  Segmented,
  Select,
  Skeleton,
  Tabs,
  TextInput,
} from "./ui";
import { DeviceArt } from "./ui/DeviceArt";

// "Prepare a new device" (OB0b, docs/one-button-setup.md 6.1 path A) and the AP-only 4-step
// easy flow (AE4, docs/ap-only-mode.md section 6). While the server gate is off (no
// setup_run_id / address_mode, or network_mode !== "ap_only"), it keeps today's 3-step UI
// byte-for-byte.

export type { FirstContactPlan };

export function CopyBlock({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }
  return (
    <div className="copy-block">
      <pre aria-label={label}>{text}</pre>
      <Button icon={copied ? <Check size={15} /> : <Copy size={15} />} onClick={copy}>
        {copied ? "Copied" : "Copy"}
      </Button>
    </div>
  );
}

export default function PrepareDevice({
  onClose,
  onReady,
  onAdopted,
  networkState: networkStateProp,
  simple: simpleProp,
  initialStep,
  initialPlan,
  initialFindResult,
  initialElapsedSec,
  initialOverlapAnswer,
  initialSecondPortOk,
  initialAddressMode,
  initialFallback,
  initialFindDone,
  initialAdopted,
}: {
  onClose: () => void;
  onReady: (address: string, role: "access_point" | "router") => void;
  onAdopted?: (device: Device) => void;
  networkState?: NetworkState | null;
  simple?: boolean;
  initialStep?: number;
  initialPlan?: FirstContactPlan | null;
  initialFindResult?: FirstContactFindResult | null;
  initialElapsedSec?: number;
  initialOverlapAnswer?: "yes" | "no" | null;
  initialSecondPortOk?: boolean;
  initialAddressMode?: FirstContactAddressMode;
  initialFallback?: FirstContactFindFallback | null;
  initialFindDone?: boolean;
  initialAdopted?: { device: Device; found?: FirstContactFoundDevice; warning?: string } | null;
}) {
  const netCtx = useOptionalNetworkState();
  const uiPrefs = useOptionalUIPrefs();
  const networkState = networkStateProp !== undefined ? networkStateProp : netCtx?.state;
  const apOnly = isApOnlyMode(networkState);
  const simple = simpleProp !== undefined ? simpleProp : (uiPrefs?.simple ?? true);

  const [step, setStep] = useState(initialStep ?? 1);
  const [role, setRole] = useState<"ap" | "router">("ap");
  const [address, setAddress] = useState(initialPlan?.address ?? "");
  const [gateway, setGateway] = useState(initialPlan?.gateway ?? "");
  const [subnet, setSubnet] = useState(initialPlan?.subnet ?? "");
  const [plan, setPlan] = useState<FirstContactPlan | null>(initialPlan ?? null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [way, setWay] = useState<"command" | "web">("command");
  const [version, setVersion] = useState("24.10");
  const [check, setCheck] = useState<{ ok: boolean; steps: CheckStep[] } | null>(null);
  const [asked, setAsked] = useState(false);

  // Easy AP-only 4-step state (AE4).
  const [addressMode, setAddressMode] = useState<FirstContactAddressMode>(
    initialAddressMode ?? initialPlan?.address_mode ?? "follow",
  );
  const [overlapAnswer, setOverlapAnswer] = useState<"yes" | "no" | null>(
    initialOverlapAnswer ?? null,
  );
  const [secondPortOk, setSecondPortOk] = useState(initialSecondPortOk ?? false);
  const [findResult, setFindResult] = useState<FirstContactFindResult | null>(
    initialFindResult ?? null,
  );
  const [ignoredMacs, setIgnoredMacs] = useState<string[]>([]);
  const [selectedMac, setSelectedMac] = useState("");
  const [elapsedSec, setElapsedSec] = useState(initialElapsedSec ?? 0);
  const [findBusy, setFindBusy] = useState(false);
  const [findDone, setFindDone] = useState(initialFindDone ?? Boolean(initialFindResult?.done));
  const [lastScanned, setLastScanned] = useState<number | null>(
    initialFindResult ? initialFindResult.scanned : null,
  );
  const [fallbackMode, setFallbackMode] = useState<FirstContactFindFallback | null>(
    initialFallback ?? initialFindResult?.fallback ?? null,
  );
  const [subnetPrompt, setSubnetPrompt] = useState("");
  const [manualAddress, setManualAddress] = useState("");
  const [adoptBusy, setAdoptBusy] = useState(false);
  const [scannedSubnet, setScannedSubnet] = useState("");
  // A known hardware address: offer to reconnect the old record (keeps name and backups).
  const [reAdoptOffer, setReAdoptOffer] = useState<FirstContactFoundDevice | null>(null);
  const [adopted, setAdopted] = useState<{
    device: Device;
    found?: FirstContactFoundDevice;
    warning?: string;
  } | null>(initialAdopted ?? null);

  const findInFlight = useRef(false);
  const searchStartedAt = useRef(Date.now() - (initialElapsedSec ?? 0) * 1000);
  const hasInitialPlan = useRef(initialPlan !== undefined);

  function post<T>(path: string, body: unknown): Promise<T> {
    return apiJSON<T>(path, "POST", body, "Something went wrong. Try again.");
  }

  async function build(overrideMode?: FirstContactAddressMode) {
    setBusy(true);
    setError("");
    const wantMode = overrideMode ?? addressMode;
    try {
      const p = await post<FirstContactPlan>("/api/first-contact/plan", {
        role,
        subnet: subnet || undefined,
        address: address || undefined,
        gateway: gateway || undefined,
        ...(apOnly && role === "ap" ? { address_mode: wantMode } : {}),
      });
      setPlan(p);
      setAddress(p.address);
      if (!subnet && p.subnet) setSubnet(p.subnet);
      if (p.address_mode) setAddressMode(p.address_mode);
      return p;
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not build the steps.");
      return null;
    } finally {
      setBusy(false);
    }
  }

  // Fill the address (or follow-mode setup run) as soon as the role is known.
  useEffect(() => {
    if (hasInitialPlan.current) {
      hasInitialPlan.current = false;
      return;
    }
    setPlan(null);
    setAddress("");
    void (async () => {
      setBusy(true);
      setError("");
      try {
        const p = await post<FirstContactPlan>("/api/first-contact/plan", {
          role,
          ...(apOnly && role === "ap" ? { address_mode: addressMode } : {}),
        });
        setPlan(p);
        setAddress(p.address);
        setSubnet(p.subnet);
        if (p.address_mode) setAddressMode(p.address_mode);
      } catch (e) {
        setError(e instanceof Error ? e.message : "Could not build the steps.");
      } finally {
        setBusy(false);
      }
    })();
    // post is stable in behaviour; only the role restarts the suggestion
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [role]);

  async function switchAddressMode(nextMode: FirstContactAddressMode) {
    setAddressMode(nextMode);
    setStep(1);
    setError("");
    setCheck(null);
    setAsked(false);
    setFindResult(null);
    setFindDone(false);
    setFallbackMode(null);
    setSubnetPrompt("");
    setAdopted(null);
    setBusy(true);
    try {
      const p = await post<FirstContactPlan>("/api/first-contact/plan", {
        role: "ap",
        address_mode: nextMode,
        ...(nextMode === "static"
          ? {
              subnet: subnet || undefined,
              address: address || undefined,
              gateway: gateway || undefined,
            }
          : {}),
      });
      setPlan(p);
      setAddress(p.address);
      if (p.subnet) setSubnet(p.subnet);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not update the plan.");
    } finally {
      setBusy(false);
    }
  }

  async function runCheck(targetAddress?: string) {
    setBusy(true);
    setError("");
    try {
      setCheck(
        await post("/api/first-contact/check", {
          address: targetAddress ?? plan?.address ?? address,
        }),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not check.");
    } finally {
      setBusy(false);
    }
  }

  const easyUnlocked = isEasyApUnlocked(networkState, plan);
  const easyFollowActive = easyUnlocked && role === "ap" && addressMode === "follow";
  const step3TimedOut = elapsedSec >= FIND_TIMEOUT_SEC;

  const runFind = useCallback(
    async (overrideSubnet?: string): Promise<FindPollDisposition | null> => {
      if (!plan?.setup_run_id || findInFlight.current) return null;
      findInFlight.current = true;
      setFindBusy(true);
      setError("");
      const reqSubnet = (overrideSubnet ?? subnet) || plan.subnet || undefined;
      try {
        const res = await apiJSON<FirstContactFindResult>(
          "/api/first-contact/find",
          "POST",
          {
            setup_run_id: plan.setup_run_id,
            ...(reqSubnet ? { subnet: reqSubnet } : {}),
          },
          "Could not look for the new device.",
        );
        setLastScanned(res.scanned);
        if (res.subnet) setScannedSubnet(res.subnet);
        const { disposition } = classifyFindResult(res, ignoredMacs);
        if (disposition === "found") {
          setFindResult(res);
          setFallbackMode(null);
          setFindDone(false);
          setSelectedMac("");
          setStep(4);
        } else if (disposition === "need_subnet") {
          setFindResult(res);
          setFallbackMode("need_subnet");
          setFindDone(true);
          if (overrideSubnet) {
            setError(
              "Could not search that network range. Enter a private IPv4 subnet such as 192.168.1.0/24.",
            );
          }
          setStep(3);
        } else if (
          disposition === "type_address" &&
          keepPollingAfterTypeAddress((Date.now() - searchStartedAt.current) / 1000)
        ) {
          // Gap between two empty scan passes: the server rescans for 5 minutes, so keep polling.
          setFindResult(null);
          setFallbackMode(null);
          setFindDone(false);
        } else if (disposition === "type_address") {
          // Nothing answered in the range we guessed: ask for the network range first (the PC,
          // the server and the new device may be on different networks); typing the address
          // is the second choice on that screen.
          setFindResult(res);
          setFallbackMode("need_subnet");
          setFindDone(true);
          setStep(3);
        } else if (disposition === "done_empty") {
          setFindResult(res);
          setFallbackMode(null);
          setFindDone(true);
        } else {
          setFindResult(null);
          setFallbackMode(null);
          setFindDone(false);
        }
        return disposition;
      } catch (e) {
        setError(e instanceof Error ? e.message : "Could not look for the new device.");
        return null;
      } finally {
        findInFlight.current = false;
        setFindBusy(false);
      }
    },
    [plan?.setup_run_id, plan?.subnet, subnet, ignoredMacs],
  );

  useEffect(() => {
    if (
      !easyFollowActive ||
      step !== 3 ||
      step3TimedOut ||
      findDone ||
      fallbackMode ||
      findResult ||
      adopted
    )
      return;
    searchStartedAt.current = Date.now() - elapsedSec * 1000;
    void runFind();
    const stopTick = startPoll(() => {
      const next = Math.floor((Date.now() - searchStartedAt.current) / 1000);
      setElapsedSec(next);
    }, 1000);
    const stopFind = startPoll(() => {
      const sec = Math.floor((Date.now() - searchStartedAt.current) / 1000);
      if (sec < FIND_TIMEOUT_SEC) void runFind();
    }, FIND_POLL_INTERVAL_MS);
    return () => {
      stopTick();
      stopFind();
    };
    // Intentionally reset timers when entering/restarting active Step 3 polling.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [easyFollowActive, step, step3TimedOut, findDone, fallbackMode, findResult, adopted, runFind]);

  async function adoptDevice(foundDevice: FirstContactFoundDevice, keepExisting = false) {
    if (!plan?.setup_run_id) return;
    setAdoptBusy(true);
    setError("");
    setReAdoptOffer(null);
    try {
      const dev = await post<FirstContactAdoptResult>("/api/first-contact/adopt", {
        setup_run_id: plan.setup_run_id,
        mac: foundDevice.mac,
        ...(keepExisting ? { keep_existing: true } : {}),
      });
      // Always show the result screen: it offers to set the root password of a fresh device.
      setAdopted({ device: dev, found: foundDevice, warning: dev.warning });
    } catch (e) {
      if ((e as { code?: string }).code === "device_mac_exists") setReAdoptOffer(foundDevice);
      setError(e instanceof Error ? e.message : "Could not add the device.");
    } finally {
      setAdoptBusy(false);
    }
  }

  function finishAdopted() {
    if (!adopted) return;
    if (onAdopted) onAdopted(adopted.device);
    else onReady(adopted.device.address, "access_point");
  }

  function handleClose() {
    if (adopted) {
      finishAdopted();
      return;
    }
    onClose();
  }

  // When AP-only mode is active and the initial plan is still loading, wait before choosing
  // between the 4-step easy flow and the classic 3-step cards so the form never flashes.
  if (apOnly && !plan) {
    return (
      <FlowShell
        eyebrow="NEW ACCESS POINT"
        title="Add a new access point"
        subtitle="Checking your network setup."
        art={<DeviceArt kind="ap-desk" size={72} />}
        steps={[...EASY_STEPS]}
        step={1}
        onClose={onClose}
      >
        {error ? (
          <>
            <Callout tone="warn">{error}</Callout>
            <div className="modal-actions">
              <Button onClick={onClose}>Cancel</Button>
              <Button variant="primary" busy={busy} onClick={() => void build()}>
                Try again
              </Button>
            </div>
          </>
        ) : (
          <Skeleton rows={4} label="Loading setup steps" />
        )}
      </FlowShell>
    );
  }

  if (easyFollowActive && plan) {
    const disconnect = computeDisconnectPlan(plan.pc_needs_disconnect, overlapAnswer, secondPortOk);
    const visibleFound = filterVisibleFound(findResult?.found ?? [], ignoredMacs);
    const activeFallback = fallbackMode ?? findResult?.fallback ?? null;

    return (
      <FlowShell
        eyebrow="NEW ACCESS POINT"
        title="Add a new access point"
        subtitle="Prepare a brand-new OpenWrt device in four steps, then plug it into your router."
        art={<DeviceArt kind="ap-desk" size={72} />}
        steps={[...EASY_STEPS]}
        step={activeFallback === "need_subnet" ? 3 : step}
        dirty={step > 1 && !adopted}
        footer="OpenManage only prepares the new device's address so your router can adopt it safely."
        onClose={handleClose}
      >
        {step === 1 && (
          <EasyApStep1
            plan={plan}
            simple={simple}
            addressMode={addressMode}
            onAddressModeChange={(m) => void switchAddressMode(m)}
            disconnect={disconnect}
            overlapAnswer={overlapAnswer}
            onOverlapAnswer={setOverlapAnswer}
            secondPortOk={secondPortOk}
            onSecondPortChange={setSecondPortOk}
            version={version}
            onVersionChange={setVersion}
            onWayChange={setWay}
            busy={busy}
            error={error}
            onClose={onClose}
            onNext={() => {
              setError("");
              setStep(2);
            }}
          />
        )}
        {step === 2 && (
          <EasyApStep2
            disconnect={disconnect}
            secondPortOk={secondPortOk}
            way={way}
            onBack={() => setStep(1)}
            onNext={() => {
              setError("");
              setFindResult(null);
              setFindDone(false);
              setFallbackMode(null);
              setElapsedSec(0);
              searchStartedAt.current = Date.now();
              setStep(3);
            }}
          />
        )}
        {step === 3 && !activeFallback && (
          <EasyApStep3
            plan={plan}
            disconnect={disconnect}
            elapsedSec={elapsedSec}
            findBusy={findBusy}
            findDone={findDone}
            lastScanned={lastScanned}
            error={error}
            onBack={() => setStep(2)}
            onCheckNow={() => void runFind()}
            onRetrySearch={() => {
              setError("");
              setFindResult(null);
              setFindDone(false);
              setFallbackMode(null);
              setElapsedSec(0);
              searchStartedAt.current = Date.now();
            }}
            onFallbackManual={() => {
              setError("");
              setFallbackMode("need_subnet");
              setStep(3);
            }}
            scannedSubnet={scannedSubnet}
          />
        )}
        {(step === 4 || (step === 3 && activeFallback)) && (
          <EasyApStep4
            plan={plan}
            simple={simple}
            found={visibleFound}
            selectedMac={selectedMac}
            onSelectMac={setSelectedMac}
            fallbackMode={activeFallback}
            subnetInput={subnetPrompt}
            onSubnetInputChange={setSubnetPrompt}
            onSubmitSubnet={async () => {
              const trimmed = subnetPrompt.trim();
              if (!trimmed) return;
              setSubnet(trimmed);
              setFindResult(null);
              setFindDone(false);
              setFallbackMode(null);
              setElapsedSec(0);
              searchStartedAt.current = Date.now();
              const disposition = await runFind(trimmed);
              if (disposition === "poll" || disposition === "done_empty") {
                setStep(3);
              }
            }}
            onSwitchToTypeAddress={() => {
              setError("");
              setFallbackMode("type_address");
            }}
            findBusy={findBusy}
            adopted={adopted}
            adoptBusy={adoptBusy}
            manualAddress={manualAddress}
            onManualAddressChange={setManualAddress}
            manualAsked={asked}
            check={check}
            checkBusy={busy}
            error={error}
            scannedSubnet={scannedSubnet}
            reAdoptOffer={reAdoptOffer}
            onReAdopt={(d) => void adoptDevice(d, true)}
            onDismissReAdopt={() => {
              setReAdoptOffer(null);
              setError("");
            }}
            onAdopt={(d) => void adoptDevice(d)}
            onRejectOne={(mac) => {
              setIgnoredMacs((prev) => [...prev, mac]);
              setFindResult(null);
              setFindDone(false);
              setFallbackMode(null);
              setError("");
              setElapsedSec(0);
              searchStartedAt.current = Date.now();
              setStep(3);
            }}
            onRejectAll={(macs) => {
              setIgnoredMacs((prev) => [...prev, ...macs]);
              setFindResult(null);
              setFindDone(false);
              setFallbackMode(null);
              setSelectedMac("");
              setError("");
              setElapsedSec(0);
              searchStartedAt.current = Date.now();
              setStep(3);
            }}
            onManualCheck={() => {
              setAsked(true);
              void runCheck(manualAddress.trim());
            }}
            onManualReady={() => onReady(manualAddress.trim(), "access_point")}
            onBackToSearch={() => {
              setError("");
              setFindResult(null);
              setFindDone(false);
              setFallbackMode(null);
              setElapsedSec(0);
              searchStartedAt.current = Date.now();
              setStep(3);
            }}
            onFinishAdopted={finishAdopted}
          />
        )}
      </FlowShell>
    );
  }

  const luci = plan?.luci_paths.find((p) => p.version === version) ?? plan?.luci_paths[0];
  const skip = plan && !plan.needs_command;
  const steps = ["Questions", "Run it on the device", "Check"];
  return (
    <FlowShell
      eyebrow="NEW DEVICE"
      title="Prepare a new device"
      subtitle="Give a brand-new OpenWrt device its own address before it joins your network."
      art={<DeviceArt kind={role === "router" ? "router" : "ap-desk"} size={72} />}
      steps={steps}
      step={step}
      dirty={step > 1}
      onClose={onClose}
    >
      {step === 1 && (
        <>
          {easyUnlocked && !simple && (
            <AddressModeChoice
              addressMode={addressMode}
              busy={busy}
              onChange={(m) => void switchAddressMode(m)}
            />
          )}
          <Field label="What is it?">
            <Segmented
              label="Device kind"
              value={role}
              onChange={setRole}
              options={[
                { value: "ap", label: "Access point" },
                { value: "router", label: "Router" },
              ]}
            />
          </Field>
          {plan && plan.subnets.length > 1 && role === "ap" && (
            <Field label="Which network?">
              <Select
                value={subnet}
                onChange={(v) => {
                  setSubnet(v);
                  setAddress("");
                }}
                options={plan.subnets.map((s) => ({ value: s, label: s }))}
                ariaLabel="Network"
              />
            </Field>
          )}
          <Field
            label="Address for the new device"
            help={
              role === "ap"
                ? "Picked from your address plan: free, and outside the range your router hands out. Change it if you like."
                : "A fresh router stays at 192.168.1.1 unless you type another address."
            }
          >
            <TextInput value={address} onChange={setAddress} placeholder="192.168.1.20" />
          </Field>
          {role === "ap" && error && !plan && (
            <Field label="Your router's address" help="OpenManage does not know your network yet.">
              <TextInput value={gateway} onChange={setGateway} placeholder="192.168.1.1" />
            </Field>
          )}
          {error && <Callout tone="warn">{error}</Callout>}
          <div className="modal-actions">
            <Button onClick={onClose}>Cancel</Button>
            <Button
              variant="primary"
              busy={busy}
              disabled={!address}
              onClick={async () => {
                const p = await build();
                if (p) setStep(p.needs_command ? 2 : 3);
              }}
            >
              Next
            </Button>
          </div>
        </>
      )}
      {step === 2 && plan && (
        <>
          <Callout tone="info" title="Order">
            Connect the new device by cable to this PC only. Do not plug it into your network yet.
          </Callout>
          {plan.pc_warning && (
            <Callout tone="warn" title="Leave your home network first">
              Your home network uses the same range as a new device (192.168.1.x). Turn this PC's
              Wi-Fi off, or unplug its home cable, while it is cabled to the new device. Join your
              network again after step 4.
            </Callout>
          )}
          <Tabs
            label="How to run it"
            value={way}
            onChange={setWay}
            items={[
              { key: "command", label: "Command" },
              { key: "web", label: "In the device web page" },
            ]}
          />
          {way === "command" ? (
            <ol className="prep-steps">
              <li>Open a terminal on this PC (Windows: PowerShell. Mac and Linux: Terminal).</li>
              <li>
                Paste this one line and press Enter. If it asks to continue connecting, type yes. If
                it asks for a password, just press Enter: a new device has none.
                <CopyBlock text={plan.ssh_command ?? ""} label="Command" />
              </li>
              <li>Wait until the terminal says the connection closed.</li>
              <li>
                Unplug the device from this PC and plug it into your network. Wait two minutes.
              </li>
            </ol>
          ) : (
            <>
              <Field label="OpenWrt version on the device (shown at the bottom of its web page)">
                <Select
                  value={luci?.version ?? version}
                  onChange={setVersion}
                  options={plan.luci_paths.map((p) => ({ value: p.version, label: p.version }))}
                  ariaLabel="OpenWrt version"
                />
              </Field>
              {luci && !luci.verified && (
                <Callout tone="info">
                  This path has not been checked on a real {luci.version} device yet. If the menu
                  looks different, use the Command way.
                </Callout>
              )}
              <ol className="prep-steps">
                <li>
                  Copy these lines.
                  <CopyBlock text={plan.block ?? ""} label="Lines to paste" />
                </li>
                {luci?.steps.map((s) => (
                  <li key={s}>{s}</li>
                ))}
                <li>
                  <LuciStartupShots />
                </li>
                <li>
                  Unplug the device from this PC and plug it into your network. Then open the same
                  box again, delete the lines you pasted, and click Submit.
                </li>
              </ol>
            </>
          )}
          <Disclosure title="Prepared it but changed your mind?">
            <p>
              This puts a device that was prepared but never added back to its factory address.
              Cable it to this PC only, then run:
            </p>
            <CopyBlock text={plan.undo_command} label="Undo command" />
          </Disclosure>
          <div className="modal-actions">
            <Button onClick={() => setStep(1)}>Back</Button>
            <Button variant="primary" onClick={() => setStep(3)}>
              I did this
            </Button>
          </div>
        </>
      )}
      {step === 3 && plan && (
        <>
          {skip ? (
            <Callout tone="info" title="Nothing to run">
              {plan?.notes[0] ?? "This device can stay at its factory address."}
            </Callout>
          ) : (
            <p>
              Now OpenManage asks whether the device answers at <b>{plan?.address ?? address}</b>.
            </p>
          )}
          {check && (
            <ul className="prep-check">
              {check.steps.map((s) => (
                <li key={s.key} className={s.ok ? "ok" : "bad"}>
                  <b>{s.ok ? "Done: " : "Not yet: "}</b>
                  {s.label}
                  {!s.ok && s.reason && <div>{s.reason}</div>}
                </li>
              ))}
            </ul>
          )}
          {error && <Callout tone="warn">{error}</Callout>}
          <div className="modal-actions">
            <Button onClick={() => setStep(skip ? 1 : 2)}>Back</Button>
            {!skip && (
              <Button
                busy={busy}
                onClick={() => {
                  setAsked(true);
                  void runCheck();
                }}
              >
                {asked ? "Check again" : "Check"}
              </Button>
            )}
            <Button
              variant="primary"
              disabled={!skip && !check?.ok}
              onClick={() =>
                onReady(plan?.address ?? address, role === "router" ? "router" : "access_point")
              }
            >
              Add this device
            </Button>
          </div>
        </>
      )}
    </FlowShell>
  );
}
