import { useNetworkState } from "../networkState";
import { userFactText } from "../stateRefresh";

// "Set by sam, 3 Nov." under a value the user typed (docs/device-data.md 8.2 rule 6). Renders
// nothing when the value was not entered by hand.
export default function UserFactLine({ kind, id }: { kind: string; id: string }) {
  const { state } = useNetworkState();
  const text = userFactText(state?.user_facts, kind, id);
  return text ? <small className="muted">{text}</small> : null;
}
