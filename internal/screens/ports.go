package screens

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// portsRefreshEvery is how often the Ports & firewall screen reloads
// on its own. Sockets and firewall rules move slowly: half a minute
// keeps the screen fresh, and r reloads at once.
const portsRefreshEvery = 30 * time.Second

// The tabs of the ports screen: the ports of apps, databases, and
// containers first, then the ports that the system itself needs.
const (
	portsTabApps   = 0
	portsTabSystem = 1
)

// portColumns describes the table of the ports screen.
var portColumns = []tableColumn{
	{title: "PORT", cap: 6},
	{title: "ADDRESS", cap: 24},
	{title: "PROTO", cap: 6},
	{title: "STATE", cap: 7},
	{title: "FIREWALL", cap: 10},
	{title: "PROCESS", cap: 28},
}

// portsTab is one tab of the ports screen: its sockets, the cursor,
// and the scroll offset.
type portsTab struct {
	ports  []sys.ListenPort
	cursor int
	offset int
}

// portsMode tells whether the screen shows the table or the detail
// page of one port.
type portsMode uint8

const (
	portsTable portsMode = iota
	portsDetail
)

// portActionKind tells what one action of the screen does.
type portActionKind uint8

const (
	portActionAllow portActionKind = iota
	portActionDeny
	portActionRemoveAllow
	portActionRemoveDeny
	portActionKill
	portActionKillForce
	portActionStop
)

// portAction is one action of the detail page: a firewall change, a
// process kill, or a container stop. The port is a snapshot: the
// action keeps its target when the lists reload.
type portAction struct {
	kind portActionKind
	port sys.ListenPort
}

// Ports shows the listening ports of the system and the firewall
// state of every port. The Apps tab collects the ports of programs,
// databases, and containers; the System tab collects the ports that
// the system itself needs. Every port has a detail page with its
// actions: kill the process, change the ufw rule, or stop the
// container.
type Ports struct {
	run sys.Runner
	act sys.Streamer

	portsErr  error
	dockerErr error
	fw        sys.UFWStatus
	fwErr     error

	tabs [2]portsTab
	tab  int

	mode         portsMode
	detail       sys.ListenPort // the port of the detail page
	actionCursor int
	detailScroll int

	focused bool

	action  actionRun
	current portAction
	note    string
	noteErr error

	loaded    bool
	refreshed time.Time
}

// NewPorts returns a Ports & firewall screen that reads with run and
// runs actions with act. A nil act reuses run when it can stream.
func NewPorts(run sys.Runner, act sys.Streamer) *Ports {
	if act == nil {
		act, _ = run.(sys.Streamer)
	}
	return &Ports{run: run, act: act}
}

// Title implements Screen.
func (p *Ports) Title() string { return "Ports & firewall" }

// Busy reports whether an action is running. The interface asks
// before it closes the app: a kill or a firewall change should not be
// cut in half.
func (p *Ports) Busy() bool { return p.action.busy() }

// ActionView reports the command window of the screen: a pending
// action, a running command, or its result, until the user closes
// the window.
func (p *Ports) ActionView() (ActionView, bool) { return p.action.view() }

// portsLoaded carries the result of one ports read.
type portsLoaded struct {
	read sys.PortsRead
}

// loadPorts returns a command that reads the sockets, the firewall,
// and the Docker ports.
func loadPorts(run sys.Runner) Cmd {
	return func() Msg {
		return portsLoaded{read: sys.ReadPorts(context.Background(), run)}
	}
}

// Init implements Screen.
func (p *Ports) Init() Cmd { return loadPorts(p.run) }

// Update implements Screen.
func (p *Ports) Update(msg Msg) (Screen, Cmd) {
	switch msg := msg.(type) {
	case portsLoaded:
		p.applyLoaded(msg.read)
		return p, nil
	case actionEventMsg:
		if !p.action.event(msg.event) {
			// The command prints on: wait for its next event.
			return p, waitActionEvent(p.action.events)
		}
		p.finishAction()
		// The ports and the firewall move after an action, so read
		// them again while the window shows the result.
		return p, loadPorts(p.run)
	case Tick:
		if p.action.busy() {
			// The command owns the screen; the state reloads when it
			// ends.
			return p, nil
		}
		if p.due(msg.At) {
			p.note, p.noteErr = "", nil
			return p, loadPorts(p.run)
		}
		return p, nil
	case Focus:
		p.focused = msg.On
		return p, nil
	case Input:
		return p.updateInput(msg)
	}
	return p, nil
}

// applyLoaded stores one read and sorts the sockets into the tabs.
func (p *Ports) applyLoaded(read sys.PortsRead) {
	p.portsErr = read.PortsErr
	p.dockerErr = read.DockerErr
	p.fw = read.UFW
	p.fwErr = read.UFWErr
	p.loaded = true
	p.refreshed = time.Now()
	for i := range p.tabs {
		p.tabs[i].ports = nil
	}
	for _, port := range read.Ports {
		if sys.SystemPort(port) {
			p.tabs[portsTabSystem].ports = append(p.tabs[portsTabSystem].ports, port)
		} else {
			p.tabs[portsTabApps].ports = append(p.tabs[portsTabApps].ports, port)
		}
	}
	for i := range p.tabs {
		p.tabs[i].cursor = min(p.tabs[i].cursor, max(len(p.tabs[i].ports)-1, 0))
	}
}

// updateInput handles a key. The command window owns enter and esc; a
// running command ignores every key. The detail page owns the keys
// while it shows; otherwise the table takes them.
func (p *Ports) updateInput(in Input) (Screen, Cmd) {
	if p.action.open() {
		switch p.action.state {
		case ActionPending:
			if in.Kind == InputSelect {
				return p, p.action.start(p.act)
			}
			p.closeAction() // any other key answers no
			if in.Kind == InputBack {
				return p, nil
			}
		case ActionRunning:
			return p, nil // one command at a time
		default:
			// Done or failed: the window shows the output until the
			// user closes it.
			if in.Kind == InputSelect || in.Kind == InputBack {
				p.closeAction()
			}
			return p, nil
		}
	}
	if p.mode == portsDetail {
		return p.updateDetail(in)
	}
	return p.updateTable(in)
}

// updateTable moves the cursor, switches the tab, opens the detail
// page of a port, or starts a refresh.
func (p *Ports) updateTable(in Input) (Screen, Cmd) {
	tab := &p.tabs[p.tab]
	switch in.Kind {
	case InputUp:
		if tab.cursor > 0 {
			tab.cursor--
		}
	case InputDown:
		if tab.cursor < len(tab.ports)-1 {
			tab.cursor++
		}
	case InputLeft:
		p.tab = (p.tab + len(p.tabs) - 1) % len(p.tabs)
	case InputRight:
		p.tab = (p.tab + 1) % len(p.tabs)
	case InputSelect:
		if port, ok := p.focusedPort(); ok {
			p.mode = portsDetail
			p.detail = port
			p.actionCursor = 0
			p.detailScroll = 0
		}
	case InputRefresh:
		p.note, p.noteErr = "", nil
		return p, loadPorts(p.run)
	}
	return p, nil
}

// updateDetail moves through the actions of the detail page, starts
// the marked action, or goes back to the table.
func (p *Ports) updateDetail(in Input) (Screen, Cmd) {
	actions := p.detailActions()
	switch in.Kind {
	case InputUp:
		if p.actionCursor > 0 {
			p.actionCursor--
		}
	case InputDown:
		if p.actionCursor < len(actions)-1 {
			p.actionCursor++
		}
	case InputLeft, InputBack:
		p.mode = portsTable
	case InputSelect:
		if p.actionCursor >= 0 && p.actionCursor < len(actions) {
			p.beginAction(actions[p.actionCursor])
		}
	case InputRefresh:
		p.note, p.noteErr = "", nil
		return p, loadPorts(p.run)
	}
	return p, nil
}

// beginAction opens the command window for an action and waits for
// the user to run it.
func (p *Ports) beginAction(action portAction) {
	p.action.begin(action.title(), action.argv())
	p.current = action
	p.note, p.noteErr = "", nil
}

// closeAction drops the command window and keeps its result note.
func (p *Ports) closeAction() {
	p.action.close()
	p.current = portAction{}
}

// finishAction turns the end of the command into the note of the
// screen and returns to the table. The window stays open with the
// output.
func (p *Ports) finishAction() {
	p.mode = portsTable
	if p.action.err != nil {
		p.note, p.noteErr = "", fmt.Errorf("%s failed: %w", p.current.verb(), p.action.err)
		return
	}
	p.note, p.noteErr = p.current.done(), nil
}

// focusedPort returns the port under the cursor of the active tab.
func (p *Ports) focusedPort() (sys.ListenPort, bool) {
	tab := &p.tabs[p.tab]
	if len(tab.ports) == 0 {
		return sys.ListenPort{}, false
	}
	return tab.ports[min(tab.cursor, len(tab.ports)-1)], true
}

// detailActions returns the actions of the port on the detail page.
// A Docker port is governed by Docker, not by ufw, so it only offers
// a container stop. A firewall port offers the change that alters its
// current rule, and a process offers the two kill signals.
func (p *Ports) detailActions() []portAction {
	port := p.detail
	if port.Docker {
		if port.Container == "" {
			return nil
		}
		return []portAction{{kind: portActionStop, port: port}}
	}
	var actions []portAction
	if p.fw.State == sys.UFWActive {
		rule, matched := sys.MatchUFW(p.fw.Rules, port.Port, port.Proto)
		switch {
		case !matched:
			actions = append(actions,
				portAction{kind: portActionAllow, port: port},
				portAction{kind: portActionDeny, port: port})
		case rule.Action == "ALLOW" || rule.Action == "LIMIT":
			actions = append(actions, portAction{kind: portActionRemoveAllow, port: port})
		default: // DENY or REJECT
			actions = append(actions, portAction{kind: portActionRemoveDeny, port: port})
		}
	}
	if port.PID > 0 {
		actions = append(actions,
			portAction{kind: portActionKill, port: port},
			portAction{kind: portActionKillForce, port: port})
	}
	return actions
}

// due reports whether the screen should reload at the tick time.
func (p *Ports) due(at time.Time) bool {
	return p.refreshed.IsZero() || at.Sub(p.refreshed) >= portsRefreshEvery
}

// View implements Screen. The firewall summary and the tab row stay
// pinned; the rows of the active tab scroll to keep the cursor row
// visible. Only View knows the pane height, so it adjusts the scroll
// offsets here.
func (p *Ports) View(width, height int) view.Frame {
	if !p.loaded {
		return view.New(view.Faint("Loading ports..."))
	}

	// Nothing could be read: the ports are unknown.
	if p.portsErr != nil {
		return view.New(
			view.Critical("Cannot read the listening ports."),
			view.Faint(p.portsErr.Error()),
			view.Faint("Press r to try again."),
		)
	}

	if p.mode == portsDetail {
		return p.detailView(height)
	}
	return p.tableView(width, height)
}

// tableView renders the tab row and the port table of the active tab.
func (p *Ports) tableView(width, height int) view.Frame {
	head := []view.Line{p.firewallLine()}
	if p.dockerErr != nil {
		head = append(head, view.Faint("Cannot read Docker ports: "+p.dockerErr.Error()))
	}
	if p.processNamesMissing() {
		head = append(head, view.Faint("Process names need root."))
	}

	tab := &p.tabs[p.tab]
	if len(tab.ports) == 0 {
		lines := append(head, p.tabRow(0, 0), view.Faint(p.emptyTabText()))
		return view.New(lines...)
	}

	layout := layoutTable(portColumns, portTableRows(tab.ports, p.fw), width)
	var bottom []view.Line
	switch {
	case p.action.busy():
		bottom = append(bottom, view.Faint(p.current.running()))
	case p.noteErr != nil:
		bottom = append(bottom, view.Row(
			view.Span{Text: "✗ ", Style: view.StyleCritical},
			view.Span{Text: p.noteErr.Error(), Style: view.StyleCritical},
		))
	case p.note != "":
		bottom = append(bottom, view.OK("✓ "+p.note))
	}
	if hint := p.bottomHint(); hint != nil {
		bottom = append(bottom, hint)
	}
	bodyHeight := height - len(head) - 1 - layout.header - len(bottom)
	if bodyHeight < 1 {
		// No room for rows: show only the pinned lines.
		lines := append(head, p.tabRow(0, 0))
		return view.New(lines...)
	}
	offset, first, last := scrollTable(layout, tab.offset, tab.cursor, bodyHeight)
	tab.offset = offset

	lines := make([]view.Line, 0, len(head)+1+layout.header+bodyHeight+len(bottom))
	lines = append(lines, head...)
	lines = append(lines, p.tabRow(first, len(tab.ports)-last))
	lines = append(lines, layout.lines[:layout.header]...)
	lines = append(lines, layout.windowLines(first, last)...)
	if p.focused && tab.cursor >= first && tab.cursor < last {
		// A focused pane paints the cursor row as a full-width bar.
		base := len(head) + 1 + layout.header + (layout.starts[tab.cursor] - layout.starts[first])
		selectedLines(lines, base, base+layout.rowHeight(tab.cursor)-1, width)
	}
	lines = append(lines, bottom...)
	return view.New(lines...)
}

// detailView renders the facts and the actions of one port. The
// window scrolls to keep the marked action visible.
func (p *Ports) detailView(height int) view.Frame {
	port := p.detail
	lines := []view.Line{
		view.Title(fmt.Sprintf("Port %d %s", port.Port, port.Proto)),
		detailLine("Address", port.Addr),
		detailLine("State", strings.ToLower(port.State)),
	}
	if port.Process != "" {
		owner := port.Process
		if port.PID > 0 {
			owner = fmt.Sprintf("%s (pid %d)", port.Process, port.PID)
		}
		if port.User != "" {
			owner += ", user " + port.User
		}
		lines = append(lines, detailLine("Process", owner))
	} else {
		lines = append(lines, detailLine("Process", "unknown (needs root)"))
	}
	if port.Args != "" {
		lines = append(lines, detailLine("Command", port.Args))
	}
	if port.Container != "" {
		lines = append(lines, detailLine("Container", port.Container))
	}
	lines = append(lines, p.firewallDetailLine())
	if port.Docker {
		lines = append(lines,
			view.Warning("  Docker rules run before ufw rules: ufw does not govern this port."),
			view.Faint("  Filter it in the DOCKER-USER chain, or stop the container."),
		)
	} else if sys.SystemDaemon(port.Process) {
		lines = append(lines, view.Faint("  A system service: systemd may start it again after a kill."))
	}

	actions := p.detailActions()
	p.actionCursor = min(max(p.actionCursor, 0), max(len(actions)-1, 0))
	lines = append(lines, view.Row(), view.Title("Actions"))
	cursorTop := -1
	if len(actions) == 0 {
		lines = append(lines, view.Faint("No actions for this port."))
	}
	for i, action := range actions {
		mark := view.Span{Style: view.StyleText}
		style := view.StyleText
		if i == p.actionCursor {
			mark = view.Span{Text: "▸ ", Style: view.StyleAccent}
			style = view.StyleAccent
			cursorTop = len(lines)
		}
		lines = append(lines, view.Row(mark, view.Span{Text: action.label(), Style: style}))
	}
	lines = append(lines, view.Row(), view.Faint("esc back"))

	if height > 0 {
		maxOffset := max(len(lines)-height, 0)
		offset := min(max(p.detailScroll, 0), maxOffset)
		if cursorTop >= 0 {
			if cursorTop < offset {
				offset = cursorTop
			}
			if cursorTop >= offset+height {
				offset = cursorTop - height + 1
			}
			offset = min(max(offset, 0), maxOffset)
		}
		p.detailScroll = offset
		lines = lines[offset:min(offset+height, len(lines))]
	}
	return view.New(lines...)
}

// detailLine renders one label and value line of the detail page.
func detailLine(label, value string) view.Line {
	return view.Row(
		view.Span{Text: fmt.Sprintf("  %-10s", label), Style: view.StyleFaint},
		view.Span{Text: value, Style: view.StyleText},
	)
}

// firewallLine renders the firewall summary above the table.
func (p *Ports) firewallLine() view.Line {
	switch p.fw.State {
	case sys.UFWActive:
		return view.Row(
			view.Span{Text: "✓ ", Style: view.StyleOK},
			view.Span{Text: "Firewall: ufw is active.", Style: view.StyleOK},
		)
	case sys.UFWInactive:
		return view.Warning("△ Firewall: ufw is inactive. Every open port is reachable.")
	case sys.UFWMissing:
		return view.Warning("△ No firewall: ufw is not installed.")
	}
	if p.fwErr != nil {
		return view.Faint("Firewall state unknown: " + p.fwErr.Error())
	}
	return view.Faint("Firewall state unknown.")
}

// firewallDetailLine renders the firewall state of the detail port.
func (p *Ports) firewallDetailLine() view.Line {
	port := p.detail
	if port.Docker {
		return view.Row(
			view.Span{Text: "  Firewall  ", Style: view.StyleFaint},
			view.Span{Text: "docker: ufw does not govern this port", Style: view.StyleWarning},
		)
	}
	if isLoopbackAddr(port.Addr) {
		return detailLine("Firewall", "local only: not reachable from the network")
	}
	switch p.fw.State {
	case sys.UFWActive:
		if rule, ok := sys.MatchUFW(p.fw.Rules, port.Port, port.Proto); ok {
			return detailLine("Firewall", fmt.Sprintf("%s: rule %s %s %s",
				ruleWord(rule), rule.To, rule.Action, rule.From))
		}
		if p.fw.DefaultIn == "allow" {
			return detailLine("Firewall", "open: the default policy allows incoming traffic")
		}
		policy := p.fw.DefaultIn
		if policy == "" {
			policy = "deny"
		}
		return detailLine("Firewall", fmt.Sprintf("blocked: the default policy is %s", policy))
	case sys.UFWInactive:
		return view.Row(
			view.Span{Text: "  Firewall  ", Style: view.StyleFaint},
			view.Span{Text: "off: every port is reachable", Style: view.StyleWarning},
		)
	case sys.UFWMissing:
		return view.Row(
			view.Span{Text: "  Firewall  ", Style: view.StyleFaint},
			view.Span{Text: "none: ufw is not installed", Style: view.StyleWarning},
		)
	}
	return detailLine("Firewall", "unknown")
}

// ruleWord names what a ufw rule does with the port.
func ruleWord(rule sys.UFWRule) string {
	switch rule.Action {
	case "ALLOW":
		return "open"
	case "LIMIT":
		return "limited"
	}
	return "blocked"
}

// processNamesMissing reports whether the read saw sockets but no
// process name: that happens when minitower runs without root.
func (p *Ports) processNamesMissing() bool {
	seen := false
	for _, tab := range p.tabs {
		for _, port := range tab.ports {
			if port.Process != "" {
				return false
			}
			seen = true
		}
	}
	return seen
}

// bottomHint explains the Docker bypass while the cursor stands on a
// Docker port.
func (p *Ports) bottomHint() view.Line {
	port, ok := p.focusedPort()
	if !ok || !port.Docker {
		return nil
	}
	return view.Row(
		view.Span{Text: "△ ", Style: view.StyleWarning},
		view.Span{Text: "Docker rules run before ufw rules: ufw does not govern this port.", Style: view.StyleFaint},
	)
}

// tabRow renders the pinned tab row: every tab with its port count,
// and the hidden-row hints of the active tab.
func (p *Ports) tabRow(above, below int) view.Line {
	return tabBar(
		[]string{portsTabName(0), portsTabName(1)},
		[]int{len(p.tabs[0].ports), len(p.tabs[1].ports)},
		p.tab, above, below,
	)
}

// portsTabName returns the label of one tab.
func portsTabName(tab int) string {
	if tab == portsTabApps {
		return "Apps"
	}
	return "System"
}

// emptyTabText returns the empty state of the active tab.
func (p *Ports) emptyTabText() string {
	if p.tab == portsTabApps {
		return "No application ports are open."
	}
	return "No system ports are open."
}

// portTableRows turns the sockets into table rows. The cursor row gets
// no mark: the focused pane paints it as a selection bar instead.
func portTableRows(ports []sys.ListenPort, fw sys.UFWStatus) []tableRow {
	rows := make([]tableRow, len(ports))
	for i, port := range ports {
		firewall, firewallStyle := firewallCell(port, fw)
		process, processStyle := processCell(port)
		rows[i] = tableRow{
			cells: []tableCell{
				{text: strconv.Itoa(port.Port), style: view.StyleText},
				{text: port.Addr, style: view.StyleFaint},
				{text: port.Proto, style: view.StyleFaint},
				{text: strings.ToLower(port.State), style: view.StyleFaint},
				{text: firewall, style: firewallStyle},
				{text: process, style: processStyle},
			},
		}
	}
	return rows
}

// firewallCell names the firewall state of one port.
func firewallCell(port sys.ListenPort, fw sys.UFWStatus) (string, view.Style) {
	if isLoopbackAddr(port.Addr) {
		return "local", view.StyleFaint
	}
	if port.Docker {
		return "docker △", view.StyleWarning
	}
	switch fw.State {
	case sys.UFWActive:
		rule, matched := sys.MatchUFW(fw.Rules, port.Port, port.Proto)
		switch {
		case matched && rule.Action == "LIMIT":
			return "limited", view.StyleText
		case matched && rule.Action == "ALLOW":
			return "open", view.StyleText
		case matched:
			return "blocked", view.StyleFaint
		case fw.DefaultIn == "allow":
			return "open", view.StyleText
		}
		return "blocked", view.StyleFaint
	case sys.UFWInactive:
		return "open", view.StyleText
	}
	return "?", view.StyleFaint
}

// processCell names the process behind one port, or its container.
func processCell(port sys.ListenPort) (string, view.Style) {
	switch {
	case port.Docker && port.Container != "":
		return "docker (" + port.Container + ")", view.StyleText
	case port.Docker:
		return "docker", view.StyleText
	case port.Process == "":
		return "(unknown)", view.StyleFaint
	case port.PID > 0:
		return fmt.Sprintf("%s (%d)", port.Process, port.PID), view.StyleText
	}
	return port.Process, view.StyleText
}

// isLoopbackAddr reports whether an address is reachable only from
// the host itself.
func isLoopbackAddr(addr string) bool {
	return strings.HasPrefix(addr, "127.") || addr == "::1"
}

// label returns the menu text of the action.
func (a portAction) label() string {
	switch a.kind {
	case portActionAllow:
		return "Open in firewall"
	case portActionDeny:
		return "Block in firewall"
	case portActionRemoveAllow:
		return "Remove allow rule"
	case portActionRemoveDeny:
		return "Remove deny rule"
	case portActionKill:
		return "Kill process (SIGTERM)"
	case portActionKillForce:
		return "Force kill (SIGKILL)"
	case portActionStop:
		return "Stop container"
	}
	return ""
}

// name names the process of the action: "node", or "the process" when
// the name is unknown.
func (a portAction) name() string {
	if a.port.Process == "" {
		return "the process"
	}
	return a.port.Process
}

// verb names the action in one word, for the failure note.
func (a portAction) verb() string {
	switch a.kind {
	case portActionAllow:
		return "Open"
	case portActionDeny:
		return "Block"
	case portActionRemoveAllow, portActionRemoveDeny:
		return "Remove"
	case portActionKill, portActionKillForce:
		return "Kill"
	}
	return "Stop"
}

// title returns the window title of the action.
func (a portAction) title() string {
	switch a.kind {
	case portActionAllow:
		return fmt.Sprintf("Open port %d in the firewall", a.port.Port)
	case portActionDeny:
		return fmt.Sprintf("Block port %d in the firewall", a.port.Port)
	case portActionRemoveAllow:
		return fmt.Sprintf("Remove the allow rule of port %d", a.port.Port)
	case portActionRemoveDeny:
		return fmt.Sprintf("Remove the deny rule of port %d", a.port.Port)
	case portActionKill:
		return fmt.Sprintf("Kill %s (pid %d)", a.name(), a.port.PID)
	case portActionKillForce:
		return fmt.Sprintf("Force kill %s (pid %d)", a.name(), a.port.PID)
	}
	return fmt.Sprintf("Stop container %s", a.port.Container)
}

// running returns the line of the running action.
func (a portAction) running() string {
	switch a.kind {
	case portActionAllow:
		return fmt.Sprintf("Opening port %d in the firewall...", a.port.Port)
	case portActionDeny:
		return fmt.Sprintf("Blocking port %d in the firewall...", a.port.Port)
	case portActionRemoveAllow:
		return fmt.Sprintf("Removing the allow rule of port %d...", a.port.Port)
	case portActionRemoveDeny:
		return fmt.Sprintf("Removing the deny rule of port %d...", a.port.Port)
	case portActionKill:
		return fmt.Sprintf("Sending SIGTERM to %s (pid %d)...", a.name(), a.port.PID)
	case portActionKillForce:
		return fmt.Sprintf("Sending SIGKILL to %s (pid %d)...", a.name(), a.port.PID)
	}
	return fmt.Sprintf("Stopping container %s...", a.port.Container)
}

// done returns the result line of a finished action.
func (a portAction) done() string {
	switch a.kind {
	case portActionAllow:
		return fmt.Sprintf("Port %d is open.", a.port.Port)
	case portActionDeny:
		return fmt.Sprintf("Port %d is blocked.", a.port.Port)
	case portActionRemoveAllow:
		return fmt.Sprintf("The allow rule of port %d is removed.", a.port.Port)
	case portActionRemoveDeny:
		return fmt.Sprintf("The deny rule of port %d is removed.", a.port.Port)
	case portActionKill:
		return fmt.Sprintf("SIGTERM sent to %s (pid %d).", a.name(), a.port.PID)
	case portActionKillForce:
		return fmt.Sprintf("SIGKILL sent to %s (pid %d).", a.name(), a.port.PID)
	}
	return fmt.Sprintf("Container %s stopped.", a.port.Container)
}

// argv returns the command that runs the action.
func (a portAction) argv() []string {
	switch a.kind {
	case portActionAllow:
		return sys.UFWAllowCommand(a.port.Port, a.port.Proto)
	case portActionDeny:
		return sys.UFWDenyCommand(a.port.Port, a.port.Proto)
	case portActionRemoveAllow:
		return sys.UFWDeleteAllowCommand(a.port.Port, a.port.Proto)
	case portActionRemoveDeny:
		return sys.UFWDeleteDenyCommand(a.port.Port, a.port.Proto)
	case portActionKill:
		return sys.KillCommand(a.port.PID)
	case portActionKillForce:
		return sys.KillForceCommand(a.port.PID)
	}
	return sys.DockerStopCommand(a.port.Container)
}
