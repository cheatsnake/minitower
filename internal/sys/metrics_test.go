package sys

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// scriptRunner replays successive canned outputs per command.
type scriptRunner struct {
	cues  map[string][]string
	calls map[string]int
}

func newScriptRunner(cues map[string][]string) *scriptRunner {
	return &scriptRunner{cues: cues, calls: make(map[string]int)}
}

func (s *scriptRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	key := strings.TrimSpace(name + " " + strings.Join(args, " "))
	i := s.calls[key]
	s.calls[key] = i + 1
	queue := s.cues[key]
	if i >= len(queue) {
		return "", errors.New("no canned output for " + key)
	}
	return queue[i], nil
}

// Canned system output for the bar reads. The two stat rounds give a
// busy delta of 50 ticks in a total delta of 200, so the second read
// reports 25 percent cpu.
const (
	statRound1 = "cpu  100 20 80 780 20 0 0 0 0 0\ncpu0 1 2 3 4 5 6 7 0 0 0\n"
	statRound2 = "cpu  135 20 95 925 25 0 0 0 0 0\n"

	netRound1 = "Inter-|   Receive                       |  Transmit\n" +
		" eth0: 1000000 2000 0 0 0 0 0 0 500000 1800 0 0 0 0 0 0\n" +
		"   lo: 999999 9999 0 0 0 0 0 0 999999 9999 0 0 0 0 0 0\n"
	netRound2 = " eth0: 3000000 4000 0 0 0 0 0 0 900000 3600 0 0 0 0 0 0\n"
	netReset  = " eth0: 100 1 0 0 0 0 0 0 100 1 0 0 0 0 0 0\n" // counters dropped

	meminfoOut = "MemTotal:       10000000 kB\nMemFree:         2000000 kB\nMemAvailable:   6000000 kB\n"
	loadavgOut = "0.52 0.58 0.59 1/321 12345\n"
	uptimeOut  = "93672 352383\n"
	dfOut      = "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/vda1 41152812 29035124 9950564 75% /\n"
	whoOut     = "alice pts/0 2026-11-22 10:00 (10.0.0.5)\nbob pts/1 2026-11-22 10:05 (10.0.0.9)\n"
)

// barCues builds the canned command outputs for the given stat and
// netdev rounds. The plain values repeat for every round.
func barCues(stats, nets []string) map[string][]string {
	cues := map[string][]string{
		"cat /proc/stat":    stats,
		"cat /proc/net/dev": nets,
	}
	for key, out := range map[string]string{
		"cat /proc/meminfo": meminfoOut,
		"cat /proc/loadavg": loadavgOut,
		"cat /proc/uptime":  uptimeOut,
		"df -P /":           dfOut,
		"who":               whoOut,
	} {
		cues[key] = []string{out, out, out}
	}
	return cues
}

// fixedClock returns a sampler clock that steps through the given
// times, so rate tests do not depend on the real clock.
func fixedClock(times *[]time.Time) func() time.Time {
	return func() time.Time {
		t := (*times)[0]
		*times = (*times)[1:]
		return t
	}
}

func TestSamplerReads(t *testing.T) {
	times := []time.Time{time.Unix(1000, 0), time.Unix(1002, 0)}
	s := NewSampler()
	s.nowFn = fixedClock(&times)
	run := newScriptRunner(barCues(
		[]string{statRound1, statRound2},
		[]string{netRound1, netRound2},
	))

	// First read: the counters only set the baseline.
	m, err := s.Sample(context.Background(), run)
	if err != nil {
		t.Fatalf("first sample: %v", err)
	}
	if m.CPU != MetricsUnknown || m.NetDown != MetricsUnknown || m.NetUp != MetricsUnknown {
		t.Errorf("first read rates = %+v, want unknown", m)
	}
	if m.RAM != 40 {
		t.Errorf("ram = %d, want 40", m.RAM)
	}
	if m.Disk != 75 {
		t.Errorf("disk = %d, want 75", m.Disk)
	}
	if m.Uptime != 93672*time.Second {
		t.Errorf("uptime = %v, want 93672s", m.Uptime)
	}
	if m.Load1 != 0.52 || m.Procs != 321 {
		t.Errorf("load/procs = %v/%d, want 0.52/321", m.Load1, m.Procs)
	}
	if m.Users != 2 {
		t.Errorf("users = %d, want 2 sessions", m.Users)
	}

	// Second read: the rates are the deltas over the two seconds.
	m, err = s.Sample(context.Background(), run)
	if err != nil {
		t.Fatalf("second sample: %v", err)
	}
	if m.CPU != 25 {
		t.Errorf("cpu = %v, want 25", m.CPU)
	}
	if m.NetDown != 1000000 || m.NetUp != 200000 {
		t.Errorf("net = %v/%v, want 1000000/200000 bytes per second", m.NetDown, m.NetUp)
	}
}

func TestSamplerKeepsRatesUnknownOnCounterDrop(t *testing.T) {
	times := []time.Time{time.Unix(1000, 0), time.Unix(1001, 0)}
	s := NewSampler()
	s.nowFn = fixedClock(&times)
	run := newScriptRunner(barCues(
		[]string{statRound1, statRound2},
		[]string{netRound1, netReset},
	))
	if _, err := s.Sample(context.Background(), run); err != nil {
		t.Fatalf("first sample: %v", err)
	}
	m, err := s.Sample(context.Background(), run)
	if err != nil {
		t.Fatalf("second sample: %v", err)
	}
	if m.NetDown != MetricsUnknown || m.NetUp != MetricsUnknown {
		t.Errorf("rates after a counter drop = %v/%v, want unknown", m.NetDown, m.NetUp)
	}
	if m.CPU != 25 {
		t.Errorf("cpu = %v, want 25 (the drop only hits the network)", m.CPU)
	}
}

func TestSamplerReadError(t *testing.T) {
	s := NewSampler()
	run := newScriptRunner(barCues(
		[]string{statRound1},
		[]string{netRound1},
	))
	delete(run.cues, "df -P /") // one command fails: the read fails whole
	m, err := s.Sample(context.Background(), run)
	if err == nil {
		t.Fatal("a failed command should fail the read")
	}
	if m != NoMetrics {
		t.Errorf("failed read metrics = %+v, want NoMetrics", m)
	}
}

func TestParseProcStat(t *testing.T) {
	s, ok := parseProcStat(statRound1)
	if !ok {
		t.Fatal("the cpu line should parse")
	}
	if s.total != 1000 || s.busy != 200 {
		t.Errorf("sample = %+v, want total 1000 busy 200", s)
	}
	if _, ok := parseProcStat("intr 100\n"); ok {
		t.Error("input without a cpu line should not parse")
	}
	if _, ok := parseProcStat("cpu 100 20 80 780 20 0 0 0 x 0\n"); ok {
		t.Error("a broken number should not parse")
	}
}

func TestParseMeminfo(t *testing.T) {
	s, ok := parseMeminfo(meminfoOut)
	if !ok {
		t.Fatal("meminfo should parse")
	}
	if s.total != 10000000*1024 || s.avail != 6000000*1024 {
		t.Errorf("sample = %+v, want 10000000/6000000 kB", s)
	}
	if _, ok := parseMeminfo("MemTotal: 100 kB\n"); ok {
		t.Error("missing MemAvailable should not parse")
	}
}

func TestParseLoadavg(t *testing.T) {
	s, ok := parseLoadavg(loadavgOut)
	if !ok {
		t.Fatal("loadavg should parse")
	}
	if s.load1 != 0.52 || s.procs != 321 {
		t.Errorf("sample = %+v, want load 0.52 and 321 procs", s)
	}
	if _, ok := parseLoadavg("0.52 0.58 0.59\n"); ok {
		t.Error("a line without the process field should not parse")
	}
	if s, ok := parseLoadavg("0.52 0.58 0.59 321 5\n"); !ok || s.procs != MetricsUnknown {
		t.Errorf("procs without a slash = %+v, want unknown", s)
	}
}

func TestParseUptime(t *testing.T) {
	if up, ok := parseUptime(uptimeOut); !ok || up != 93672*time.Second {
		t.Errorf("uptime = %v (ok %v), want 93672s", up, ok)
	}
	if _, ok := parseUptime("not a number\n"); ok {
		t.Error("broken uptime should not parse")
	}
	if _, ok := parseUptime(""); ok {
		t.Error("empty uptime should not parse")
	}
}

func TestParseNetDev(t *testing.T) {
	s, ok := parseNetDev(netRound1)
	if !ok {
		t.Fatal("netdev should parse")
	}
	if s.down != 1000000 || s.up != 500000 {
		t.Errorf("sample = %+v, want eth0 only: 1000000/500000", s)
	}
	if _, ok := parseNetDev(" lo: 1 1 0 0 0 0 0 0 1 1 0 0 0 0 0 0\n"); ok {
		t.Error("loopback only should give no sample")
	}
}

func TestParseDFRoot(t *testing.T) {
	if pct, ok := parseDFRoot(dfOut); !ok || pct != 75 {
		t.Errorf("disk = %d (ok %v), want 75", pct, ok)
	}
	if _, ok := parseDFRoot("Filesystem 1024-blocks Used Available Capacity Mounted on\n"); ok {
		t.Error("header only should not parse")
	}
	if _, ok := parseDFRoot("fs 1 1 1 notanumber /\n"); ok {
		t.Error("a broken capacity should not parse")
	}
}

func TestParseSessions(t *testing.T) {
	if got := parseSessions(whoOut); got != 2 {
		t.Errorf("sessions = %d, want 2", got)
	}
	if got := parseSessions(""); got != 0 {
		t.Errorf("empty who = %d, want 0", got)
	}
}
