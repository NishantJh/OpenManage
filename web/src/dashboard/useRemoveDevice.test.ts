// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderHook, act } from "@testing-library/react";
import { useRemoveDevice } from "./useRemoveDevice";
import * as api from "../api";
import type { Device } from "../types";

const sampleDevice = {
  id: "dev-1",
  name: "Attic AP",
  address: "192.168.1.2",
  role: "access_point",
} as Device;

describe("useRemoveDevice", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("keeps backup confirmation dialog open and records error when deleteBackups fails", async () => {
    const apiFetch = vi.spyOn(api, "apiFetch");
    apiFetch.mockResolvedValueOnce(
      new Response(JSON.stringify({ error: "Device has stored backups" }), { status: 409 }),
    );
    apiFetch.mockRejectedValueOnce(new Error("network down"));

    const setDevices = vi.fn();
    const loadAudit = vi.fn().mockResolvedValue(undefined);
    const setNotice = vi.fn();

    const { result } = renderHook(() => useRemoveDevice({ setDevices, loadAudit, setNotice }));

    await act(async () => {
      await result.current.remove(sampleDevice, false);
    });
    expect(result.current.backupAsk).toEqual({
      d: sampleDevice,
      msg: "Device has stored backups",
    });

    await act(async () => {
      await result.current.remove(sampleDevice, true);
    });
    expect(result.current.backupAsk).toEqual({
      d: sampleDevice,
      msg: "Device has stored backups",
      error: "network down",
    });
    expect(setDevices).not.toHaveBeenCalled();
  });

  it("closes backup confirmation dialog and removes device on success", async () => {
    const apiFetch = vi.spyOn(api, "apiFetch");
    apiFetch.mockResolvedValueOnce(
      new Response(JSON.stringify({ error: "Device has stored backups" }), { status: 409 }),
    );
    apiFetch.mockResolvedValueOnce(new Response(null, { status: 204 }));

    const setDevices = vi.fn();
    const loadAudit = vi.fn().mockResolvedValue(undefined);
    const setNotice = vi.fn();

    const { result } = renderHook(() => useRemoveDevice({ setDevices, loadAudit, setNotice }));

    await act(async () => {
      await result.current.remove(sampleDevice, false);
    });
    await act(async () => {
      await result.current.remove(sampleDevice, true);
    });
    expect(result.current.backupAsk).toBeNull();
    expect(setDevices).toHaveBeenCalledTimes(1);
    expect(setNotice).toHaveBeenCalledWith("Device removed.");
  });
});
