package astra

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

func TestASTRARecordBoundaries(t *testing.T) {
	for _, b := range [][]byte{[]byte("GET / HTTP/1.1\r\n\r\n"), {22, 3, 1, 0, 3, 1, 2, 3}, append([]byte{22, 3, 1, 0, 64}, make([]byte, 64)...), {22, 3, 3, 255, 255}} {
		r := bufio.NewReader(bytes.NewReader(b))
		var out bytes.Buffer
		split, err := firstRecord(&out, r)
		io.Copy(&out, r)
		if err != nil || split || !bytes.Equal(b, out.Bytes()) {
			t.Fatal(err, split)
		}
	}
	// A length-correct frame with every possible one-byte session ID size.
	for i := 0; i <= 255; i++ {
		frame := make([]byte, 70)
		frame[0] = 1
		frame[3] = 66
		frame[38] = byte(i)
		binary.BigEndian.PutUint16(frame[39:], 65535)
		if helloBoundary(frame) != 0 {
			t.Fatal(i)
		}
	}
	if _, err := firstRecord(io.Discard, bufio.NewReader(bytes.NewReader([]byte{22, 3, 3, 0, 99, 1}))); err == nil {
		t.Fatal("accepted truncated TLS")
	}
}

func TestASTRADesktopClose(t *testing.T) {
	d, err := StartDesktop()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if !d.Running() || d.ExitReady(context.Background()) {
		t.Fatal("unexpected startup state")
	}

	d.Close()
	if d.Running() {
		t.Fatal("still running")
	}
}

func TestASTRADesktopCancelTunnel(t *testing.T) {
	d, err := StartDesktop()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	// Test the same cancellation mechanism used for hijacked HTTP streams.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stop := context.AfterFunc(d.server.BaseContext(ln), func() { s.Close() })
	defer stop()
	d.Close()
	c.SetReadDeadline(time.Now().Add(time.Second))
	if _, err = c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal(err)
	}
}
