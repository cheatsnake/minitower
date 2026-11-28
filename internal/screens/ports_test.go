package screens

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// The ports fixtures: sshd (a system port), node (an app with an
// allow rule), postgres (an app without a rule, bound to loopback),
// and a Docker proxy.
const portsSSFixture = `tcp   LISTEN 0      128          0.0.0.0:22        0.0.0.0:*    users:(("sshd",pid=489,fd=3))
tcp   LISTEN 0      511          0.0.0.0:3000      0.0.0.0:*    users:(("node",pid=1234,fd=20))
tcp   LISTEN 0      4096         0.0.0.0:8080      0.0.0.0:*    users:(("docker-proxy",pid=2222,fd=4))
tcp   LISTEN 0      128        127.0.0.1:5432      0.0.0.0:*    users:(("postgres",pid=777,fd=7))
`

const portsPSFixture = `    489 root     sshd: /usr/sbin/sshd -D
   1234 deploy   node server.js
   2222 root     /usr/bin/docker-proxy -proto tcp -host-ip 0.0.0.0 -host-port 8080
    777 postgres /usr/lib/postgresql/16/bin/postgres -D /var/lib/postgresql/16/main
`

const portsUFWFixture = `Status: active
Logging: on (low)
Default: deny (incoming), allow (outgoing), disabled (routed)
New profiles: skip

To                         Action      From
--                         ------      ----
22/tcp                     ALLOW       Anywhere
3000/tcp                   ALLOW       Anywhere
`

const portsDockerFixture = `web|0.0.0.0:8080->80/tcp
`

// portsRunner answers every read of the ports screen.
func portsRunner() *stubRunner {
	return &stubRunner{answers: map[string]stubResult{
		"ss -H -tulpn": {out: portsSSFixture},
		"ps -ww -o pid=,user=,args= -p 489,1234,2222,777": {out: portsPSFixture},
		"ufw status verbose":                              {out: portsUFWFixture},
		"docker ps --format {{.Names}}|{{.Ports}}":        {out: portsDockerFixture},
	}}
}

// loadedPorts returns a screen with the fixture read applied.
func loadedPorts(t *testing.T, act sys.Streamer) *Ports {
	t.Helper()
	p := NewPorts(portsRunner(), act)
	p.Update(p.Init()())
	return p
}

// cursorToPort walks the cursor of the active tab onto a port number.
func cursorToPort(t *testing.T, p *Ports, port int) {
	t.Helper()
	for range 32 {
		if got, ok := p.focusedPort(); ok && got.Port == port {
			return
		}
		p.Update(Input{Kind: InputDown})
	}
	t.Fatalf("the cursor never reached port %d", port)
}

// openDetail presses enter on the focused row and returns the actions
// of the detail page.
func openDetail(t *testing.T, p *Ports) []portAction {
	t.Helper()
	p.Update(Input{Kind: InputSelect})
	if p.mode != portsDetail {
		t.Fatal("enter should open the detail page")
	}
	return p.detailActions()
}

// runPortsWindow starts the pending command, feeds every event back,
// and runs the reload that follows the end.
func runPortsWindow(t *testing.T, p *Ports) {
	t.Helper()
	action, ok := p.ActionView()
	if !ok || action.State != ActionPending {
		t.Fatalf("window = %+v, want a pending one", action)
	}
	_, cmd := p.Update(Input{Kind: InputSelect})
	if cmd == nil {
		t.Fatal("enter on a pending window should start the command")
	}
	for range 1000 {
		msg, ok := cmd().(actionEventMsg)
		if !ok {
			t.Fatalf("the stream produced %T, want actionEventMsg", msg)
		}
		_, next := p.Update(msg)
		if msg.event.Done {
			if next != nil {
				p.Update(next())
			}
			return
		}
		if next == nil {
			t.Fatal("the stream stopped before its end")
		}
		cmd = next
	}
}

func TestPortsInitLoads(t *testing.T) {
	p := NewPorts(portsRunner(), nil)
	msg := p.Init()()
	loaded, ok := msg.(portsLoaded)
	if !ok {
		t.Fatalf("Init produced %T, want portsLoaded", msg)
	}
	if loaded.read.PortsErr != nil || loaded.read.UFWErr != nil || loaded.read.DockerErr != nil {
		t.Fatalf("read errors: ports %v, ufw %v, docker %v",
			loaded.read.PortsErr, loaded.read.UFWErr, loaded.read.DockerErr)
	}
	if len(loaded.read.Ports) != 4 {
		t.Fatalf("got %d ports, want 4", len(loaded.read.Ports))
	}
	if loaded.read.UFW.State != sys.UFWActive {
		t.Errorf("ufw = %+v, want active", loaded.read.UFW)
	}
}

func TestPortsTabs(t *testing.T) {
	p := loadedPorts(t, nil)
	if p.tab != portsTabApps {
		t.Fatalf("tab = %d, want the apps tab", p.tab)
	}
	apps, system := p.tabs[portsTabApps], p.tabs[portsTabSystem]
	if len(apps.ports) != 3 || len(system.ports) != 1 {
		t.Fatalf("apps = %d, system = %d ports, want 3 and 1", len(apps.ports), len(system.ports))
	}
	if system.ports[0].Process != "sshd" {
		t.Errorf("system tab = %+v, want sshd", system.ports[0])
	}
	// The apps sort by port: node, postgres, docker.
	if apps.ports[0].Port != 3000 || apps.ports[1].Port != 5432 || apps.ports[2].Port != 8080 {
		t.Errorf("apps order = %+v", apps.ports)
	}

	// Right switches to the system tab, right again wraps.
	p.Update(Input{Kind: InputRight})
	if p.tab != portsTabSystem {
		t.Fatalf("tab = %d, want the system tab", p.tab)
	}
	p.Update(Input{Kind: InputRight})
	if p.tab != portsTabApps {
		t.Fatalf("tab = %d, want a wrap to apps", p.tab)
	}
	p.Update(Input{Kind: InputLeft})
	if p.tab != portsTabSystem {
		t.Fatalf("tab = %d, want the system tab", p.tab)
	}
}

func TestPortsTableView(t *testing.T) {
	p := loadedPorts(t, nil)
	p.Update(Focus{On: true})
	frame := p.View(80, 24)
	joined := frameText(frame)
	for _, want := range []string{
		"Apps (3)", "System (1)",
		"PORT", "ADDRESS", "PROTO", "STATE", "FIREWALL", "PROCESS",
		"3000", "0.0.0.0", "node (1234)", "open",
		"5432", "127.0.0.1", "postgres (777)", "local",
		"8080", "docker (web)", "docker △",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q: %q", want, joined)
		}
	}
	// A healthy firewall shows no success line.
	if strings.Contains(joined, "ufw is active") {
		t.Errorf("view kept the firewall success line: %q", joined)
	}
	// The tab row is a strip of solid chips: the active one on the
	// selected background with a mark, the inactive one on the bar
	// background.
	tabs := frame.Lines[0]
	if tabs[0].Text != " Apps (3) " || tabs[0].Style != view.StyleTabActive {
		t.Errorf("active tab = %+v", tabs[0])
	}
	if tabs[2].Text != " System (1) " || tabs[2].Style != view.StyleTab {
		t.Errorf("inactive tab = %+v", tabs[2])
	}

	// The focused pane paints the cursor row as a bar.
	selected := false
	for _, line := range frame.Lines {
		if len(line) == 1 && line[0].Style == view.StyleSelected {
			selected = true
		}
	}
	if !selected {
		t.Error("the focused pane should paint the cursor row as a bar")
	}

	// The cursor starts on node, so the Docker hint stays away.
	if strings.Contains(joined, "Docker rules run before ufw rules") {
		t.Errorf("the hint should wait for the docker row: %q", joined)
	}
	cursorToPort(t, p, 8080)
	joined = frameText(p.View(80, 24))
	if !strings.Contains(joined, "Docker rules run before ufw rules") {
		t.Errorf("the docker row should carry the hint: %q", joined)
	}
}

func TestPortsDetail(t *testing.T) {
	p := loadedPorts(t, nil)
	cursorToPort(t, p, 3000)
	actions := openDetail(t, p)
	if len(actions) != 3 {
		t.Fatalf("actions = %v, want remove-allow and two kills", actions)
	}
	if actions[0].kind != portActionRemoveAllow || actions[1].kind != portActionKill || actions[2].kind != portActionKillForce {
		t.Errorf("actions = %+v", actions)
	}
	joined := frameText(p.View(80, 24))
	for _, want := range []string{
		"Port 3000 tcp",
		"node (pid 1234), user deploy",
		"node server.js",
		"open: rule 3000/tcp ALLOW Anywhere",
		"Remove allow rule",
		"Kill process (SIGTERM)",
		"Force kill (SIGKILL)",
		"esc back",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("detail lost %q: %q", want, joined)
		}
	}

	// Esc goes back to the table.
	p.Update(Input{Kind: InputBack})
	if p.mode != portsTable {
		t.Errorf("mode = %d after esc, want the table", p.mode)
	}

	// A loopback bind is never reachable from the network, so the
	// firewall does not govern it.
	cursorToPort(t, p, 5432)
	actions = openDetail(t, p)
	if len(actions) != 4 || actions[0].kind != portActionAllow || actions[1].kind != portActionDeny {
		t.Fatalf("actions = %+v, want allow, deny, and two kills", actions)
	}
	joined = frameText(p.View(80, 24))
	if !strings.Contains(joined, "local only: not reachable from the network") {
		t.Errorf("detail lost the loopback note: %q", joined)
	}
	p.Update(Input{Kind: InputBack})
}

func TestPortsDetailDefaultPolicy(t *testing.T) {
	p := NewPorts(errRunner{}, nil)
	p.Update(portsLoaded{read: sys.PortsRead{
		Ports: []sys.ListenPort{{Proto: "tcp", State: "LISTEN", Addr: "0.0.0.0", Port: 9000, Process: "app", PID: 42}},
		UFW:   sys.UFWStatus{State: sys.UFWActive, DefaultIn: "deny"},
	}})
	actions := openDetail(t, p)
	if len(actions) != 4 || actions[0].kind != portActionAllow || actions[1].kind != portActionDeny {
		t.Fatalf("actions = %+v, want allow, deny, and two kills", actions)
	}
	joined := frameText(p.View(80, 24))
	if !strings.Contains(joined, "blocked: the default policy is deny") {
		t.Errorf("detail lost the default policy: %q", joined)
	}
}

func TestPortsSystemDaemonDetail(t *testing.T) {
	p := loadedPorts(t, nil)
	p.Update(Input{Kind: InputRight})
	actions := openDetail(t, p)
	if len(actions) != 3 {
		t.Fatalf("actions = %+v, want remove-allow and two kills", actions)
	}
	joined := frameText(p.View(80, 24))
	if !strings.Contains(joined, "A system service: systemd may start it again after a kill.") {
		t.Errorf("detail lost the system service warning: %q", joined)
	}
}

func TestPortsDockerDetail(t *testing.T) {
	p := loadedPorts(t, nil)
	cursorToPort(t, p, 8080)
	actions := openDetail(t, p)
	if len(actions) != 1 || actions[0].kind != portActionStop {
		t.Fatalf("actions = %+v, want only the container stop", actions)
	}
	joined := frameText(p.View(80, 24))
	for _, want := range []string{
		"Container", "web",
		"docker: ufw does not govern this port",
		"Docker rules run before ufw rules",
		"DOCKER-USER",
		"Stop container",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("docker detail lost %q: %q", want, joined)
		}
	}
}

func TestPortsActionWindow(t *testing.T) {
	stream := &streamStub{lines: []string{"Rule added"}}
	p := loadedPorts(t, stream)
	cursorToPort(t, p, 5432)
	openDetail(t, p)

	// Enter opens the pending window of the marked action.
	p.Update(Input{Kind: InputSelect})
	action, ok := p.ActionView()
	if !ok || action.State != ActionPending {
		t.Fatalf("window = %+v, want pending", action)
	}
	if action.Title != "Open port 5432 in the firewall" {
		t.Errorf("title = %q", action.Title)
	}
	if action.Command != "ufw allow 5432/tcp" {
		t.Errorf("command = %q", action.Command)
	}

	runPortsWindow(t, p)
	if len(stream.commands) != 1 || stream.commands[0] != "ufw allow 5432/tcp" {
		t.Errorf("stream commands = %v", stream.commands)
	}
	action, ok = p.ActionView()
	if !ok || action.State != ActionDone {
		t.Fatalf("window = %+v, want done", action)
	}
	if p.mode != portsTable {
		t.Errorf("mode = %d after the action, want the table", p.mode)
	}
	joined := frameText(p.View(80, 24))
	if !strings.Contains(joined, "Port 5432 is open.") {
		t.Errorf("view lost the result note: %q", joined)
	}

	// Enter closes the finished window and keeps the note.
	p.Update(Input{Kind: InputSelect})
	if _, ok := p.ActionView(); ok {
		t.Error("enter should close the finished window")
	}
	if !strings.Contains(frameText(p.View(80, 24)), "Port 5432 is open.") {
		t.Error("closing the window should keep the note")
	}
}

func TestPortsKillAction(t *testing.T) {
	stream := &streamStub{}
	p := loadedPorts(t, stream)
	cursorToPort(t, p, 3000)
	openDetail(t, p)

	// The first action is the firewall change; the kill comes next.
	p.Update(Input{Kind: InputDown})
	p.Update(Input{Kind: InputSelect})
	action, ok := p.ActionView()
	if !ok || action.Command != "kill 1234" {
		t.Fatalf("window = %+v, want the kill command", action)
	}
	runPortsWindow(t, p)
	if len(stream.commands) != 1 || stream.commands[0] != "kill 1234" {
		t.Errorf("stream commands = %v", stream.commands)
	}
	if !strings.Contains(frameText(p.View(80, 24)), "SIGTERM sent to node (pid 1234).") {
		t.Errorf("view lost the kill note: %q", frameText(p.View(80, 24)))
	}

	// Close the finished window, then ask for the force kill.
	p.Update(Input{Kind: InputSelect})
	openDetail(t, p)
	p.Update(Input{Kind: InputDown})
	p.Update(Input{Kind: InputDown})
	p.Update(Input{Kind: InputSelect})
	action, ok = p.ActionView()
	if !ok || action.Command != "kill -9 1234" {
		t.Fatalf("window = %+v, want the force kill command", action)
	}
}

func TestPortsDockerStopAction(t *testing.T) {
	stream := &streamStub{}
	p := loadedPorts(t, stream)
	cursorToPort(t, p, 8080)
	openDetail(t, p)
	p.Update(Input{Kind: InputSelect})
	action, ok := p.ActionView()
	if !ok || action.Command != "docker stop web" {
		t.Fatalf("window = %+v, want the container stop", action)
	}
	runPortsWindow(t, p)
	if len(stream.commands) != 1 || stream.commands[0] != "docker stop web" {
		t.Errorf("stream commands = %v", stream.commands)
	}
	if !strings.Contains(frameText(p.View(80, 24)), "Container web stopped.") {
		t.Errorf("view lost the stop note: %q", frameText(p.View(80, 24)))
	}
}

func TestPortsActionFailure(t *testing.T) {
	stream := &streamStub{err: errors.New("exit status 1")}
	p := loadedPorts(t, stream)
	cursorToPort(t, p, 5432)
	openDetail(t, p)
	p.Update(Input{Kind: InputSelect})
	runPortsWindow(t, p)
	joined := frameText(p.View(80, 24))
	if !strings.Contains(joined, "Open failed: exit status 1") {
		t.Errorf("view lost the failure note: %q", joined)
	}
}

func TestPortsBusy(t *testing.T) {
	p := loadedPorts(t, &streamStub{})
	cursorToPort(t, p, 5432)
	openDetail(t, p)
	p.Update(Input{Kind: InputSelect}) // pending
	p.Update(Input{Kind: InputSelect}) // running
	if !p.Busy() {
		t.Fatal("a running command should report busy")
	}
	if _, cmd := p.Update(Tick{At: p.refreshed.Add(time.Hour)}); cmd != nil {
		t.Error("a tick while a command runs should not reload")
	}
}

func TestPortsRefresh(t *testing.T) {
	p := loadedPorts(t, nil)
	if _, cmd := p.Update(Input{Kind: InputRefresh}); cmd == nil {
		t.Error("r should start a new load")
	}
	if _, cmd := p.Update(Tick{At: p.refreshed.Add(10 * time.Second)}); cmd != nil {
		t.Error("a tick inside the interval should not reload")
	}
	if _, cmd := p.Update(Tick{At: p.refreshed.Add(portsRefreshEvery + time.Second)}); cmd == nil {
		t.Error("a tick after the interval should reload")
	}
}

func TestPortsViewStates(t *testing.T) {
	p := NewPorts(errRunner{}, nil)
	frame := p.View(40, 10)
	if len(frame.Lines) != 1 || frame.Lines[0][0].Style != view.StyleFaint {
		t.Fatalf("loading view = %+v", frame)
	}

	// A broken ports read is the error state.
	p.Update(portsLoaded{read: sys.PortsRead{PortsErr: errors.New("ss boom")}})
	frame = p.View(40, 10)
	if frame.Lines[0][0].Style != view.StyleCritical {
		t.Errorf("error view style = %v, want critical", frame.Lines[0][0].Style)
	}
	if !strings.Contains(frameText(frame), "Press r to try again.") {
		t.Errorf("error view lost the retry hint: %q", frameText(frame))
	}

	// An empty apps tab says so; the system tab keeps sshd.
	p.Update(portsLoaded{read: sys.PortsRead{
		Ports: []sys.ListenPort{{Proto: "tcp", State: "LISTEN", Addr: "0.0.0.0", Port: 22, Process: "sshd", PID: 1}},
		UFW:   sys.UFWStatus{State: sys.UFWActive},
	}})
	joined := frameText(p.View(40, 10))
	if !strings.Contains(joined, "No application ports are open.") {
		t.Errorf("empty apps view = %q", joined)
	}
	p.Update(Input{Kind: InputRight})
	joined = frameText(p.View(40, 10))
	if !strings.Contains(joined, "sshd") {
		t.Errorf("system view lost sshd: %q", joined)
	}
}

func TestPortsFirewallStates(t *testing.T) {
	cases := []struct {
		name string
		fw   sys.UFWStatus
		want string
		cell string
	}{
		{"inactive", sys.UFWStatus{State: sys.UFWInactive}, "ufw is inactive", "open"},
		{"missing", sys.UFWStatus{State: sys.UFWMissing}, "ufw is not installed", "?"},
	}
	for _, c := range cases {
		p := NewPorts(errRunner{}, nil)
		p.Update(portsLoaded{read: sys.PortsRead{
			Ports: []sys.ListenPort{{Proto: "tcp", State: "LISTEN", Addr: "0.0.0.0", Port: 3000, Process: "node", PID: 5}},
			UFW:   c.fw,
		}})
		frame := p.View(80, 24)
		joined := frameText(frame)
		if !strings.Contains(joined, c.want) {
			t.Errorf("%s: view lost %q: %q", c.name, c.want, joined)
		}
		row := ""
		for _, line := range frame.Lines {
			if strings.Contains(lineText(line), "3000") {
				row = lineText(line)
			}
		}
		if !strings.Contains(row, c.cell) {
			t.Errorf("%s: firewall cell = %q, want %q", c.name, row, c.cell)
		}
	}

	// A ufw read without root keeps its reason.
	p := NewPorts(errRunner{}, nil)
	p.Update(portsLoaded{read: sys.PortsRead{
		Ports:  []sys.ListenPort{{Proto: "tcp", State: "LISTEN", Addr: "0.0.0.0", Port: 3000, Process: "node", PID: 5}},
		UFWErr: errors.New("ufw needs root"),
	}})
	joined := frameText(p.View(80, 24))
	if !strings.Contains(joined, "Firewall state unknown: ufw needs root") {
		t.Errorf("view lost the root hint: %q", joined)
	}

	// Without process names the screen asks for root.
	p = NewPorts(errRunner{}, nil)
	p.Update(portsLoaded{read: sys.PortsRead{
		Ports: []sys.ListenPort{{Proto: "tcp", State: "LISTEN", Addr: "0.0.0.0", Port: 3000}},
	}})
	joined = frameText(p.View(80, 24))
	if !strings.Contains(joined, "Process names need root.") {
		t.Errorf("view lost the root hint: %q", joined)
	}
	if !strings.Contains(joined, "(unknown)") {
		t.Errorf("view lost the unknown process cell: %q", joined)
	}

	// A broken Docker read shows a faint note.
	p = NewPorts(errRunner{}, nil)
	p.Update(portsLoaded{read: sys.PortsRead{
		Ports:     []sys.ListenPort{{Proto: "tcp", State: "LISTEN", Addr: "0.0.0.0", Port: 3000, Process: "node", PID: 5}},
		DockerErr: errors.New("daemon down"),
	}})
	joined = frameText(p.View(80, 24))
	if !strings.Contains(joined, "Cannot read Docker ports: daemon down") {
		t.Errorf("view lost the docker note: %q", joined)
	}
}
