import { BottomSheet } from "./BottomSheet";
import { shortcutList } from "../../shortcuts";

// The `?` sheet. Lists every shortcut; single keys never fire while typing in a field.
export function ShortcutSheet({ onClose }: { onClose: () => void }) {
  return (
    <BottomSheet title="Keyboard shortcuts" onClose={onClose}>
      <dl className="ui-keys">
        {shortcutList.map((s) => (
          <div key={s.keys}>
            <dt>
              <kbd>{s.keys}</kbd>
            </dt>
            <dd>{s.does}</dd>
          </div>
        ))}
      </dl>
    </BottomSheet>
  );
}
