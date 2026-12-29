// Bench is the e2e test fixture that runs in the target node's network
// namespace. Every port speaks a tiny protocol the browser tests drive
// through window.ipn.tcp:
//
//	:9000 source  read an 8-byte big-endian length N, send N pseudo-random
//	              bytes, then the 32-byte sha256 of those bytes
//	:9001 sink    read N the same way, then N bytes; reply with their sha256
//	:9002 echo    send back everything it receives
//	:5901 vnc     proxy to the VNC server on :5900 that closes the connection
//	              after -close-after, to test that a remote close reaches the UI
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"flag"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"time"
)

func main() {
	closeAfter := flag.Duration("close-after", 5*time.Second, "lifetime of a :5901 connection")
	flag.Parse()

	go serve(":9000", source)
	go serve(":9001", sink)
	go serve(":9002", func(c net.Conn) { io.Copy(c, c) })
	serve(":5901", func(c net.Conn) { closingProxy(c, "127.0.0.1:5900", *closeAfter) })
}

func serve(addr string, handle func(net.Conn)) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening on %s", addr)
	for {
		c, err := ln.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go func() {
			defer c.Close()
			handle(c)
		}()
	}
}

func readLength(c net.Conn) (int64, bool) {
	var n uint64
	if err := binary.Read(c, binary.BigEndian, &n); err != nil {
		log.Printf("%s: read length: %v", c.RemoteAddr(), err)
		return 0, false
	}
	return int64(n), true
}

func source(c net.Conn) {
	n, ok := readLength(c)
	if !ok {
		return
	}
	// Not a repeating pattern, so swapped or duplicated chunks change the hash.
	var seed [32]byte
	binary.BigEndian.PutUint64(seed[:], uint64(time.Now().UnixNano()))
	h := sha256.New()
	start := time.Now()
	if _, err := io.CopyN(io.MultiWriter(c, h), rand.NewChaCha8(seed), n); err != nil {
		log.Printf("%s: source: %v", c.RemoteAddr(), err)
		return
	}
	c.Write(h.Sum(nil))
	log.Printf("%s: sent %d bytes in %v", c.RemoteAddr(), n, time.Since(start))
}

func sink(c net.Conn) {
	n, ok := readLength(c)
	if !ok {
		return
	}
	h := sha256.New()
	start := time.Now()
	if _, err := io.CopyN(h, c, n); err != nil {
		log.Printf("%s: sink: %v", c.RemoteAddr(), err)
		return
	}
	c.Write(h.Sum(nil))
	log.Printf("%s: received %d bytes in %v", c.RemoteAddr(), n, time.Since(start))
}

func closingProxy(c net.Conn, upstream string, after time.Duration) {
	u, err := net.Dial("tcp", upstream)
	if err != nil {
		log.Printf("%s: dial %s: %v", c.RemoteAddr(), upstream, err)
		return
	}
	defer u.Close()
	timer := time.AfterFunc(after, func() {
		log.Printf("%s: closing after %v", c.RemoteAddr(), after)
		c.Close()
		u.Close()
	})
	defer timer.Stop()
	go io.Copy(u, c)
	io.Copy(c, u)
}
