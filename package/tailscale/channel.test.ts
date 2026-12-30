import { afterEach, describe, expect, it, vi } from "vitest";
// noVNC 1.7 exports only RFB, so import its Websock module by path.
// @ts-expect-error noVNC ships no types for its Websock module
import Websock from "../../node_modules/@novnc/novnc/core/websock.js";

import { IpnEventHandler, IpnRawTcpChannel } from "./channel";

type TcpConfig = Parameters<IPN["tcp"]>[0];

/** Stubs window.ipn.tcp with a session that records copies of its writes. */
function stubTcp() {
  const writes: number[][] = [];
  const session = {
    remoteAddr: "100.64.0.2:5900",
    write: vi.fn(async (data: Uint8Array) => {
      writes.push(Array.from(data));
      return data.byteLength;
    }),
    // Like Go: the read loop ends, and calls closeCallback, before close returns.
    close: vi.fn(async () => config?.closeCallback?.(null)),
  };
  let config: TcpConfig | undefined;
  vi.stubGlobal("ipn", {
    tcp: vi.fn(async (c: TcpConfig) => {
      config = c;
      return session;
    }),
  });
  return {
    session,
    writes,
    config: () => config!,
    /** What tailscale.go's read loop does for every read. */
    read: (data: Uint8Array) => config!.readCallback(data),
  };
}

function connect() {
  return IpnRawTcpChannel.connect({ hostname: "100.64.0.2", port: 5900 });
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("IpnRawTcpChannel", () => {
  it("opens a TCP session and asks for a 4 MiB read buffer", async () => {
    const tcp = stubTcp();
    const channel = await connect();
    // Go reads ReadBufferSizeInBytes, so this request is ignored (see
    // TestTCPOptionNames in tailscale_test.go).
    expect(tcp.config()).toMatchObject({
      hostname: "100.64.0.2",
      port: 5900,
      readBufferSizeInBytes: 4 * 1024 * 1024,
    });
    expect(channel.remoteAddr).toBe("100.64.0.2:5900");
    expect(channel.readyState).toBe("open");
  });

  it("works as the raw channel of noVNC's Websock", async () => {
    const tcp = stubTcp();
    const channel = await connect();
    const sock = new Websock();
    const onMessage = vi.fn();
    sock.on("message", onMessage);

    sock.attach(channel); // throws if a required property is missing
    expect(sock.readyState).toBe("open");

    tcp.read(new Uint8Array([1, 2, 3]));
    expect(onMessage).toHaveBeenCalledTimes(1);
    expect(Array.from(sock.rQshiftBytes(3))).toEqual([1, 2, 3]);

    sock.sQpush8(42);
    sock.flush();
    expect(tcp.writes).toEqual([[42]]);
  });

  it("delivers each read as { data } with the view Go passed, not a copy", async () => {
    const tcp = stubTcp();
    const channel = await connect();
    const onmessage = vi.fn();
    channel.onmessage = onmessage;

    // tailscale.go reuses one view, so consumers copy synchronously.
    const view = new Uint8Array([7, 8]);
    tcp.read(view);
    tcp.read(view);
    expect(onmessage).toHaveBeenCalledTimes(2);
    expect(onmessage.mock.calls[0][0]).toEqual({ data: view });
    expect(onmessage.mock.calls[1][0].data).toBe(view);
  });

  it("writes a Uint8Array and drops anything else", async () => {
    const tcp = stubTcp();
    const channel = await connect();
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => {});

    channel.send(new Uint8Array([1]));
    channel.send(new Uint8Array([2]).buffer);
    channel.send("text");
    channel.send([3]);

    expect(tcp.writes).toEqual([[1]]);
    expect(consoleError).toHaveBeenCalledTimes(3);
  });

  it("closes the TCP session", async () => {
    const tcp = stubTcp();
    const channel = await connect();
    channel.close();
    expect(tcp.session.close).toHaveBeenCalledTimes(1);
  });

  it("close() fires onclose and sets readyState to closed", async () => {
    stubTcp();
    const channel: RTCDataChannel = await connect();
    const onclose = vi.fn();
    channel.onclose = onclose;

    channel.close();
    // Like a WebSocket, and noVNC relies on it: events come after close() returns.
    expect(onclose).not.toHaveBeenCalled();

    await vi.waitFor(() => expect(onclose).toHaveBeenCalledTimes(1), { timeout: 200 });
    expect(channel.readyState).toBe("closed");
  });

  it("a rejected write fires onerror and onclose", async () => {
    const tcp = stubTcp();
    const channel: RTCDataChannel = await connect();
    const onerror = vi.fn();
    const onclose = vi.fn();
    channel.onerror = onerror;
    channel.onclose = onclose;
    // Go rejects with a string; on a closed gVisor connection it reads
    // "write tcp …: endpoint is closed for send".
    tcp.session.write.mockRejectedValueOnce("io: read/write on closed pipe");

    channel.send(new Uint8Array([1]));

    await vi.waitFor(() => expect(onclose).toHaveBeenCalledTimes(1), { timeout: 200 });
    expect(onerror).toHaveBeenCalledTimes(1);
    expect(channel.readyState).toBe("closed");
  });
});

describe("IpnRawTcpChannel close from Go", () => {
  it("fires onclose once, and onerror first when Go passes an error", async () => {
    const tcp = stubTcp();
    const clean: RTCDataChannel = await connect();
    const cleanConfig = tcp.config();
    const failed: RTCDataChannel = await connect();
    const events: string[] = [];
    clean.onerror = () => events.push("clean error");
    clean.onclose = () => events.push("clean close");
    failed.onerror = (e) => events.push(`error ${(e as ErrorEvent).message}`);
    failed.onclose = () => events.push("failed close");

    tcp.config().closeCallback!("connection reset");
    cleanConfig.closeCallback!(null);
    cleanConfig.closeCallback!(null);

    await vi.waitFor(() => expect(events).toHaveLength(3), { timeout: 200 });
    expect(events).toEqual(["error connection reset", "failed close", "clean close"]);
    expect([clean.readyState, failed.readyState]).toEqual(["closed", "closed"]);
    clean.close();
    await new Promise((r) => setTimeout(r, 10));
    expect(events).toHaveLength(3);
  });
});

describe("IpnEventHandler", () => {
  // The callbacks tailscale.go's run() calls by name.
  const cases = [
    ["notifyState", "State", { state: "Running" }],
    ["notifyNetMap", "NetMap", { netMapStr: "{}" }],
    ["notifyBrowseToURL", "BrowseToURL", { url: "https://example.com" }],
    ["notifyPanicRecover", "PanicRecover", { err: "boom" }],
    ["notifyError", "Error", { message: "stopped" }],
  ] as const;

  it.each(cases)("%s dispatches a %s event", (method, type, detail) => {
    const handler = new IpnEventHandler();
    const listener = vi.fn();
    handler.addEventListener(type, listener);

    (handler[method] as (arg: string) => void)(Object.values(detail)[0]);

    expect(listener).toHaveBeenCalledTimes(1);
    expect(listener.mock.calls[0][0].detail).toEqual(detail);
  });
});
