package service

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestListenHostFromArgs(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"-d", "--listen-port", "3690"}, "127.0.0.1"},
		{[]string{"-d", "--listen-host", "0.0.0.0", "--listen-port", "3690"}, "0.0.0.0"},
		{[]string{"--listen-host", "::", "--listen-port", "3690"}, "::"},
	}
	for _, c := range cases {
		if got := listenHostFromArgs(c.args); got != c.want {
			t.Errorf("listenHostFromArgs(%v) = %q, want %q", c.args, got, c.want)
		}
	}
}

func TestDialOpen(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	if !dialOpen("127.0.0.1", port) {
		t.Fatal("dialOpen(127.0.0.1) should be true for a listening port")
	}
	if !dialOpen("0.0.0.0", port) {
		t.Fatal("dialOpen(0.0.0.0) should probe loopback")
	}
	if !PortOpen(port) {
		t.Fatal("PortOpen should be true for a listening port")
	}

	// A free port: bind then close.
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	freePort := free.Addr().(*net.TCPAddr).Port
	free.Close()
	if dialOpen("127.0.0.1", freePort) {
		t.Fatal("dialOpen should be false for a closed port")
	}
}

func TestSvnserveListenPort(t *testing.T) {
	cases := []struct {
		args     []string
		fallback int
		want     int
	}{
		{[]string{"-d", "--listen-port", "3690"}, 0, 3690},
		{[]string{"-d", "--listen-host", "0.0.0.0"}, 3690, 3690},
		{[]string{"--listen-port=3700"}, 3690, 3700},
		{[]string{"-d"}, 0, 3690},
		{[]string{"-d", "--listen-port", "bogus"}, 3691, 3691},
	}
	for _, c := range cases {
		if got := svnserveListenPort(c.args, c.fallback); got != c.want {
			t.Errorf("svnserveListenPort(%v, %d) = %d, want %d", c.args, c.fallback, got, c.want)
		}
	}
}

func TestDialOpenInvalidPort(t *testing.T) {
	if dialOpen("127.0.0.1", 0) {
		t.Fatal("dialOpen must reject port 0")
	}
	if dialOpen("::", 0) {
		t.Fatal("dialOpen must reject port 0 for wildcard IPv6")
	}
	if dialOpen("127.0.0.1", 70000) {
		t.Fatal("dialOpen must reject out-of-range ports")
	}
}

func TestDialOpenWildcardIPv4Listener(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	// "::" probes both loopback families concurrently; an IPv4-only listener is still
	// detected when the IPv6 loopback is unavailable, without waiting on a dead probe.
	start := time.Now()
	if !dialOpen("::", port) {
		t.Fatal("dialOpen(::) should detect an IPv4 listener on the same port")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("dialOpen(::) took %v; loopback probes should run concurrently", elapsed)
	}
}

func TestFreeSvnservePort(t *testing.T) {
	// A free port is accepted immediately.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if err := freeSvnservePort("127.0.0.1", port); err != nil {
		t.Fatalf("free port should be accepted: %v", err)
	}

	// A port held by another program (this test binary) is reported with its PID/name
	// instead of being silently treated as svnserve.
	ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	held := ln.Addr().(*net.TCPAddr).Port
	err = freeSvnservePort("127.0.0.1", held)
	if err == nil {
		t.Fatalf("port %d held by another program should fail", held)
	}
	if !strings.Contains(err.Error(), "已被其它程序占用") {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(err.Error(), strconv.Itoa(held)) {
		t.Fatalf("error should mention port %d: %v", held, err)
	}
}

func TestSvnserveProcsIgnoresOtherPrograms(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if pids := svnserveProcs(port); len(pids) != 0 {
		t.Fatalf("test binary is not svnserve, got pids %v", pids)
	}
}
