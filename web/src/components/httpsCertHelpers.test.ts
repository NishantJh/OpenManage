import { describe, expect, it } from "vitest";
import { validateACMEForm, validateCustomCertForm } from "./httpsCertHelpers";
import type { HTTPSCertStatus } from "../types";

const baseCertStatus: HTTPSCertStatus = {
  device_id: "d1",
  device_name: "Main router",
  address: "192.168.1.1",
  acme_installed: true,
  acme_enabled: false,
  redirect_https: false,
  https_verified: false,
  cert_path: "/etc/uhttpd.crt",
  key_path: "/etc/uhttpd.key",
  source: "self_signed",
  expiring_soon: false,
  expired: false,
};

describe("httpsCertHelpers", () => {
  it("validates PEM cert/key, device name, and admin password", () => {
    const bad = validateCustomCertForm({
      certPEM: "not pem",
      keyPEM: "",
      confirmName: "Main router",
      adminPassword: "pw",
      deviceName: "Main router",
    });
    expect(bad.ok).toBe(false);

    const ok = validateCustomCertForm({
      certPEM: "-----BEGIN CERTIFICATE-----\nabc\n-----END CERTIFICATE-----",
      keyPEM: "-----BEGIN EC PRIVATE KEY-----\nxyz\n-----END EC PRIVATE KEY-----",
      confirmName: "Main router",
      adminPassword: "pw",
      deviceName: "Main router",
    });
    expect(ok.ok).toBe(true);
  });

  it("gates ACME on installed package and public FQDN", () => {
    const blocked = validateACMEForm({
      enabled: true,
      domain: "router.lan",
      validationMethod: "webroot",
      confirmName: "Main router",
      adminPassword: "pw",
      status: baseCertStatus,
    });
    expect(blocked.ok).toBe(false);

    const allowed = validateACMEForm({
      enabled: true,
      domain: "router.example.com",
      validationMethod: "dns",
      confirmName: "Main router",
      adminPassword: "pw",
      status: baseCertStatus,
    });
    expect(allowed.ok).toBe(true);
  });
});
