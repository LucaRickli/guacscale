import { beforeEach, describe, expect, it, vi } from "vitest";

import { IpnStateStorage, ipnStatePrefix, loadIpnProfiles } from "./ipn";

/** What tailscale.go's jsStateStore writes: hex of the raw bytes. */
const goHex = (s: string) =>
  Array.from(new TextEncoder().encode(s), (b) => b.toString(16).padStart(2, "0")).join("");

function writeGoState(key: string, value: string) {
  window.localStorage.setItem(ipnStatePrefix + key, goHex(value));
}

beforeEach(() => {
  window.localStorage.clear();
  vi.restoreAllMocks();
});

describe("IpnStateStorage", () => {
  it("stores values under the ipn-state- prefix", () => {
    IpnStateStorage.setState("_machinekey", "abcd");
    expect(window.localStorage.getItem("ipn-state-_machinekey")).toBe("abcd");
    expect(IpnStateStorage.getState("_machinekey")).toBe("abcd");
  });

  it('returns "" for a missing key, which Go reads as ErrStateNotExist', () => {
    expect(IpnStateStorage.getState("missing")).toBe("");
  });
});

describe("loadIpnProfiles", () => {
  beforeEach(() => {
    vi.spyOn(console, "debug").mockImplementation(() => {});
    vi.spyOn(console, "warn").mockImplementation(() => {});
  });

  it("finds the profiles and the current one", () => {
    writeGoState("_current-profile", "profile-1a2b");
    writeGoState("profile-1a2b", JSON.stringify({ Hostname: "one" }));
    writeGoState("profile-3c4d", JSON.stringify({ Hostname: "two" }));
    writeGoState("_profiles", "{}");
    writeGoState("_machinekey", "privkey:00");
    window.localStorage.setItem("unrelated", "x");

    const result = loadIpnProfiles();

    expect(result.profiles).toEqual({
      "profile-1a2b": { Hostname: "one" },
      "profile-3c4d": { Hostname: "two" },
    });
    expect(result.current).toBe("profile-1a2b");
    expect(result.currentProfile).toEqual({ Hostname: "one" });
  });

  it("has no current profile when none is stored", () => {
    writeGoState("profile-1a2b", "{}");
    const result = loadIpnProfiles();
    expect(result.current).toBeUndefined();
    expect(result.currentProfile).toBeUndefined();
  });

  it("drops a current profile that does not exist", () => {
    writeGoState("_current-profile", "profile-ffff");
    writeGoState("profile-1a2b", "{}");
    const result = loadIpnProfiles();
    expect(result.current).toBeUndefined();
    expect(console.warn).toHaveBeenCalled();
  });

  it("skips a profile that is not valid JSON", () => {
    writeGoState("profile-1a2b", "{");
    writeGoState("profile-3c4d", "{}");
    expect(loadIpnProfiles().profiles).toEqual({ "profile-3c4d": {} });
    expect(console.warn).toHaveBeenCalled();
  });

  // Characterization of the Hex quirk (see misc.test.ts).
  it("garbles non-ASCII text in a profile", () => {
    writeGoState("profile-1a2b", JSON.stringify({ UserProfile: { DisplayName: "Mü" } }));
    expect(loadIpnProfiles().profiles["profile-1a2b"]).toEqual({
      UserProfile: { DisplayName: "M\u00c3\u00bc" },
    });
  });
});
