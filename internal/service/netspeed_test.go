package service

import (
	"strings"
	"testing"
	"time"
)

func TestParseProcNetDev(t *testing.T) {
	const sample = `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1000 10 0 0 0 0 0 0 2000 20 0 0 0 0 0 0
  eth0: 5000 50 0 0 0 0 0 0 7000 70 0 0 0 0 0 0
 wlan0:  300  3 0 0 0 0 0 0  400  4 0 0 0 0 0 0
`
	rx, tx, err := parseProcNetDev(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if rx != 5300 {
		t.Fatalf("rx = %d, want 5300", rx)
	}
	if tx != 7400 {
		t.Fatalf("tx = %d, want 7400", tx)
	}
}

func TestRateFromCounters(t *testing.T) {
	t0 := time.Unix(1000, 0)
	prev := nicCounters{at: t0, rx: 1000, tx: 2000}
	cur := nicCounters{at: t0.Add(2 * time.Second), rx: 3000, tx: 5000}
	got := rateFromCounters(prev, cur)
	if got.DownloadBps != 1000 {
		t.Fatalf("download = %v, want 1000", got.DownloadBps)
	}
	if got.UploadBps != 1500 {
		t.Fatalf("upload = %v, want 1500", got.UploadBps)
	}
}

func TestRateFromCountersReset(t *testing.T) {
	t0 := time.Unix(1000, 0)
	prev := nicCounters{at: t0, rx: 5000, tx: 5000}
	cur := nicCounters{at: t0.Add(time.Second), rx: 100, tx: 100}
	got := rateFromCounters(prev, cur)
	if got.UploadBps != 0 || got.DownloadBps != 0 {
		t.Fatalf("reset should yield 0, got %+v", got)
	}
}

func TestReadNICCounters(t *testing.T) {
	rx, tx, err := readNICCounters()
	if err != nil {
		t.Fatal(err)
	}
	if rx == 0 && tx == 0 {
		t.Fatal("expected non-zero NIC counters on this host")
	}
}
