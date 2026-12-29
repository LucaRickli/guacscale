//go:build js && wasm

package main

import (
	"bytes"
	"encoding/json"
	"errors"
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
			readBufferSize: defaultTCPReadBufferSizeBytes,
			connectTimeout: defaultTCPConnectTimeoutSeconds,
		}
	}

	t.Run("buffer sizes", func(t *testing.T) {
		b := newBuilder()
		// channel.ts and tsconnect.d.ts spell it readBufferSizeInBytes, Go reads
		// ReadBufferSizeInBytes, so the 4 MiB that channel.ts asks for is ignored.
		b.setBufferSizes(config(map[string]any{"readBufferSizeInBytes": 4 << 20}))
		if b.readBufferSize != defaultTCPReadBufferSizeBytes {
			t.Errorf("read %d, want %d", b.readBufferSize, defaultTCPReadBufferSizeBytes)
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

// stalledConn writes like gonet.TCPConn with a full send buffer: part of the
// data, then it waits (here until release is closed), with no write lock.
type stalledConn struct {
	recordingConn
	release chan struct{}
}

func (c *stalledConn) Write(b []byte) (int, error) {
	c.recordingConn.Write(b[:len(b)/2])
	<-c.release
	c.recordingConn.Write(b[len(b)/2:])
	return len(b), nil
}

// IpnRawTcpChannel.send does not await, so writes overlap.
func TestTCPOverlappingWritesKeepOrder(t *testing.T) {
	conn := &stalledConn{release: make(chan struct{})}
	s := newSession(conn, 16, nil)
	write := wrapperFunc(s, "write")

	var want []byte
	var promises []js.Value
	for _, c := range []byte("ABC") {
		chunk := bytes.Repeat([]byte{c}, 512)
		want = append(want, chunk...)
		promises = append(promises, write.Invoke(jsBytes(chunk)))
	}
	close(conn.release)
	for _, p := range promises {
		if _, err := await(t, p); err != nil {
			t.Fatal(err)
		}
	}
	if got := conn.written(); !bytes.Equal(got, want) {
		t.Fatalf("stream corrupted: %d 'A', %d 'B', %d 'C', bytes 0, 512, 1024 are %q (want 512 of each, in order)",
			bytes.Count(got, []byte{'A'}), bytes.Count(got, []byte{'B'}), bytes.Count(got, []byte{'C'}), []byte{got[0], got[512], got[1024]})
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

// failingConn's reads fail with err.
type failingConn struct {
	net.Conn
	err error
}

func (c *failingConn) Read([]byte) (int, error) { return 0, c.err }
func (c *failingConn) Close() error             { return nil }

func TestTCPReadLoopEndCallsCloseCallback(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, s *jsTCPSession, remote net.Conn)
		conn func(local net.Conn) net.Conn
		want any // nil for a clean close, else the error message
	}{
		{name: "remote close", run: func(t *testing.T, _ *jsTCPSession, remote net.Conn) { remote.Close() }},
		{name: "local close", run: func(t *testing.T, s *jsTCPSession, _ net.Conn) {
			// net.Pipe's reads then fail with io.ErrClosedPipe, not EOF.
			if _, err := await(t, wrapperFunc(s, "close").Invoke()); err != nil {
				t.Fatal(err)
			}
		}},
		{
			name: "read error",
			conn: func(net.Conn) net.Conn { return &failingConn{err: errors.New("connection reset")} },
			want: "connection reset",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local, remote := net.Pipe()
			defer remote.Close()
			conn := &closeNotifyConn{Conn: local, closed: make(chan struct{})}
			var c net.Conn = conn
			if tc.conn != nil {
				c = tc.conn(local)
			}
			reads := 0
			s := newSession(c, 16, func(js.Value) { reads++ })
			calls := make(chan js.Value, 2)
			closeCallback := js.FuncOf(func(_ js.Value, args []js.Value) any { calls <- args[0]; return nil })
			defer closeCallback.Release()
			s.closeCallback = closeCallback.Value
			done := make(chan struct{})
			go func() { s.readLoop(); close(done) }()

			if tc.run != nil {
				tc.run(t, s, remote)
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("read loop did not return")
			}
			if tc.conn == nil {
				select {
				case <-conn.closed:
				default:
					t.Fatal("read loop did not close the connection")
				}
			}
			if reads != 0 {
				t.Fatalf("readCallback ran %d times", reads)
			}
			if len(calls) != 1 {
				t.Fatalf("closeCallback ran %d times, want 1", len(calls))
			}
			got := <-calls
			if tc.want == nil && !got.IsNull() {
				t.Fatalf("closeCallback(%v), want null", got)
			} else if tc.want != nil && (got.Type() != js.TypeString || got.String() != tc.want) {
				t.Fatalf("closeCallback(%v), want %q", got, tc.want)
			}
		})
	}
}

// js.FuncOf registrations are never collected, only released. Once the
// Promise constructor has run makePromise's executor, it must be released,
// so calling it again must not run f again.
func TestMakePromiseReleasesItsFunc(t *testing.T) {
	promise := js.Global().Get("Promise")
	var executors []js.Value
	record := js.FuncOf(func(_ js.Value, args []js.Value) any { executors = append(executors, args[0]); return nil })
	defer record.Release()
	spy := js.Global().Get("Function").New("P", "record", "return function (executor) { record(executor); return new P(executor); }")
	js.Global().Set("Promise", spy.Invoke(promise, record))
	runs := 0
	p := makePromise(func() (any, error) { runs++; return nil, nil })
	js.Global().Set("Promise", promise)
	if _, err := await(t, p); err != nil {
		t.Fatal(err)
	}
	if len(executors) != 1 {
		t.Fatalf("makePromise created %d promises, want 1", len(executors))
	}

	// A released func only logs "call to released function".
	noop := js.FuncOf(func(js.Value, []js.Value) any { return nil })
	defer noop.Release()
	executors[0].Invoke(noop, noop)
	time.Sleep(10 * time.Millisecond) // let a wrongly started goroutine run
	if runs != 1 {
		t.Fatalf("f ran %d times, want 1: the executor is still registered", runs)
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
