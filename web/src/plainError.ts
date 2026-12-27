// Simple mode shows plain sentences instead of the server's technical error text.
// One place maps them; apiFetch applies it to every failed JSON answer.
let simpleMode = false;
export function setPlainErrors(on: boolean) {
  simpleMode = on;
}

const unreachable = "OpenManage could not reach this device. Check it is on and try again.";
const rules: [RegExp, string][] = [
  [
    /(encryption key|ENCRYPTION_KEY) (is not configured|to be configured)/i,
    "OpenManage has no encryption key it can use, so it cannot manage devices. On the server, set OPENMANAGE_ENCRYPTION_KEY to your saved key and restart. On a new install, make one with: openssl rand -base64 32",
  ],
  [
    /encryption key|SSH (operations|enrollment) (are|is) disabled/i,
    "OpenManage is not fully set up to manage devices. Ask whoever runs OpenManage to check its setup.",
  ],
  [
    /stored SSH credential/i,
    "OpenManage cannot use the saved login for this device. Ask whoever runs OpenManage, or add the device again.",
  ],
  [
    /UCI configuration export|current settings from the device/i,
    "The device did not give its settings. Try again.",
  ],
  [
    /pinned host-key verification failed/i,
    "The device answered but did not let OpenManage sign in. It may have been reset, or its SSH key removed. Remove the device and add it again.",
  ],
  [/ssh|rpcd/i, unreachable],
  [/\buci\b/i, "The device could not apply that. Nothing was changed. Try again."],
];

// plainError returns msg unchanged outside simple mode or when it has no technical words.
export function plainError(msg: string): string {
  if (!simpleMode || !msg) return msg;
  for (const [re, plain] of rules) if (re.test(msg)) return plain;
  return msg;
}
