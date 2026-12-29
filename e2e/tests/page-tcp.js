// Injected into the app page (addInitScript). Raw TCP helpers on top of
// window.ipn.tcp, the call IpnRawTcpChannel (VNC, RDP) is built on. They talk
// to the bench fixture on the target node, see fixtures/bench/main.go.
window.e2eTcp = (() => {
  const host = "e2e-target";

  async function open(port) {
    const chunks = [];
    let buffered = 0;
    let wake = () => {};
    const session = await window.ipn.tcp({
      hostname: host,
      port,
      // Go reuses the buffer behind the view for its next read: copy it now.
      readCallback: (view) => {
        chunks.push(view.slice());
        buffered += view.length;
        wake();
      },
    });

    async function read(n) {
      while (buffered < n) await new Promise((r) => (wake = r));
      const out = new Uint8Array(n);
      for (let off = 0; off < n; ) {
        const c = chunks[0];
        const take = Math.min(c.length, n - off);
        out.set(c.subarray(0, take), off);
        off += take;
        if (take === c.length) chunks.shift();
        else chunks[0] = c.subarray(take);
      }
      buffered -= n;
      return out;
    }

    return {
      read,
      write: (data) => session.write(data),
      close: () => session.close(),
    };
  }

  function lengthHeader(n) {
    const b = new Uint8Array(8);
    new DataView(b.buffer).setBigUint64(0, BigInt(n));
    return b;
  }

  async function sha256(data) {
    return new Uint8Array(await crypto.subtle.digest("SHA-256", data));
  }

  function equal(a, b) {
    return a.length === b.length && a.every((v, i) => v === b[i]);
  }

  function randomBytes(n) {
    const b = new Uint8Array(n);
    for (let i = 0; i < n; i += 65536) crypto.getRandomValues(b.subarray(i, i + 65536));
    return b;
  }

  // The fixture sends n bytes and their sha256.
  async function download(n) {
    const c = await open(9000);
    const start = performance.now();
    await c.write(lengthHeader(n));
    const data = await c.read(n + 32);
    const ms = performance.now() - start;
    await c.close();
    const ok = equal(await sha256(data.subarray(0, n)), data.subarray(n));
    return { ok, bytes: n, ms };
  }

  // The fixture replies with the sha256 of the n bytes it received. With
  // overlap, writes are not awaited one by one, like IpnRawTcpChannel.send.
  async function upload(n, chunkSize = 64 * 1024, overlap = false) {
    const data = randomBytes(n);
    const want = await sha256(data);
    const c = await open(9001);
    const start = performance.now();
    await c.write(lengthHeader(n));
    const writes = [];
    for (let i = 0; i < n; i += chunkSize) {
      const write = c.write(data.subarray(i, i + chunkSize));
      if (overlap) writes.push(write);
      else await write;
    }
    await Promise.all(writes);
    const got = await c.read(32);
    const ms = performance.now() - start;
    await c.close();
    return { ok: equal(got, want), bytes: n, ms };
  }

  // Numbered messages through the echo port must come back in order.
  async function echoOrder(count, size) {
    const sent = new Uint8Array(count * size);
    for (let i = 0; i < count; i++) {
      const m = sent.subarray(i * size, (i + 1) * size);
      m.fill(i & 0xff);
      new DataView(m.buffer, m.byteOffset).setUint32(0, i);
    }
    const c = await open(9002);
    for (let i = 0; i < count; i++) await c.write(sent.subarray(i * size, (i + 1) * size));
    const got = await c.read(sent.length);
    await c.close();
    return equal(got, sent);
  }

  // Round-trip times in ms of size-byte messages, one at a time.
  async function echoRtt(count, size) {
    const c = await open(9002);
    const msg = randomBytes(size);
    const samples = [];
    for (let i = 0; i < count; i++) {
      const start = performance.now();
      await c.write(msg);
      await c.read(size);
      samples.push(performance.now() - start);
    }
    await c.close();
    return samples;
  }

  // "Running" comes before the DERP connection is up, so the first dial can
  // time out. Retry an echo until the data path works.
  async function ready(tries = 10) {
    for (let i = 1; ; i++) {
      try {
        const c = await open(9002);
        await c.write(new Uint8Array([1]));
        await c.read(1);
        await c.close();
        return;
      } catch (err) {
        if (i === tries) throw err;
      }
    }
  }

  return { ready, download, upload, echoOrder, echoRtt };
})();
