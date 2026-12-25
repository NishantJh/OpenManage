import { useEffect, useState } from "react";
import { Button, Callout } from "../ui";
import { apiJSON } from "../../api";
import { runWifiSwapJob, sentence } from "./wifiSwapJob";
import { navigate } from "../../nav";
import { wpadOfferFor } from "./wpadAtAddState";
import type { Device, WifiPackagePreview } from "../../types";

// The build every new wireless device gets, so a mesh or roaming switch never comes up later.
const DEFAULT_BUILD = "wpad-mesh-openssl";

// PS0: right after an access point is added, OpenManage reads its Wi-Fi software (read-only). A
// device that already runs a full wpad-mesh-* build is left alone, keeping its library. Otherwise
// one button installs the full build, if there is room; if there is not, the user is told in plain
// words and nothing changes. Nothing is asked about packages, and nothing starts without the click.
export default function WpadAtAdd({ device }: { device: Device }) {
  const router = device.role === "router";
  const [state, setState] = useState<
      "checking" | "none" | "offer" | "nospace" | "wifioff" | "blocked" | "busy" | "done"
    >("checking"),
    [error, setError] = useState(""),
    [step, setStep] = useState(""),
    [blocker, setBlocker] = useState(""),
    [noInternet, setNoInternet] = useState(false),
    [recheck, setRecheck] = useState(0);

  useEffect(() => {
    let live = true;
    (async () => {
      try {
        const base = "/api/devices/" + device.id + "/wifi-package";
        const p = await apiJSON<WifiPackagePreview>(
          base + "?target=" + DEFAULT_BUILD,
          "GET",
          undefined,
          "",
        );
        if (!live) return;
        const o = wpadOfferFor(p);
        setBlocker(o.blocker);
        setNoInternet(Boolean(o.noInternet));
        setState(o.state);
      } catch {
        if (live) setState("none"); // unreadable device: say nothing, never block adding
      }
    })();
    return () => {
      live = false;
    };
  }, [device.id, recheck]);

  async function install() {
    setState("busy");
    setError("");
    setStep("starting");
    try {
      const problem = await runWifiSwapJob(device.id, DEFAULT_BUILD, setStep);
      if (problem) {
        setError(problem);
        setState("offer");
      } else setState("done");
    } catch (e) {
      setError(sentence(e instanceof Error ? e.message : "Could not update the Wi-Fi software"));
      setState("offer");
    }
  }

  if (state === "checking" || state === "none") return null;
  if (state === "nospace")
    return (
      <Callout tone="info" title="Wi-Fi software">
        There is not enough free space on this device for the full Wi-Fi software, so Wi-Fi links
        and some roaming extras will not be available on it. Nothing was changed.
      </Callout>
    );
  if (state === "wifioff")
    return (
      <Callout tone="info" title="Wi-Fi software">
        Wi-Fi is not turned on for this device yet. Turn Wi-Fi on first, then install the full Wi-Fi
        software.{" "}
        <a
          href={"/settings/" + encodeURIComponent(device.id) + "?page=wireless"}
          onClick={(e) => {
            if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
            e.preventDefault();
            navigate("/settings/" + encodeURIComponent(device.id) + "?page=wireless");
          }}
        >
          Open Wireless settings
        </a>
      </Callout>
    );
  if (state === "blocked")
    return (
      <Callout tone="info" title="Wi-Fi software">
        The full Wi-Fi software cannot be installed on this device right now:{" "}
        {noInternet
          ? "the device could not reach the package servers. It may have no internet."
          : sentence(blocker)}{" "}
        Nothing was changed.
        <div className="mesh-retry-row">
          <Button
            size="sm"
            onClick={() => {
              setState("checking");
              setRecheck((n) => n + 1);
            }}
          >
            Check again
          </Button>
        </div>
      </Callout>
    );
  if (state === "done")
    return (
      <Callout tone="ok" title="Wi-Fi software">
        The full Wi-Fi software is installed. Mesh links and roaming extras can be used on this
        device.
      </Callout>
    );
  return (
    <>
      {error && (
        <Callout tone="error" title="The Wi-Fi software was not installed">
          {error} Use Try again when that is fixed.
        </Callout>
      )}
      <Callout tone="info" title="Install the full Wi-Fi software">
        So Wi-Fi links and roaming extras work later, this device should have the full Wi-Fi
        software. There is enough room. Wi-Fi restarts for a short time
        {router ? "; the internet connection is not changed" : ""}. The old software is saved and
        put back if anything goes wrong.
        {state === "busy" && (
          <div role="status" className="muted">
            Working: {step || "starting"}. This can take a few minutes. Keep this page open.
          </div>
        )}
        <div className="mesh-retry-row">
          <Button
            busy={state === "busy"}
            size="sm"
            onClick={() => install()}
            disabled={state === "busy"}
          >
            {state === "busy" ? "Installing…" : error ? "Try again" : "Install now"}
          </Button>
        </div>
      </Callout>
    </>
  );
}
