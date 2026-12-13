import { useState } from "react";
import { ShieldCheck } from "lucide-react";
import { apiJSON } from "../../api";
import { navigate } from "../../nav";
import { Button, Callout, Card } from "../ui";

type Step = { kind: string; device_name?: string; text: string };
type Skip = { device_id: string; device_name: string; reason: string };
type GuestPlan = {
  ready: boolean;
  refusal?: string;
  conflict?: string;
  suggested_name?: string;
  alternative?: string;
  name?: string;
  vlan_id?: number;
  steps: Step[];
  skipped: Skip[];
};

// Read-only check: can this home take a separate guest network (guest VLAN)? Nothing is changed.
export default function GuestVlanCheck() {
  const [plan, setPlan] = useState<GuestPlan | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function check() {
    setBusy(true);
    setError("");
    try {
      setPlan(
        await apiJSON<GuestPlan>(
          "/api/guest-network/preview",
          "POST",
          {},
          "Could not check the guest network",
        ),
      );
    } catch (e) {
      setPlan(null);
      setError(e instanceof Error ? e.message : "Could not check the guest network");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card
      icon={<ShieldCheck size={18} />}
      title="Separate guest network (guest VLAN)"
      tone="green"
      subtitle="Check if your router and access points can keep guests apart from your home devices. Read-only: nothing is changed."
    >
      <div className="ui-stack">
        <Button variant="secondary" busy={busy} onClick={() => void check()}>
          Check my network
        </Button>
        {error && <Callout tone="error">{error}</Callout>}
        {plan && !plan.ready && (
          <Callout tone="warn" title="Not ready">
            {plan.refusal || "This network cannot take a guest VLAN yet."}
            {plan.conflict && (
              <>
                {" "}
                {plan.conflict}
                {plan.suggested_name ? ` Try the name "${plan.suggested_name}".` : ""}
              </>
            )}
          </Callout>
        )}
        {plan?.ready && (
          <>
            <Callout tone="ok" title="Ready">
              Steps OpenManage would take (in order). Set it up in Network &gt; VLAN plan with the
              Guest preset.
            </Callout>
            <ol>
              {plan.steps.map((s, i) => (
                <li key={i}>{s.text}</li>
              ))}
            </ol>
          </>
        )}
        {plan && plan.skipped.length > 0 && (
          <ul className="muted">
            {plan.skipped.map((s) => (
              <li key={s.device_id}>
                {s.device_name}: {s.reason}
              </li>
            ))}
          </ul>
        )}
        {plan?.alternative === "share" && (
          <p className="muted">
            Use the guest QR codes above for a guest network you already have.
          </p>
        )}
        {plan?.ready && (
          <Button variant="primary" onClick={() => navigate("/local-network?tab=segments")}>
            Isolate Guest Wi-Fi on its own VLAN
          </Button>
        )}
      </div>
    </Card>
  );
}
