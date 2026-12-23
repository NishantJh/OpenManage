// Plain words for the Access card (L11). A test keeps UCI and file names out of them.
export const ACCESS_WORDS = {
  keysTitle: "Keys that can sign in",
  keysSubtitle:
    "Computers with one of these keys can sign in to this device without a password. OpenManage's own key stays.",
  ownKey: "Used by OpenManage",
  addTitle: "Add a key",
  addHelp: "Paste a public key, one line. It starts with ssh-ed25519, ssh-rsa or ecdsa-sha2.",
  removeConfirm: "Remove this key? Computers that use it can no longer sign in.",
  passwordTitle: "Device password",
  passwordSet: "A password is set.",
  passwordNone: "No password is set yet.",
  damagedTitle: "The device password file is damaged",
  damagedText:
    "The device web page cannot accept the password. Make a new password to repair it. The new one replaces the old one.",
  passwordHelp:
    "OpenManage makes a new password and shows it once. It is not saved anywhere. OpenManage keeps signing in with its own key.",
  yourPassword: "Your OpenManage password",
  typeName: "Type the device name to confirm",
  saved: "I saved it",
} as const;

export function accessWordsText(): string {
  return Object.values(ACCESS_WORDS).join(" ");
}

export function shortFingerprint(fp: string): string {
  return fp.length > 24 ? `${fp.slice(0, 18)}…${fp.slice(-4)}` : fp;
}
