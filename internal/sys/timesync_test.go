package sys

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"testing"
	"time"
)

const timedateShowFixture = `Timezone=Europe/Berlin
LocalRTC=no
CanNTP=yes
NTP=yes
NTPSynchronized=yes
TimeUSec=Sat 2026-11-28 15:09:01 +03
RTCTimeUSec=Sat 2026-11-28 12:09:01 UTC
`

const chronyTrackingFixture = `Reference ID    : CB00710F (foo.example.net)
Stratum         : 3
Ref time (UTC)  : Fri Jan 27 09:49:17 2017
System time     : 0.000006523 seconds slow of NTP time
Last offset     : -0.000006747 seconds
RMS offset      : 0.000035822 seconds
Frequency       : 3.225 ppm slow
`

const (
	timedateCmd = "timedatectl show"
	chronyCmd   = "chronyc tracking"
)

func TestParseTimedateShow(t *testing.T) {
	state, ok := ParseTimedateShow(timedateShowFixture)
	if !ok {
		t.Fatal("a full answer should parse")
	}
	if !state.NTP || !state.Synced {
		t.Errorf("state = %+v, want sync on and the clock synced", state)
	}
}

func TestParseTimedateShowOff(t *testing.T) {
	state, ok := ParseTimedateShow("NTP=no\nNTPSynchronized=no\n")
	if !ok || state.NTP || state.Synced {
		t.Errorf("state = %+v ok = %v, want sync off", state, ok)
	}
}

func TestParseTimedateShowBroken(t *testing.T) {
	for name, out := range map[string]string{
		"empty":   "",
		"one key": "NTP=yes\n",
		"no keys": "Timezone=UTC\n",
	} {
		if _, ok := ParseTimedateShow(out); ok {
			t.Errorf("%s: should not parse a full state", name)
		}
	}
}

func TestParseChronyOffset(t *testing.T) {
	for name, c := range map[string]struct {
		in   string
		want time.Duration
	}{
		"fast": {in: "System time     : 5.500000000 seconds fast of NTP time\n", want: 5500 * time.Millisecond},
		"slow": {in: "System time     : 5.500000000 seconds slow of NTP time\n", want: 5500 * time.Millisecond},
	} {
		offset, ok := ParseChronyOffset(c.in)
		if !ok || offset != c.want {
			t.Errorf("%s: offset = %v ok = %v, want %v", name, offset, ok, c.want)
		}
	}
}

func TestParseChronyOffsetBroken(t *testing.T) {
	for name, out := range map[string]string{
		"empty":        "",
		"no daemon":    "501 Cannot talk to daemon\n",
		"bad number":   "System time     : soon seconds fast of NTP time\n",
		"no direction": "System time     : 0.5 seconds of NTP time\n",
		"no unit":      "System time     : 0.5 fast of NTP time\n",
		"negative":     "System time     : -0.5 seconds fast of NTP time\n",
	} {
		if offset, ok := ParseChronyOffset(out); ok {
			t.Errorf("%s: offset = %v, want no offset", name, offset)
		}
	}
}

func TestReadTimeSync(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		timedateCmd: {out: timedateShowFixture},
		chronyCmd:   {out: chronyTrackingFixture},
	}}
	read := ReadTimeSync(context.Background(), run)
	if read.Err != nil {
		t.Fatalf("read time sync: %v", read.Err)
	}
	if !read.NTP || !read.Synced || !read.OffsetKnown {
		t.Errorf("read = %+v, want sync on, synced, offset known", read)
	}
	if read.Offset <= 0 {
		t.Errorf("offset = %v, want the chrony value", read.Offset)
	}
}

func TestReadTimeSyncNoChrony(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		timedateCmd: {out: timedateShowFixture},
		chronyCmd:   {err: fmt.Errorf("run chronyc: %w", exec.ErrNotFound)},
	}}
	read := ReadTimeSync(context.Background(), run)
	if read.Err != nil {
		t.Fatalf("a missing chrony is a state: %v", read.Err)
	}
	if read.OffsetKnown {
		t.Error("offset known = true, want false without chrony")
	}
}

func TestReadTimeSyncError(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		timedateCmd: {err: errors.New("timedatectl failed")},
	}}
	if read := ReadTimeSync(context.Background(), run); read.Err == nil {
		t.Error("a failed state read should keep its error")
	}
}

func TestReadTimeSyncNoState(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		timedateCmd: {out: "\n"},
	}}
	if read := ReadTimeSync(context.Background(), run); read.Err == nil {
		t.Error("an empty answer should report its own error")
	}
}
