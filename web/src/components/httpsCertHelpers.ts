import type { HTTPSCertStatus } from "../types";

export function validateCustomCertForm(params: {
  certPEM: string;
  keyPEM: string;
  confirmName: string;
  deviceName: string;
}): { ok: true; payload: Record<string, unknown> } | { ok: false; error: string } {
  const { certPEM, keyPEM, confirmName, deviceName } = params;
  if (!certPEM.includes("BEGIN CERTIFICATE")) {
    return { ok: false, error: "Paste a valid PEM certificate (BEGIN CERTIFICATE)." };
  }
  if (!keyPEM.includes("BEGIN") || !keyPEM.includes("PRIVATE KEY")) {
    return { ok: false, error: "Paste a valid PEM private key (BEGIN ... PRIVATE KEY)." };
  }
  if (confirmName.trim() !== deviceName) {
    return { ok: false, error: `Type the exact device name (${deviceName}) to confirm.` };
  }
  return {
    ok: true,
    payload: {
      cert_pem: certPEM,
      key_pem: keyPEM,
      confirm_name: confirmName.trim(),
    },
  };
}

export function validateACMEForm(params: {
  enabled: boolean;
  domain: string;
  validationMethod: "webroot" | "dns";
  confirmName: string;
  status: HTTPSCertStatus;
}): { ok: true; payload: Record<string, unknown> } | { ok: false; error: string } {
  const { enabled, domain, validationMethod, confirmName, status } = params;
  if (enabled) {
    if (!status.acme_installed) {
      return { ok: false, error: "Install the acme package on the Updates tab first." };
    }
    const d = domain.trim().toLowerCase();
    if (!d || !d.includes(".") || d.endsWith(".lan") || d.endsWith(".local") || /\s|\*/.test(d)) {
      return { ok: false, error: "Enter a public DNS hostname (not .lan or an IP)." };
    }
  }
  if (confirmName.trim() !== status.device_name) {
    return { ok: false, error: `Type the exact device name (${status.device_name}) to confirm.` };
  }
  return {
    ok: true,
    payload: {
      enabled,
      domain: domain.trim().toLowerCase(),
      validation_method: validationMethod,
      confirm_name: confirmName.trim(),
    },
  };
}
