import { AlertTriangle, ListChecks } from "lucide-react";
import type { NetworkSwitchInstruction, NetworkSwitchRecipe } from "../../types";
import { Callout, Card, Disclosure, StatusPill } from "../ui";

type Props = {
  recipes?: NetworkSwitchRecipe[];
  switches?: NetworkSwitchInstruction[];
  onOpenPathTest?: () => void;
};

// Shows manual switch steps as an explicit untested Horaco / SST-WTG4E2S recipe.
// OpenManage never configures managed switches automatically.
export default function HoracoSwitchRecipe({ recipes, switches, onOpenPathTest }: Props) {
  const hasRecipes = (recipes?.length ?? 0) > 0;
  const hasSwitches = (switches?.length ?? 0) > 0;
  if (!hasRecipes && !hasSwitches) return null;

  return (
    <Card
      icon={<ListChecks size={18} />}
      title="Switch checklist (untested Horaco recipe)"
      tone="amber"
      subtitle="OpenManage never writes to a managed switch. Follow these steps by hand on the switch, then verify with Path test before saving."
    >
      <Callout tone="warn" title="Untested recipe — do not press Save yet">
        Real Horaco / SST-WTG4E2S switch behavior has not been verified in hardware tests. Apply in
        switch memory only, run Path test (V3) across the port, and press Save only after the test
        passes. Never tag VLAN 1 unless your switch explicitly keeps management reachable.
      </Callout>

      {recipes?.map((r) => (
        <div key={r.name} className="network-plan-switch">
          <div className="ui-controls-row">
            <b>{r.name}</b>
            {r.address && <span className="muted">({r.address})</span>}
            <StatusPill tone="warn">
              <AlertTriangle size={12} /> {r.untested ? "Untested recipe" : "Verified"}
            </StatusPill>
          </div>
          <p className="muted">{r.warning}</p>
          <ol>
            {r.steps.map((step) => (
              <li key={step}>{step}</li>
            ))}
          </ol>
        </div>
      ))}

      {hasSwitches && (
        <Disclosure title={`Per-AP port summary (${switches!.length})`}>
          {switches!.map((s) => (
            <div key={s.device_id} className="network-plan-switch">
              <b>{s.device_name}</b>
              <ol>
                {s.steps.map((step) => (
                  <li key={step}>{step}</li>
                ))}
              </ol>
            </div>
          ))}
        </Disclosure>
      )}

      {onOpenPathTest && (
        <p className="muted">
          Next: open the Path test tab to verify tagged frames reach each access point before saving
          the switch configuration.
        </p>
      )}
    </Card>
  );
}
