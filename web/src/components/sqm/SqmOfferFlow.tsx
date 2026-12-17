import { useEffect, useRef, useState } from "react";
import type { Device, SqmApplyResponse, SqmOfferState, SqmSpeedTest } from "../../types";
import { Button, Callout, FlowShell, Segmented } from "../ui";
import { DeviceArt, artKind } from "../ui/DeviceArt";
import SqmOfferPreview from "./SqmOfferPreview";
import SqmOfferResult from "./SqmOfferResult";
import {
  isAlreadySmooth,
  latencyGrade,
  postSqmApply,
  postSqmSpeedTest,
  runSpeedTestAndPreview,
  undoSqmApply,
} from "./sqmHelpers";

export type MeteredChoice = "no" | "yes";

export type SqmOfferFlowProps = {
  router: Device;
  initialState: SqmOfferState;
  initialStep?: 1 | 2 | 3 | 4;
  initialMetered?: MeteredChoice;
  initialBeforeSpeed?: SqmSpeedTest | null;
  initialAfterSpeed?: SqmSpeedTest | null;
  initialApplyResult?: SqmApplyResponse | null;
  initialDetailsOpen?: boolean;
  onApplied: (nextState: SqmOfferState) => void;
  onClose: () => void;
};

const FLOW_STEPS = ["Data check", "Speed test", "Review plan", "Result"];

export default function SqmOfferFlow({
  router,
  initialState,
  initialStep = 1,
  initialMetered,
  initialBeforeSpeed = null,
  initialAfterSpeed = null,
  initialApplyResult = null,
  initialDetailsOpen = false,
  onApplied,
  onClose,
}: SqmOfferFlowProps) {
  const [step, setStep] = useState<1 | 2 | 3 | 4>(initialStep);
  const [state, setState] = useState<SqmOfferState>(initialState);
  const [meteredChoice, setMeteredChoice] = useState<MeteredChoice>(
    initialMetered ?? (initialState.speed?.metered ? "yes" : "no"),
  );
  const [testing, setTesting] = useState(false);
  const [elapsedSec, setElapsedSec] = useState(0);
  const [progressValue, setProgressValue] = useState(10);
  const [speedError, setSpeedError] = useState("");
  const [beforeSpeed, setBeforeSpeed] = useState<SqmSpeedTest | null>(
    initialBeforeSpeed ?? initialState.speed ?? null,
  );
  const [offloadAck, setOffloadAck] = useState(true);
  const [disconnectAck, setDisconnectAck] = useState(false);
  const [applyBusy, setApplyBusy] = useState(false);
  const [applyError, setApplyError] = useState("");
  const [applyResult, setApplyResult] = useState<SqmApplyResponse | null>(initialApplyResult);
  const [afterBusy, setAfterBusy] = useState(false);
  const [afterProgress, setAfterProgress] = useState(15);
  const [afterSpeed, setAfterSpeed] = useState<SqmSpeedTest | null>(initialAfterSpeed);
  const [afterError, setAfterError] = useState("");
  const [undoBusy, setUndoBusy] = useState(false);
  const [undoError, setUndoError] = useState("");
  const [undone, setUndone] = useState(false);
  const [forceOn, setForceOn] = useState(false);
  const testAbortRef = useRef<AbortController | null>(null);
  const afterAbortRef = useRef<AbortController | null>(null);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      testAbortRef.current?.abort();
      afterAbortRef.current?.abort();
    };
  }, []);

  useEffect(() => {
    if (!testing && !afterBusy) return;
    const expectedMs = meteredChoice === "yes" ? 7000 : 30000;
    const started = Date.now();
    const timer = setInterval(() => {
      const elapsed = Date.now() - started;
      const pct = Math.min(92, Math.round(8 + (elapsed / expectedMs) * 84));
      if (testing) {
        setElapsedSec(Math.max(1, Math.round(elapsed / 1000)));
        setProgressValue(pct);
      }
      if (afterBusy) {
        setAfterProgress(pct);
      }
    }, 350);
    return () => clearInterval(timer);
  }, [testing, afterBusy, meteredChoice]);

  async function startSpeedTest() {
    testAbortRef.current?.abort();
    const controller = new AbortController();
    testAbortRef.current = controller;
    setStep(2);
    setTesting(true);
    setElapsedSec(0);
    setProgressValue(8);
    setSpeedError("");
    const isMetered = meteredChoice === "yes";
    try {
      const { speed, preview } = await runSpeedTestAndPreview(
        router.id,
        isMetered,
        controller.signal,
      );
      if (!mountedRef.current || controller.signal.aborted) return;
      setBeforeSpeed(speed);
      setState(preview);
      setProgressValue(100);
      setTesting(false);
      setApplyError("");
      setDisconnectAck(false);
      setOffloadAck(true);
      setStep(3);
    } catch (e) {
      if (!mountedRef.current || controller.signal.aborted) return;
      setTesting(false);
      setSpeedError(e instanceof Error ? e.message : "The speed test did not finish.");
    }
  }

  function cancelSpeedTest() {
    testAbortRef.current?.abort();
    setTesting(false);
    setSpeedError("");
    setStep(1);
  }

  async function runAfterCheck() {
    afterAbortRef.current?.abort();
    const controller = new AbortController();
    afterAbortRef.current = controller;
    setAfterBusy(true);
    setAfterError("");
    setAfterProgress(15);
    try {
      const res = await postSqmSpeedTest(router.id, false, controller.signal);
      if (!mountedRef.current || controller.signal.aborted) return;
      setAfterSpeed(res.speed);
      setState(res.state);
      setAfterProgress(100);
      setAfterBusy(false);
    } catch (e) {
      if (!mountedRef.current || controller.signal.aborted) return;
      setAfterBusy(false);
      setAfterError(e instanceof Error ? e.message : "Could not run the after check.");
    }
  }

  async function handleApply(confirmLowRate = false) {
    setApplyBusy(true);
    setApplyError("");
    const isMetered = meteredChoice === "yes";
    try {
      const apply = await postSqmApply(router.id, disconnectAck, confirmLowRate);
      if (!mountedRef.current) return;
      setApplyBusy(false);
      if (apply.status !== "applied") {
        setApplyError(
          apply.detail || "Could not apply settings; your router kept its previous config.",
        );
        return;
      }
      setApplyResult(apply);
      setStep(4);
      onApplied(state);
      if (!isMetered) {
        void runAfterCheck();
      } else {
        setAfterSpeed(null);
        setAfterError("");
        setAfterBusy(false);
      }
    } catch (e) {
      if (!mountedRef.current) return;
      setApplyBusy(false);
      setApplyError(e instanceof Error ? e.message : "Could not turn on smooth internet.");
    }
  }

  async function handleUndo() {
    const changeId = applyResult?.change_id;
    if (!changeId) return;
    setUndoBusy(true);
    setUndoError("");
    try {
      await undoSqmApply(router.id, changeId);
      if (!mountedRef.current) return;
      setUndone(true);
      onApplied(state);
    } catch (e) {
      if (!mountedRef.current) return;
      setUndoError(e instanceof Error ? e.message : "Could not turn smooth internet off.");
    } finally {
      if (mountedRef.current) setUndoBusy(false);
    }
  }

  function handleSkipAfter() {
    afterAbortRef.current?.abort();
    setAfterBusy(false);
  }

  const isMetered = meteredChoice === "yes";
  // A busy link that already stays smooth has nothing to fix: do not offer the change.
  const alreadySmooth = step === 3 && !forceOn && isAlreadySmooth(beforeSpeed);

  return (
    <FlowShell
      eyebrow="SMOOTH INTERNET"
      title="Keep your internet smooth"
      subtitle={router.name}
      art={<DeviceArt kind={artKind(router.role, router.model)} size={72} />}
      steps={FLOW_STEPS}
      step={step}
      dirty={step === 2 || step === 3}
      footer={
        step < 4
          ? "Nothing on your router changes until you confirm the plan."
          : "You can change these speed limits later in router Settings."
      }
      onClose={onClose}
    >
      {step === 1 && (
        <div className="sqm-step-body">
          <h3>Is your internet limited by data?</h3>
          <p className="muted">
            The speed test runs on {router.name} itself, against a public speed server, so it
            measures the line {router.name} uses. If {router.name} cannot run it, the app host does,
            and then it must connect to {router.name} by cable, not Wi-Fi.
          </p>

          <Segmented
            label="Is your internet limited by data?"
            value={meteredChoice}
            onChange={setMeteredChoice}
            options={[
              { value: "no", label: "No, unlimited" },
              { value: "yes", label: "Yes, limited by data" },
            ]}
          />

          {isMetered ? (
            <Callout tone="info">
              Metered connection: one capped run, no schedule. Repeated background tests and heavy
              loaded checks stay off.
            </Callout>
          ) : (
            <p className="muted">
              Runs a full speed and busy-link check (about 30 seconds) so we can score lag before
              and after.
            </p>
          )}

          <div className="modal-actions">
            <Button onClick={onClose}>Cancel</Button>
            <Button variant="primary" onClick={() => void startSpeedTest()}>
              Start speed test
            </Button>
          </div>
        </div>
      )}

      {step === 2 && (
        <div className="sqm-step-body">
          <h3>
            {isMetered
              ? "Running short data-capped speed test"
              : "Running speed test (about 30 seconds)"}
          </h3>
          <p className="muted">
            {isMetered
              ? "Using one capped run with no schedule. Stay on this screen until it finishes."
              : "Measuring speed and lag under load on your router. Nothing is installed on your phone or PC."}
          </p>

          {!speedError && (
            <>
              <progress
                className="sqm-progress"
                value={progressValue}
                max={100}
                aria-label="Speed test progress"
              />
              <p className="sqm-progress-status muted" role="status">
                {isMetered
                  ? `Capped run in progress… ${elapsedSec}s`
                  : `Testing speed and lag… ${elapsedSec}s of about 30s`}
              </p>
            </>
          )}

          {speedError && <Callout tone="error">{speedError}</Callout>}

          <div className="modal-actions">
            <Button onClick={cancelSpeedTest}>Back</Button>
            {speedError && (
              <Button variant="primary" onClick={() => void startSpeedTest()}>
                Try again
              </Button>
            )}
          </div>
        </div>
      )}

      {step === 3 && beforeSpeed?.shaped && (
        <div className="sqm-step-body">
          <Callout tone="info">
            This test ran while smart queue was on, so it read the capped rate. Turn smart queue off
            to measure the real line speed.
          </Callout>
        </div>
      )}

      {alreadySmooth && beforeSpeed && (
        <div className="sqm-step-body">
          <Callout tone="ok" title="Your internet already stays smooth">
            Under a busy link the lag rose only{" "}
            {latencyGrade(beforeSpeed.idle_ms, beforeSpeed.loaded_ms).increase_ms} ms (Grade A).
            Turning on smooth internet would only lower your top speed, so we left your router
            alone.
          </Callout>
          <div className="modal-actions">
            <Button onClick={() => setForceOn(true)}>Turn it on anyway</Button>
            <Button variant="primary" onClick={onClose}>
              Done
            </Button>
          </div>
        </div>
      )}

      {step === 3 && !alreadySmooth && (
        <>
          <SqmOfferPreview
            routerName={router.name}
            state={state}
            offloadAck={offloadAck}
            disconnectAck={disconnectAck}
            applyBusy={applyBusy}
            applyError={applyError}
            initialDetailsOpen={initialDetailsOpen}
            onOffloadAckChange={setOffloadAck}
            onDisconnectAckChange={setDisconnectAck}
            onBack={() => setStep(1)}
            onApply={() => void handleApply(false)}
          />
          {applyError.toLowerCase().includes("below half") && (
            <div className="modal-actions">
              <Button
                variant="primary"
                busy={applyBusy}
                disabled={applyBusy || !disconnectAck}
                onClick={() => void handleApply(true)}
              >
                Confirm lower rate and apply
              </Button>
            </div>
          )}
        </>
      )}

      {step === 4 && (
        <SqmOfferResult
          routerName={router.name}
          metered={isMetered}
          beforeSpeed={beforeSpeed}
          afterSpeed={afterSpeed}
          afterBusy={afterBusy}
          afterProgress={afterProgress}
          afterError={afterError}
          state={state}
          applyResult={applyResult}
          initialDetailsOpen={initialDetailsOpen}
          onSkipAfter={handleSkipAfter}
          onRetryAfter={() => void runAfterCheck()}
          onDone={onClose}
          onUndo={() => void handleUndo()}
          undoBusy={undoBusy}
          undoError={undoError}
          undone={undone}
        />
      )}
    </FlowShell>
  );
}
