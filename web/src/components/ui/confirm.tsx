import { useState } from "react";
import type { ReactNode } from "react";
import { Button, Modal } from "./kit";

export type ConfirmOptions = {
  title: string;
  body: ReactNode;
  confirmLabel: string;
  danger?: boolean;
};

export function ConfirmDialog({
  title,
  body,
  confirmLabel,
  danger = false,
  onConfirm,
  onCancel,
}: ConfirmOptions & { onConfirm: () => void; onCancel: () => void }) {
  return (
    <Modal confirm title={title} onClose={onCancel}>
      <div className="ui-stack">
        <p>{body}</p>
        <div className="ui-confirm-actions">
          <Button onClick={onCancel}>Cancel</Button>
          <Button variant={danger ? "danger" : "primary"} onClick={onConfirm}>
            {confirmLabel}
          </Button>
        </div>
      </div>
    </Modal>
  );
}

// Promise-based confirm for destructive actions. Render `dialog` in the component; call
// `await confirm({...})` where window.confirm used to be.
export function useConfirm() {
  const [request, setRequest] = useState<
    (ConfirmOptions & { resolve: (value: boolean) => void }) | null
  >(null);
  function confirm(options: ConfirmOptions) {
    return new Promise<boolean>((resolve) => setRequest({ ...options, resolve }));
  }
  function close(value: boolean) {
    request?.resolve(value);
    setRequest(null);
  }
  const dialog = request ? (
    <ConfirmDialog {...request} onConfirm={() => close(true)} onCancel={() => close(false)} />
  ) : null;
  return { confirm, dialog };
}
