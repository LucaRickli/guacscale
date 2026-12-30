export class IpnEventHandler extends EventTarget implements IPNCallbacks {
  Events = IpnEvents;
  NotifyBrowseToURLEvent = NotifyBrowseToURLEvent;
  NotifyNetMapEvent = NotifyNetMapEvent;
  NotifyStateEvent = NotifyStateEvent;
  NotifyPanicRecoverEvent = NotifyPanicRecoverEvent;
  NotifyErrorEvent = NotifyErrorEvent;

  public constructor() {
    super();
  }

  public notifyBrowseToURL(url: string) {
    this.dispatchEvent(new NotifyBrowseToURLEvent(url));
  }

  public notifyNetMap(netMapStr: string) {
    this.dispatchEvent(new NotifyNetMapEvent(netMapStr));
  }

  public notifyState(state: IPNState) {
    this.dispatchEvent(new NotifyStateEvent(state));
  }

  public notifyPanicRecover(err: string) {
    this.dispatchEvent(new NotifyPanicRecoverEvent(err));
  }

  public notifyError(message: string) {
    this.dispatchEvent(new NotifyErrorEvent(message));
  }

  public addEventListener<
    EventType extends keyof IpnEventMap,
    EventPayload extends Event = IpnEventMap[EventType],
  >(
    type: EventType,
    callback: (ev: EventPayload) => void,
    options?: AddEventListenerOptions | boolean,
  ): void {
    return super.addEventListener(type, callback as EventListener, options);
  }
}

enum IpnEvents {
  browseToURL = "BrowseToURL",
  netMap = "NetMap",
  state = "State",
  panicRecover = "PanicRecover",
  error = "Error",
}

interface IpnEventMap {
  BrowseToURL: NotifyBrowseToURLEvent;
  NetMap: NotifyNetMapEvent;
  State: NotifyStateEvent;
  PanicRecover: NotifyPanicRecoverEvent;
  Error: NotifyErrorEvent;
}

class NotifyBrowseToURLEvent extends Event {
  public readonly detail: { url: string };

  constructor(url: string) {
    super(IpnEvents.browseToURL);
    this.detail = { url };
  }
}

class NotifyNetMapEvent extends Event {
  public readonly detail: { netMapStr: string };

  constructor(netMapStr: string) {
    super(IpnEvents.netMap);
    this.detail = { netMapStr };
  }
}

class NotifyStateEvent extends Event {
  public readonly detail: { state: IPNState };

  constructor(state: IPNState) {
    super(IpnEvents.state);
    this.detail = { state };
  }
}

class NotifyPanicRecoverEvent extends Event {
  public readonly detail: { err: string };

  constructor(err: string) {
    super(IpnEvents.panicRecover);
    this.detail = { err };
  }
}

class NotifyErrorEvent extends Event {
  public readonly detail: { message: string };

  constructor(message: string) {
    super(IpnEvents.error);
    this.detail = { message };
  }
}

export class IpnRawTcpChannel extends EventTarget implements RTCDataChannel {
  public static async connect(
    opt: Omit<Parameters<typeof window.ipn.tcp>[0], "readCallback">,
  ): Promise<IpnRawTcpChannel> {
    const wrapper = new IpnRawTcpChannel(
      await window.ipn.tcp({
        readBufferSizeInBytes: 4 * 1024 * 1024,
        ...opt,
        readCallback: (data) => {
          // console.debug("IpnRawTcpChannel readCallback:", wrapper.onmessage, data, stringifyBuffer(data));
          wrapper.onmessage?.({ data });
        },
        closeCallback: (error) => wrapper.finish(error),
      }),
    );

    return wrapper;
  }

  public readonly id: number | null = null;
  public readonly maxPacketLifeTime: number | null = null;
  public readonly maxRetransmits: number | null = null;
  public readonly bufferedAmount: number = 0;
  public readonly bufferedAmountLowThreshold: number = 0;
  public readonly negotiated: boolean = false;
  public readonly onbufferedamountlow: null = null;
  public readonly ordered: boolean = false;
  public readonly onopen: null = null;
  // noVNC assigns these.
  public onerror: ((ev: Event) => void) | null = null;
  public onclose: ((ev: Event) => void) | null = null;
  public readonly label: string = "IpnRawTcpChannel";
  public readonly binaryType: "arraybuffer" = "arraybuffer";
  public readyState: RTCDataChannelState = "open";
  public readonly protocol: "wss" = "wss";

  public get remoteAddr(): string {
    return this.tcp.remoteAddr;
  }

  public onclosing = () => {
    console.debug("TCP session closing");
  };

  public onmessage: (e: { data: Uint8Array }) => void = () => {};

  protected readonly tcp: IPNTCPSession;

  protected constructor(tcp: IPNTCPSession) {
    super();

    this.tcp = tcp;
  }

  public send(data: unknown): void {
    if (!(data instanceof Uint8Array)) {
      console.error("IpnRawTcpChannel data is not type of Uint8Array!");
      return;
    }
    // console.debug("IpnRawTcpChannel send", data, stringifyBuffer(data));
    this.tcp.write(data).catch((error) => {
      // First: closing runs Go's read loop, whose clean close would win.
      this.finish(String(error));
      this.tcp.close();
    });
  }

  public close(): void {
    this.tcp.close();
    this.finish(null);
  }

  /** Every way the channel ends comes here; only the first one counts. */
  protected finish(error: string | null) {
    if (this.readyState === "closed") return;
    this.readyState = "closed";
    // Like a WebSocket: the events come after the call that closed it, so
    // noVNC is done changing state before it sees them.
    setTimeout(() => {
      if (error) this.onerror?.(new ErrorEvent("error", { message: error }));
      this.onclose?.(new Event("close"));
    });
  }
}

/* function stringifyBuffer(data: Uint8Array) {
  return (
    "\n[ " +
    (JSON.parse(`[${data?.toString()}]`) as number[])
      .map((i) => i.toString(16))
      .map((i) => (String(i).length === 1 ? "0" : "") + String(i))
      .join(" ") +
    " ]\n" +
    new TextDecoder().decode(data)
  );
} */
