//go:build js && wasm

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net"
	"net/netip"
	"sync"
	"syscall/js"
	"testing"
	"time"

	"tailscale.com/ipn"
	"tailscale.com/tailcfg"
	"tailscale.com/types/netmap"
)

var runKnownBugs = flag.Bool("known-bugs", false, "run the tests of known, unfixed bugs")

func knownBug(t *testing.T, reason string) {
	t.Helper()
	if !*runKnownBugs {
		t.Skip("known bug " + reason)
	}
}

func object() js.Value { return js.Global().Get("Object").New() }

func jsBytes(b []byte) js.Value {
	u := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(u, b)
	return u
}

func goBytes(v js.Value) []byte {
	b := make([]byte, v.Length())
	js.CopyBytesToGo(b, v)
	return b
}

// await blocks until p settles. A rejection reason must be a string.
func await(t *testing.T, p js.Value) (js.Value, error) {
	t.Helper()
	type result struct {
		v   js.Value
		err error
	}
	ch := make(chan result, 1)
	onResolve := js.FuncOf(func(_ js.Value, args []js.Value) any { ch <- result{v: args[0]}; return nil })
	onReject := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if args[0].Type() != js.TypeString {
			ch <- result{err: errors.New("rejected with a non-string: " + args[0].Type().String())}
		} else {
			ch <- result{err: errors.New(args[0].String())}
		}
		return nil
	})
	defer onResolve.Release()
	defer onReject.Release()
	p.Call("then", onResolve, onReject)
	select {
	case r := <-ch:
		return r.v, r.err
	case <-time.After(5 * time.Second):
		t.Fatal("promise did not settle")
		return js.Undefined(), nil
	}
}

// newSession builds a session the way jsTCPSessionBuilder.connect does,
// without the read loop.
func newSession(conn net.Conn, readBufferSize int, readCallback func(js.Value)) *jsTCPSession {
	return &jsTCPSession{
		conn:         conn,
		writeBuffer:  make([]byte, defaultTCPWriteBufferSizeBytes),
		readBuffer:   make([]byte, readBufferSize),
		readCallback: readCallback,
	}
}

func wrapperFunc(s *jsTCPSession, name string) js.Func {
	return s.jsWrapper().(map[string]any)[name].(js.Func)
}

// recordingConn is a net.Conn whose writes never block.
type recordingConn struct {
	net.Conn
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *recordingConn) RemoteAddr() net.Addr { return &net.TCPAddr{} }

func (c *recordingConn) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(b)
}

func (c *recordingConn) written() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return bytes.Clone(c.buf.Bytes())
}

func TestStateStore(t *testing.T) {
	backing := object()
	storage := object()
	storage.Set("getState", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if v := backing.Get(args[0].String()); !v.IsUndefined() {
			return v
		}
		return "" // what IpnStateStorage.getState returns for a missing key
	}))
	storage.Set("setState", js.FuncOf(func(_ js.Value, args []js.Value) any {
		backing.Set(args[0].String(), args[1])
		return nil
	}))
	s := &jsStateStore{storage}

	if _, err := s.ReadState("missing"); err != ipn.ErrStateNotExist {
		t.Fatalf("missing key: got %v, want ErrStateNotExist", err)
	}
	if err := s.WriteState("k", []byte{0xde, 0xad, 0xbe, 0xef}); err != nil {
		t.Fatal(err)
	}
	if got := backing.Get("k").String(); got != "deadbeef" {
		t.Fatalf("stored %q, want lowercase hex %q", got, "deadbeef")
	}
	if b, err := s.ReadState("k"); err != nil || !bytes.Equal(b, []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Fatalf("read back %x, %v", b, err)
	}
	// An empty value is stored as "" and so reads back as missing.
	if err := s.WriteState("empty", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadState("empty"); err != ipn.ErrStateNotExist {
		t.Fatalf("empty value: got %v, want ErrStateNotExist", err)
	}
}

func TestTCPOptionNames(t *testing.T) {
	config := func(kv map[string]any) js.Value {
		o := object()
		for k, v := range kv {
			o.Set(k, v)
		}
		return o
	}
	newBuilder := func() *jsTCPSessionBuilder {
		return &jsTCPSessionBuilder{
			writeBufferSize: defaultTCPWriteBufferSizeBytes,
			readBufferSize:  defaultTCPReadBufferSizeBytes,
			connectTimeout:  defaultTCPConnectTimeoutSeconds,
		}
	}

	t.Run("buffer sizes", func(t *testing.T) {
		b := newBuilder()
		// channel.ts and tsconnect.d.ts spell it readBufferSizeInBytes, Go reads
		// ReadBufferSizeInBytes, so the 4 MiB that channel.ts asks for is ignored.
		b.setBufferSizes(config(map[string]any{"readBufferSizeInBytes": 4 << 20, "writeBufferSizeInBytes": 32}))
		if b.readBufferSize != defaultTCPReadBufferSizeBytes || b.writeBufferSize != 32 {
			t.Errorf("read %d write %d, want %d and 32", b.readBufferSize, b.writeBufferSize, defaultTCPReadBufferSizeBytes)
		}
		b.setBufferSizes(config(map[string]any{"ReadBufferSizeInBytes": 64}))
		if b.readBufferSize != 64 {
			t.Errorf("ReadBufferSizeInBytes: read %d, want 64", b.readBufferSize)
		}
	})

	t.Run("connect timeout", func(t *testing.T) {
		b := newBuilder()
		// tsconnect.d.ts declares connectTimeoutSeconds, Go reads connectTimeout.
		b.setConnectTimeout(config(map[string]any{"connectTimeoutSeconds": 1}))
		if b.connectTimeout != defaultTCPConnectTimeoutSeconds {
			t.Errorf("connectTimeoutSeconds: got %v, want the default %v", b.connectTimeout, defaultTCPConnectTimeoutSeconds)
		}
		b.setConnectTimeout(config(map[string]any{"connectTimeout": 1.5}))
		if b.connectTimeout != 1500*time.Millisecond {
			t.Errorf("connectTimeout: got %v, want 1.5s", b.connectTimeout)
		}
	})
}

func TestTCPReadCallbackReusesOneBuffer(t *testing.T) {
	local, remote := net.Pipe()
	defer remote.Close()
	var views []js.Value
	var payloads []string
	got := make(chan struct{})
	s := newSession(local, 16, func(v js.Value) {
		views = append(views, v)
		payloads = append(payloads, string(goBytes(v)))
		got <- struct{}{}
	})
	go s.readLoop()

	for _, p := range []string{"abc", "def", "hello"} {
		if _, err := remote.Write([]byte(p)); err != nil {
			t.Fatal(err)
		}
		<-got
	}

	if want := []string{"abc", "def", "hello"}; !equalStrings(payloads, want) {
		t.Fatalf("payloads %q, want %q", payloads, want)
	}
	for i, v := range views {
		if !v.InstanceOf(js.Global().Get("Uint8Array")) {
			t.Fatalf("view %d is not a Uint8Array", i)
		}
	}
	// Consumers must copy synchronously: every view shares one ArrayBuffer,
	// reads of the same length even get the same Uint8Array object, and an
	// old view shows the bytes of later reads.
	if !views[0].Get("buffer").Equal(views[2].Get("buffer")) {
		t.Error("views do not share one ArrayBuffer")
	}
	if !views[0].Equal(views[1]) {
		t.Error("same-length reads did not reuse the Uint8Array")
	}
	if first := string(goBytes(views[0])); first != "hel" {
		t.Errorf("first view now reads %q, want %q", first, "hel")
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestTCPWriteAwaitedInOrder(t *testing.T) {
	local, remote := net.Pipe()
	defer remote.Close()
	s := newSession(local, 16, nil)
	write := wrapperFunc(s, "write")

	var want []byte
	read := make(chan []byte)
	go func() { b, _ := io.ReadAll(remote); read <- b }()
	for _, c := range []byte("ABC") {
		chunk := bytes.Repeat([]byte{c}, 4096)
		want = append(want, chunk...)
		n, err := await(t, write.Invoke(jsBytes(chunk)))
		if err != nil {
			t.Fatal(err)
		}
		if n.Int() != len(chunk) {
			t.Fatalf("write resolved with %d, want %d", n.Int(), len(chunk))
		}
	}
	local.Close()
	if got := <-read; !bytes.Equal(got, want) {
		t.Fatalf("got %d bytes, want %d in order", len(got), len(want))
	}
}

// noVNC sends views of its reused send queue and wasm-bindgen sends views of
// wasm memory, so write must copy src before it returns to JS.
func TestTCPWriteCopiesBeforeReturning(t *testing.T) {
	conn := &recordingConn{}
	s := newSession(conn, 16, nil)
	src := jsBytes([]byte("original"))
	p := wrapperFunc(s, "write").Invoke(src)
	js.CopyBytesToJS(src, []byte("CHANGED!"))
	if _, err := await(t, p); err != nil {
		t.Fatal(err)
	}
	if got := string(conn.written()); got != "original" {
		t.Fatalf("wrote %q, want %q", got, "original")
	}
}

func TestTCPWriteOrderUnderBackpressure(t *testing.T) {
	knownBug(t, "B1: concurrent writes share one writeBuffer, so a blocked write sends the bytes of the next one")
	// net.Pipe blocks every write until the peer reads, like a netstack
	// connection with a full send buffer. IpnRawTcpChannel.send does not
	// await, so writes overlap.
	local, remote := net.Pipe()
	defer remote.Close()
	s := newSession(local, 16, nil)
	write := wrapperFunc(s, "write")

	a := bytes.Repeat([]byte{'A'}, 4096)
	b := bytes.Repeat([]byte{'B'}, 4096)
	pa := write.Invoke(jsBytes(a))
	pb := write.Invoke(jsBytes(b))

	got := make([]byte, len(a)+len(b))
	read := make(chan error, 1)
	go func() { _, err := io.ReadFull(remote, got); read <- err }()
	for _, p := range []js.Value{pa, pb} {
		if _, err := await(t, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	if want := append(bytes.Clone(a), b...); !bytes.Equal(got, want) {
		t.Fatalf("stream corrupted: %d 'A' and %d 'B', byte 0 %q, byte 4096 %q (want 4096 of each, 'A' first)",
			bytes.Count(got, []byte{'A'}), bytes.Count(got, []byte{'B'}), got[0], got[4096])
	}
}

func TestTCPClose(t *testing.T) {
	local, remote := net.Pipe()
	defer remote.Close()
	s := newSession(local, 16, nil)

	if v, err := await(t, wrapperFunc(s, "close").Invoke()); err != nil || !v.IsNull() {
		t.Fatalf("close resolved with %v, %v; want null", v, err)
	}
	// await fails the rejection unless the reason is a string.
	_, err := await(t, wrapperFunc(s, "write").Invoke(jsBytes([]byte("x"))))
	if err == nil || err.Error() != io.ErrClosedPipe.Error() {
		t.Fatalf("write after close: got %v, want %q", err, io.ErrClosedPipe)
	}
}

type closeNotifyConn struct {
	net.Conn
	once   sync.Once
	closed chan struct{}
}

func (c *closeNotifyConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// Characterizes B2: on EOF the read loop closes the connection and returns
// without telling JS. The session API has no close or error callback, so JS
// only finds out when a later write rejects.
func TestTCPRemoteCloseIsSilent(t *testing.T) {
	local, remote := net.Pipe()
	conn := &closeNotifyConn{Conn: local, closed: make(chan struct{})}
	reads := 0
	s := newSession(conn, 16, func(js.Value) { reads++ })
	done := make(chan struct{})
	go func() { s.readLoop(); close(done) }()

	remote.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("read loop did not return on EOF")
	}
	select {
	case <-conn.closed:
	default:
		t.Fatal("read loop did not close the connection")
	}
	if reads != 0 {
		t.Fatalf("readCallback ran %d times on EOF", reads)
	}

	var keys []string
	for k := range s.jsWrapper().(map[string]any) {
		keys = append(keys, k)
	}
	if len(keys) != 3 {
		t.Fatalf("session API is %q, want only remoteAddr, close and write", keys)
	}
	if _, err := await(t, wrapperFunc(s, "write").Invoke(jsBytes([]byte("x")))); err == nil {
		t.Fatal("write after remote close resolved")
	}
}

// js.FuncOf registrations are never collected, only released. After its
// promise settles, the write's executor must be released, so calling it
// again must not run the write again.
func TestTCPWriteReleasesItsFunc(t *testing.T) {
	knownBug(t, "B4: makePromise never releases its js.FuncOf, so every write leaks one (and keeps its arguments alive)")
	conn := &recordingConn{}
	s := newSession(conn, 16, nil)

	promise := js.Global().Get("Promise")
	var executors []js.Value
	record := js.FuncOf(func(_ js.Value, args []js.Value) any { executors = append(executors, args[0]); return nil })
	defer record.Release()
	spy := js.Global().Get("Function").New("P", "record", "return function (executor) { record(executor); return new P(executor); }")
	js.Global().Set("Promise", spy.Invoke(promise, record))
	p := wrapperFunc(s, "write").Invoke(jsBytes([]byte("x")))
	js.Global().Set("Promise", promise)
	if _, err := await(t, p); err != nil {
		t.Fatal(err)
	}
	if len(executors) != 1 {
		t.Fatalf("write created %d promises, want 1", len(executors))
	}

	reran := false
	resolve := js.FuncOf(func(js.Value, []js.Value) any { reran = true; return nil })
	defer resolve.Release()
	executors[0].Invoke(resolve, resolve)
	if reran || len(conn.written()) != 1 {
		t.Fatalf("the settled write's func is still registered: calling it again wrote %q", conn.written())
	}
}

func TestNewJSNetMapJSON(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	lastSeen := created.Add(time.Hour)
	online := true
	nm := &netmap.NetworkMap{
		SelfNode: (&tailcfg.Node{
			Name:              "self.tail.example.",
			Addresses:         []netip.Prefix{netip.MustParsePrefix("100.64.0.1/32"), netip.MustParsePrefix("fd7a:115c:a1e0::1/128")},
			Created:           created,
			MachineAuthorized: true,
			Tags:              []string{"tag:web"},
			Hostinfo:          (&tailcfg.Hostinfo{IPNVersion: "1.102.4"}).View(),
		}).View(),
		Peers: []tailcfg.NodeView{
			(&tailcfg.Node{
				ID:        7,
				Name:      "peer.tail.example.",
				User:      12, // two digits pin the decimal "userid:12"
				Addresses: []netip.Prefix{netip.MustParsePrefix("100.64.0.2/32")},
				Created:   created,
				LastSeen:  &lastSeen,
				Online:    &online,
				Hostinfo: (&tailcfg.Hostinfo{
					OS:           "linux",
					OSVersion:    "6.1",
					IPNVersion:   "1.102.4",
					RoutableIPs:  []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")},
					SSH_HostKeys: []string{"ssh-ed25519 AAAA"},
				}).View(),
				CapMap: tailcfg.NodeCapMap{"cap/x": nil},
			}).View(),
			// A peer without a name falls back to its Hostinfo hostname.
			(&tailcfg.Node{ID: 8, Hostinfo: (&tailcfg.Hostinfo{Hostname: "hello"}).View()}).View(),
		},
		UserProfiles: map[tailcfg.UserID]tailcfg.UserProfileView{
			12: (&tailcfg.UserProfile{ID: 12, LoginName: "alice@example.com", DisplayName: "Alice"}).View(),
		},
	}

	got, err := json.MarshalIndent(newJSNetMap(nm), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != netMapGolden {
		t.Errorf("netmap JSON changed, got:\n%s", got)
	}
}

const netMapGolden = `{
  "domain": "tail.example",
  "self": {
    "name": "self.tail.example.",
    "addresses": [
      "100.64.0.1",
      "fd7a:115c:a1e0::1"
    ],
    "machineKey": "mkey:0000000000000000000000000000000000000000000000000000000000000000",
    "nodeKey": "nodekey:0000000000000000000000000000000000000000000000000000000000000000",
    "createdAt": "2026-01-02T03:04:05Z",
    "ipnVersion": "1.102.4",
    "machineStatus": "MachineAuthorized",
    "tags": [
      "tag:web"
    ]
  },
  "peers": [
    {
      "name": "peer.tail.example.",
      "addresses": [
        "100.64.0.2"
      ],
      "machineKey": "mkey:0000000000000000000000000000000000000000000000000000000000000000",
      "nodeKey": "nodekey:0000000000000000000000000000000000000000000000000000000000000000",
      "createdAt": "2026-01-02T03:04:05Z",
      "ipnVersion": "1.102.4",
      "lastSeen": "2026-01-02T04:04:05Z",
      "os": "linux",
      "osVersion": "6.1",
      "user": "userid:12",
      "tags": null,
      "routes": [
        "10.0.0.0/24"
      ],
      "online": true,
      "expired": false,
      "id": "7",
      "tailscaleSSHEnabled": true,
      "capMap": {
        "cap/x": null
      }
    },
    {
      "name": "hello",
      "addresses": [],
      "machineKey": "mkey:0000000000000000000000000000000000000000000000000000000000000000",
      "nodeKey": "nodekey:0000000000000000000000000000000000000000000000000000000000000000",
      "createdAt": "0001-01-01T00:00:00Z",
      "ipnVersion": "",
      "lastSeen": "",
      "os": "",
      "osVersion": "",
      "user": "userid:0",
      "tags": null,
      "routes": null,
      "online": false,
      "expired": false,
      "id": "8",
      "tailscaleSSHEnabled": false,
      "capMap": null
    }
  ],
  "users": {
    "12": {
      "ID": 12,
      "LoginName": "alice@example.com",
      "DisplayName": "Alice"
    }
  },
  "lockedOut": false
}`
