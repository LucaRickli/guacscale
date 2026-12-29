import { IpnStateStorage } from "$lib/store/ipn";

import wasmUrl from "./pkg/tailscale.wasm?url";
import "./pkg/wasm_exec";

import "./tsconnect.d";

/**
 * Superset of the IPNConfig type, with additional configuration that is
 * needed for the package to function.
 */
export interface IPNPackageConfig extends IPNConfig {
  // Auth key used to initialize the Tailscale client (required)
  authKey?: string;
  // URL of the main.wasm file that is included in the page, if it is not
  // accessible via a relative URL.
  wasmURL?: string;
  // Function invoked if the Go process panics or unexpectedly exits.
  panicHandler: (err: string) => void;
}

export async function createClient(opt: IPNPackageConfig) {
  const go = new Go();

  const wasmInstance = await WebAssembly.instantiateStreaming(
    fetch(wasmUrl),
    go.importObject,
  );

  // The Go process should never exit, if it does then it's an unhandled panic.
  go.run(wasmInstance.instance).then(() =>
    opt.panicHandler("Unexpected shutdown"),
  );

  return newIPN({
    stateStorage: IpnStateStorage,
    ...opt,
  });
}

export { IpnEventHandler, IpnRawTcpChannel } from "./channel";
