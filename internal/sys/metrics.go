package sys

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// MetricsUnknown marks a bar value that has not been read yet.
const MetricsUnknown = -1

// Metrics holds the live values of the status bar. A value equal to
// MetricsUnknown has not been read yet, and the bar shows the
// placeholder text of its item instead.
type Metrics struct {
	CPU     float64       // percent of cpu time not idle
	RAM     int           // percent of memory in use
	Disk    int           // percent of the root filesystem in use
	Uptime  time.Duration // time since boot
	Load1   float64       // one minute load average
	Users   int           // logged-in sessions
	NetDown float64       // bytes per second received
	NetUp   float64       // bytes per second sent
	Procs   int           // processes known to the kernel
}

// NoMetrics is the bar state before the first good read: every value
// is unknown.
var NoMetrics = Metrics{
	CPU:     MetricsUnknown,
	RAM:     MetricsUnknown,
	Disk:    MetricsUnknown,
	Uptime:  MetricsUnknown,
	Load1:   MetricsUnknown,
	Users:   MetricsUnknown,
	NetDown: MetricsUnknown,
	NetUp:   MetricsUnknown,
	Procs:   MetricsUnknown,
}

// Sampler reads the bar values from the system. The cpu and network
// values are deltas, so the sampler keeps the previous /proc/stat and
// /proc/net/dev reads between calls.
type Sampler struct {
	stat   cpuSample
	statOK bool
	net    netSample
	netOK  bool
	at     time.Time // read time of the previous sample
	nowFn  func() time.Time
}

// NewSampler returns a sampler ready for its first read.
func NewSampler() *Sampler {
	return &Sampler{nowFn: time.Now}
}

// Sample reads all bar values through the runner. The first call only
// sets the baseline, so the cpu and network rates stay unknown until
// the second call. A failed command fails the whole read.
func (s *Sampler) Sample(ctx context.Context, run Runner) (Metrics, error) {
	outs, err := readMetrics(ctx, run)
	if err != nil {
		return NoMetrics, err
	}

	m := NoMetrics
	if mem, ok := parseMeminfo(outs.meminfo); ok && mem.total > 0 {
		m.RAM = int(100 * (mem.total - mem.avail) / mem.total)
	}
	if load, ok := parseLoadavg(outs.loadavg); ok {
		if load.load1 >= 0 {
			m.Load1 = load.load1
		}
		if load.procs >= 0 {
			m.Procs = load.procs
		}
	}
	if up, ok := parseUptime(outs.uptime); ok {
		m.Uptime = up
	}
	if pct, ok := parseDFRoot(outs.df); ok {
		m.Disk = pct
	}
	m.Users = parseSessions(outs.who)

	// The cpu and network rates are deltas against the previous read.
	now := s.nowFn()
	stat, statOK := parseProcStat(outs.stat)
	net, netOK := parseNetDev(outs.netdev)
	if now.After(s.at) {
		elapsed := now.Sub(s.at)
		if statOK && s.statOK && stat.total > s.stat.total {
			m.CPU = 100 * (stat.busy - s.stat.busy) / (stat.total - s.stat.total)
		}
		if netOK && s.netOK && net.down >= s.net.down && net.up >= s.net.up {
			m.NetDown = (net.down - s.net.down) / elapsed.Seconds()
			m.NetUp = (net.up - s.net.up) / elapsed.Seconds()
		}
	}
	s.stat, s.statOK = stat, statOK
	s.net, s.netOK = net, netOK
	s.at = now
	return m, nil
}

// metricOutputs groups the raw output of the bar reads.
type metricOutputs struct {
	stat    string
	meminfo string
	loadavg string
	uptime  string
	netdev  string
	df      string
	who     string
}

// readMetrics runs every bar command. The first failed command stops
// the read.
func readMetrics(ctx context.Context, run Runner) (metricOutputs, error) {
	var outs metricOutputs
	var err error
	if outs.stat, err = run.Run(ctx, "cat", "/proc/stat"); err != nil {
		return outs, err
	}
	if outs.meminfo, err = run.Run(ctx, "cat", "/proc/meminfo"); err != nil {
		return outs, err
	}
	if outs.loadavg, err = run.Run(ctx, "cat", "/proc/loadavg"); err != nil {
		return outs, err
	}
	if outs.uptime, err = run.Run(ctx, "cat", "/proc/uptime"); err != nil {
		return outs, err
	}
	if outs.netdev, err = run.Run(ctx, "cat", "/proc/net/dev"); err != nil {
		return outs, err
	}
	if outs.df, err = run.Run(ctx, "df", "-P", "/"); err != nil {
		return outs, err
	}
	if outs.who, err = run.Run(ctx, "who"); err != nil {
		return outs, err
	}
	return outs, nil
}

// cpuSample is the cpu time line of /proc/stat.
type cpuSample struct {
	total float64 // all cpu ticks
	busy  float64 // ticks not idle
}

// parseProcStat reads the first cpu line of /proc/stat output. Broken
// input gives no sample.
func parseProcStat(out string) (cpuSample, bool) {
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 9 || fields[0] != "cpu" {
			continue // per-core lines and other counters never match
		}
		vals := make([]float64, len(fields)-1)
		ok := true
		for i, f := range fields[1:] {
			v, err := strconv.ParseFloat(f, 64)
			if err != nil {
				ok = false
				break
			}
			vals[i] = v
		}
		if !ok {
			continue
		}
		var s cpuSample
		for _, v := range vals[:8] { // guest time is already in user
			s.total += v
		}
		s.busy = s.total - vals[3] - vals[4] // minus idle and iowait
		return s, true
	}
	return cpuSample{}, false
}

// memSample is the memory size data of /proc/meminfo.
type memSample struct {
	total int64 // bytes
	avail int64 // bytes
}

// parseMeminfo reads MemTotal and MemAvailable from /proc/meminfo
// output. Broken lines are skipped.
func parseMeminfo(out string) (memSample, bool) {
	var s memSample
	gotTotal, gotAvail := false, false
	for line := range strings.SplitSeq(out, "\n") {
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(value)
		if len(fields) < 2 || fields[1] != "kB" {
			continue
		}
		v, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSpace(name) {
		case "MemTotal":
			s.total, gotTotal = v*1024, true
		case "MemAvailable":
			s.avail, gotAvail = v*1024, true
		}
	}
	return s, gotTotal && gotAvail
}

// loadSample is one /proc/loadavg line.
type loadSample struct {
	load1 float64 // MetricsUnknown when the line has no process count
	procs int
}

// parseLoadavg reads the one minute load and the process count from
// /proc/loadavg output. Broken lines are skipped.
func parseLoadavg(out string) (loadSample, bool) {
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		load, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			continue
		}
		s := loadSample{load1: load, procs: MetricsUnknown}
		if _, total, ok := strings.Cut(fields[3], "/"); ok {
			if procs, err := strconv.Atoi(total); err == nil {
				s.procs = procs
			}
		}
		return s, true
	}
	return loadSample{}, false
}

// parseUptime reads the time since boot from /proc/uptime output.
func parseUptime(out string) (time.Duration, bool) {
	fields := strings.Fields(out)
	if len(fields) < 1 {
		return 0, false
	}
	secs, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(secs * float64(time.Second)), true
}

// netSample is the summed interface counter data of /proc/net/dev.
type netSample struct {
	down float64 // bytes received
	up   float64 // bytes sent
}

// parseNetDev sums the received and sent bytes of every interface but
// the loopback. Broken lines are skipped.
func parseNetDev(out string) (netSample, bool) {
	var s netSample
	ok := false
	for line := range strings.SplitSeq(out, "\n") {
		name, rest, found := strings.Cut(line, ":")
		if !found {
			continue // header lines carry no counters
		}
		if strings.TrimSpace(name) == "lo" {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		down, errDown := strconv.ParseFloat(fields[0], 64)
		up, errUp := strconv.ParseFloat(fields[8], 64)
		if errDown != nil || errUp != nil {
			continue
		}
		s.down += down
		s.up += up
		ok = true
	}
	return s, ok
}

// parseDFRoot reads the capacity of the root filesystem from the
// output of `df -P /`.
func parseDFRoot(out string) (int, bool) {
	var last string
	for line := range strings.SplitSeq(out, "\n") {
		if strings.TrimSpace(line) != "" {
			last = line
		}
	}
	fields := strings.Fields(last)
	if len(fields) < 6 {
		return 0, false
	}
	pct, err := strconv.Atoi(strings.TrimSuffix(fields[4], "%"))
	if err != nil || pct < 0 || pct > 100 {
		return 0, false
	}
	return pct, true
}

// parseSessions counts the logged-in sessions of `who` output.
func parseSessions(out string) int {
	n := 0
	for line := range strings.SplitSeq(out, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}
