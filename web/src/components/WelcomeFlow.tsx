import { useEffect, useState } from "react";
import { ArrowRight, Check, Plus, ShieldCheck } from "lucide-react";
import { Button, FlowShell, Illustration } from "./ui";
import { navigate } from "../nav";
import type { Role } from "../types";
import FinishSetupCard from "./FinishSetupCard";
import { WELCOME_KEY, welcomeStep } from "../welcome";

// First-run welcome (UX13), four short steps in the shared FlowShell. Every step can be skipped;
// closing returns to Home with its empty state and never blocks another page. Progress is kept
// in the browser. Step 2 opens the normal add-device form; step 3 opens the backup schedule.
const STEPS = ["Welcome", "Add a device", "Keep backups", "Done"];

// AO2 (the future router question) gets its own step slot here, after Welcome and before the
// first device. It is a comment, not UI, until the backend question exists.
export default function WelcomeFlow({
  role,
  onAdd,
  onClose,
}: {
  role: Role;
  onAdd: () => void;
  onClose: () => void;
}) {
  const [step, setStepState] = useState(() => welcomeStep(localStorage.getItem(WELCOME_KEY)));
  const setStep = (n: number) => {
    setStepState(n);
    try {
      localStorage.setItem(WELCOME_KEY, String(n));
    } catch {
      /* progress for this visit only */
    }
  };
  const finish = () => {
    try {
      localStorage.setItem(WELCOME_KEY, "done");
    } catch {
      /* closing for this visit only */
    }
    onClose();
  };
  // Embedded mode has no modal Escape handler; keep Esc working here without trapping the page.
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if (e.key === "Escape") finish();
    };
    window.addEventListener("keydown", on);
    return () => window.removeEventListener("keydown", on);
  });
  const skip = (
    <Button variant="ghost" size="sm" onClick={finish}>
      Skip
    </Button>
  );
  return (
    <FlowShell
      embedded
      title="Welcome to OpenManage"
      subtitle="A few short steps. Everything is optional, and nothing on a device changes until you say so."
      steps={STEPS}
      step={step}
      onClose={finish}
      footer="You can stop at any time. Your devices are only read."
      art={<Illustration name="setup" size={112} />}
    >
      {step === 1 && (
        <div className="welcome-step">
          <h2>What OpenManage does</h2>
          <p>
            It keeps your OpenWrt routers and access points in one place: health, Wi-Fi, backups and
            the things that need you. It reads from your devices first; changes are guided and
            confirmed.
          </p>
          <div className="welcome-actions">
            {skip}
            <Button variant="primary" icon={<ArrowRight size={15} />} onClick={() => setStep(2)}>
              Next
            </Button>
          </div>
        </div>
      )}
      {step === 2 && (
        <div className="welcome-step">
          <h2>Add your first device</h2>
          <p>
            Enter its address and sign-in once. OpenManage checks the device key, then reads it. The
            address can be the one in your router's admin page.
          </p>
          <div className="welcome-actions">
            {skip}
            <Button variant="secondary" onClick={() => setStep(3)}>
              Next
            </Button>
            <Button
              variant="primary"
              icon={<Plus size={15} />}
              onClick={() => {
                finish();
                onAdd();
              }}
            >
              Add a device
            </Button>
          </div>
        </div>
      )}
      {step === 3 && (
        <div className="welcome-step">
          <h2>Keep backups</h2>
          <p>
            A daily copy of each device's settings lets you go back after a bad change. It is one
            switch in Settings, and you can turn it off at any time.
          </p>
          <div className="welcome-actions">
            {skip}
            <Button variant="secondary" onClick={() => setStep(4)}>
              Next
            </Button>
            <Button
              variant="primary"
              icon={<ShieldCheck size={15} />}
              onClick={() => {
                finish();
                navigate("/preferences?tab=schedules");
              }}
            >
              Set up backups
            </Button>
          </div>
        </div>
      )}
      {step === 4 && (
        <div className="welcome-step">
          <h2>You are ready</h2>
          <p>
            These are the optional next steps. Each tick comes from what you have already set up.
          </p>
          <FinishSetupCard role={role} />
          <div className="welcome-actions">
            {skip}
            <Button variant="primary" icon={<Check size={15} />} onClick={finish}>
              Finish
            </Button>
          </div>
        </div>
      )}
    </FlowShell>
  );
}
