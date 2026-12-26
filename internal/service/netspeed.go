package service

import (
	"bufio"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

// NetSpeed is the current host upload/download rate in bytes per second.
type NetSpeed struct {
	UploadBps   float64 `json:"upload_bps"`
	DownloadBps float64 `json:"download_bps"`
}

type netSpeedSampler struct {
	mu    sync.Mutex
	last  nicCounters
	have  bool
	speed NetSpeed
}

type nicCounters struct {
	at     time.Time
	rx, tx uint64
}

func (m *Manager) StartNetSpeedSampler() {
	go m.runNetSpeedSampler()
}

func (m *Manager) runNetSpeedSampler() {
	m.sampleNetSpeed()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-t.C:
			m.sampleNetSpeed()
		}
	}
}

func (m *Manager) NetSpeed() NetSpeed {
	m.netSpeed.mu.Lock()
	defer m.netSpeed.mu.Unlock()
	return m.netSpeed.speed
}

func (m *Manager) sampleNetSpeed() {
	rx, tx, err := readNICCounters()
	now := time.Now()
	m.netSpeed.mu.Lock()
	defer m.netSpeed.mu.Unlock()
	if err != nil {
		return
	}
	cur := nicCounters{at: now, rx: rx, tx: tx}
	if m.netSpeed.have {
		m.netSpeed.speed = rateFromCounters(m.netSpeed.last, cur)
	}
	m.netSpeed.last = cur
	m.netSpeed.have = true
}

func rateFromCounters(prev, cur nicCounters) NetSpeed {
	dt := cur.at.Sub(prev.at).Seconds()
	if dt <= 0 {
		return NetSpeed{}
	}
	var up, down float64
	if cur.tx >= prev.tx {
		up = float64(cur.tx-prev.tx) / dt
	}
	if cur.rx >= prev.rx {
		down = float64(cur.rx-prev.rx) / dt
	}
	return NetSpeed{UploadBps: up, DownloadBps: down}
}

// parseProcNetDev sums non-loopback interface byte counters from /proc/net/dev.
func parseProcNetDev(r io.Reader) (rx, tx uint64, err error) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" || name == "lo" {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		in, err1 := strconv.ParseUint(fields[0], 10, 64)
		out, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		rx += in
		tx += out
	}
	return rx, tx, sc.Err()
}
