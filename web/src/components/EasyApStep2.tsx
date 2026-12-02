import {
  EXPECTED_TERMINAL_OUTPUT,
  buildStep2Instructions,
  type DisconnectPlan,
} from "./firstContactHelpers";
import { Button, Callout } from "./ui";

export default function EasyApStep2({
  disconnect,
  secondPortOk,
  way,
  onBack,
  onNext,
}: {
  disconnect: DisconnectPlan;
  secondPortOk: boolean;
  way: "command" | "web";
  onBack: () => void;
  onNext: () => void;
}) {
  const instructions = buildStep2Instructions({
    subnetOverlaps: disconnect.subnetOverlaps,
    secondPortOk,
    way,
  });

  return (
    <>
      <h3 className="easy-step-title">Cable your PC to the new device and run it</h3>

      <ol className="prep-steps">
        {instructions.map((item) => (
          <li key={item}>{item}</li>
        ))}
      </ol>

      <Callout tone="ok" title="What success looks like">
        <div className="easy-expected-wrap">
          <span>Wait until it prints:</span>
          <code className="easy-expected-out">{EXPECTED_TERMINAL_OUTPUT}</code>
        </div>
      </Callout>

      <div className="modal-actions">
        <Button onClick={onBack}>Back</Button>
        <Button variant="primary" onClick={onNext}>
          I ran it
        </Button>
      </div>
    </>
  );
}
