package sys

import (
	"cmp"
	"context"
	"errors"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// ListenPort is one listening socket of the host.
type ListenPort struct {
	Proto     string // "tcp" or "udp"
	State     string // the socket state as ss prints it: LISTEN or UNCONN
	Addr      string // the bound address: "0.0.0.0", "127.0.0.1", "::"
	Port      int
	PID       int    // the process id; 0 when unknown
	Process   string // the process name; empty when unknown
	User      string // the process owner; empty when unknown
	Args      string // the process command line; empty when unknown
	Docker    bool   // Docker publishes the port
	Container string // the container name when known
}

// ParseSSPorts parses `ss -H -tulpn` output into listening sockets.
// Broken lines are skipped, never fatal.
func ParseSSPorts(out string) []ListenPort {
	var ports []ListenPort
	for line := range strings.SplitSeq(out, "\n") {
		if port, ok := parseSSLine(line); ok {
			ports = append(ports, port)
		}
	}
	return ports
}

// parseSSLine reads one ss line:
// <netid> <state> <recv-q> <send-q> <local> <peer> [users:(("name",pid=1,fd=3))]
func parseSSLine(line string) (ListenPort, bool) {
	fields := strings.Fields(line)
	if len(fields) < 5 {
		return ListenPort{}, false
	}
	proto := ""
	switch {
	case strings.HasPrefix(fields[0], "tcp"):
		proto = "tcp"
	case strings.HasPrefix(fields[0], "udp"):
		proto = "udp"
	default:
		return ListenPort{}, false
	}
	addr, port, ok := splitAddrPort(fields[4])
	if !ok {
		return ListenPort{}, false
	}
	entry := ListenPort{
		Proto: proto,
		State: fields[1],
		Addr:  addr,
		Port:  port,
	}
	if len(fields) > 5 {
		entry.Process, entry.PID = parseSSProcess(strings.Join(fields[5:], " "))
	}
	return entry, true
}

// splitAddrPort splits the local address column of ss into the bound
// address and the port. IPv6 brackets and interface suffixes fall
// away, so the address compares and reads plainly.
func splitAddrPort(local string) (string, int, bool) {
	i := strings.LastIndexByte(local, ':')
	if i < 0 {
		return "", 0, false
	}
	port, err := strconv.Atoi(local[i+1:])
	if err != nil || port < 0 || port > 65535 {
		return "", 0, false
	}
	addr := strings.TrimSuffix(strings.TrimPrefix(local[:i], "["), "]")
	if j := strings.IndexByte(addr, '%'); j >= 0 {
		addr = addr[:j] // the interface suffix of a link-local address
	}
	if addr == "*" {
		addr = "0.0.0.0"
	}
	return addr, port, true
}

// parseSSProcess reads the process column of ss:
// users:(("sshd",pid=489,fd=3)). Several processes may share one
// socket; the first one names the row.
func parseSSProcess(field string) (string, int) {
	const marker = `users:(("`
	i := strings.Index(field, marker)
	if i < 0 {
		return "", 0
	}
	rest := field[i+len(marker):]
	name, after, ok := strings.Cut(rest, `"`)
	if !ok {
		return "", 0
	}
	j := strings.Index(after, "pid=")
	if j < 0 {
		return name, 0
	}
	digits := after[j+len("pid="):]
	end := 0
	for end < len(digits) && digits[end] >= '0' && digits[end] <= '9' {
		end++
	}
	pid, err := strconv.Atoi(digits[:end])
	if err != nil {
		return name, 0
	}
	return name, pid
}

// processOwner is the owner and the command line of one process.
type processOwner struct {
	user string
	args string
}

// readProcessOwners asks ps for the owner and the command line of the
// processes behind the sockets. Process details are best effort: a
// failed read leaves them unknown, never fatal.
func readProcessOwners(ctx context.Context, run Runner, ports []ListenPort) map[int]processOwner {
	var pids []string
	seen := make(map[int]bool)
	for _, port := range ports {
		if port.PID > 0 && !seen[port.PID] {
			seen[port.PID] = true
			pids = append(pids, strconv.Itoa(port.PID))
		}
	}
	if len(pids) == 0 {
		return nil
	}
	out, err := run.Run(ctx, "ps", "-ww", "-o", "pid=,user=,args=", "-p", strings.Join(pids, ","))
	if err != nil {
		return nil
	}
	return parseProcessOwners(out)
}

// parseProcessOwners parses `ps -o pid=,user=,args=` output. Broken
// lines are skipped, never fatal.
func parseProcessOwners(out string) map[int]processOwner {
	owners := make(map[int]processOwner)
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		owner := processOwner{user: fields[1]}
		if len(fields) > 2 {
			owner.args = strings.Join(fields[2:], " ")
		}
		owners[pid] = owner
	}
	return owners
}

// UFWState is the state of the ufw firewall.
type UFWState uint8

const (
	// UFWUnknown means the state could not be read.
	UFWUnknown UFWState = iota
	// UFWMissing means ufw is not installed.
	UFWMissing
	// UFWInactive means ufw is installed but switched off.
	UFWInactive
	// UFWActive means ufw filters the incoming traffic.
	UFWActive
)

// UFWRule is one rule of the ufw status table.
type UFWRule struct {
	To     string // the To column: "22/tcp", "3000:3100/udp", "Nginx Full"
	Port   int    // the first port of To; 0 when To names no port
	PortHi int    // the last port of a range; equal to Port for one port
	Proto  string // "tcp", "udp", or "" when the rule names no protocol
	Action string // ALLOW, LIMIT, DENY, or REJECT
	From   string // the From column: "Anywhere" or a source address
}

// UFWStatus is the state of the firewall and its rules.
type UFWStatus struct {
	State     UFWState
	DefaultIn string // the default incoming policy: deny, allow, or reject
	Rules     []UFWRule
}

// ParseUFWStatus parses `ufw status verbose` output. Broken lines are
// skipped, never fatal.
func ParseUFWStatus(out string) UFWStatus {
	status := UFWStatus{State: UFWUnknown}
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case strings.HasPrefix(line, "Status:"):
			switch strings.TrimSpace(strings.TrimPrefix(line, "Status:")) {
			case "active":
				status.State = UFWActive
			case "inactive":
				status.State = UFWInactive
			}
		case strings.HasPrefix(line, "Default:"):
			rest := strings.TrimSpace(strings.TrimPrefix(line, "Default:"))
			if i := strings.IndexByte(rest, '('); i >= 0 {
				status.DefaultIn = strings.TrimSpace(rest[:i])
			}
		case status.State == UFWActive:
			if rule, ok := parseUFWRule(line); ok {
				status.Rules = append(status.Rules, rule)
			}
		}
	}
	return status
}

// ufwActions are the action words of the ufw rule table.
var ufwActions = []string{"ALLOW", "LIMIT", "DENY", "REJECT"}

// parseUFWRule reads one rule line:
// <to> <action> <from>. The To column may hold an app profile with
// spaces, so the action word splits the line, not the second space.
func parseUFWRule(line string) (UFWRule, bool) {
	fields := strings.Fields(line)
	at := -1
	for i, field := range fields {
		if slices.Contains(ufwActions, field) {
			at = i
			break
		}
	}
	if at <= 0 || at == len(fields)-1 {
		return UFWRule{}, false
	}
	to := strings.Join(fields[:at], " ")
	rule := UFWRule{
		To:     to,
		Action: fields[at],
		From:   strings.Join(fields[at+1:], " "),
	}
	rule.Port, rule.PortHi, rule.Proto = parseUFWTo(to)
	return rule, true
}

// parseUFWTo reads the To column: "22/tcp", "3000:3100/udp", "22", or
// an app profile name without a port. The "(v6)" mark of the IPv6
// duplicate of a rule falls away before the parse.
func parseUFWTo(to string) (int, int, string) {
	to = strings.TrimSuffix(to, " (v6)")
	portPart, proto, _ := strings.Cut(to, "/")
	proto = strings.TrimSpace(proto)
	lo, hi, ok := parsePortRange(strings.TrimSpace(portPart))
	if !ok {
		return 0, 0, proto
	}
	return lo, hi, proto
}

// parsePortRange reads "22" or "3000:3100".
func parsePortRange(text string) (int, int, bool) {
	loText, hiText, ranged := strings.Cut(text, ":")
	lo, err := strconv.Atoi(strings.TrimSpace(loText))
	if err != nil || lo < 0 || lo > 65535 {
		return 0, 0, false
	}
	if !ranged {
		return lo, lo, true
	}
	hi, err := strconv.Atoi(strings.TrimSpace(hiText))
	if err != nil || hi < lo || hi > 65535 {
		return 0, 0, false
	}
	return lo, hi, true
}

// MatchUFW returns the first rule that governs the port and protocol.
// ufw uses the first matching rule, so the rule order matters. A rule
// without a protocol matches both.
func MatchUFW(rules []UFWRule, port int, proto string) (UFWRule, bool) {
	for _, rule := range rules {
		if rule.Port == 0 || port < rule.Port || port > rule.PortHi {
			continue
		}
		if rule.Proto != "" && rule.Proto != proto {
			continue
		}
		return rule, true
	}
	return UFWRule{}, false
}

// DockerPort is one host port published by a container.
type DockerPort struct {
	Port      int
	Proto     string
	Container string
}

// readDockerPorts reads the host ports of the running containers.
func readDockerPorts(ctx context.Context, run Runner) ([]DockerPort, error) {
	out, err := run.Run(ctx, "docker", "ps", "--format", "{{.Names}}|{{.Ports}}")
	if err != nil {
		return nil, err
	}
	return parseDockerPorts(out), nil
}

// parseDockerPorts parses `docker ps` output in the form
// <name>|<ports>, where ports read "0.0.0.0:8080->80/tcp, :::8080->80/tcp".
// Exposed but unpublished ports have no host side and are skipped.
func parseDockerPorts(out string) []DockerPort {
	var ports []DockerPort
	for line := range strings.SplitSeq(out, "\n") {
		name, published, ok := strings.Cut(strings.TrimSpace(line), "|")
		if !ok || name == "" {
			continue
		}
		for segment := range strings.SplitSeq(published, ",") {
			host, container, ok := strings.Cut(strings.TrimSpace(segment), "->")
			if !ok {
				continue
			}
			proto := "tcp"
			if i := strings.LastIndexByte(container, '/'); i >= 0 {
				proto = container[i+1:]
			}
			i := strings.LastIndexByte(host, ':')
			if i < 0 {
				continue
			}
			port, err := strconv.Atoi(host[i+1:])
			if err != nil {
				continue
			}
			ports = append(ports, DockerPort{Port: port, Proto: proto, Container: name})
		}
	}
	return ports
}

// markDockerPorts marks the sockets that Docker publishes. The
// docker-proxy process names them plainly; a socket without process
// details (a read without root) matches by its port. A named host
// process never counts as a container, so a busy host port cannot be
// blamed on Docker by accident.
func markDockerPorts(ports []ListenPort, published []DockerPort) {
	if len(published) == 0 {
		return
	}
	type key struct {
		port  int
		proto string
	}
	byPort := make(map[key]string, len(published))
	for _, port := range published {
		byPort[key{port: port.Port, proto: port.Proto}] = port.Container
	}
	for i := range ports {
		port := &ports[i]
		if port.Process == "docker-proxy" {
			port.Docker = true
		}
		if !port.Docker && port.Process != "" {
			continue
		}
		if name, ok := byPort[key{port: port.Port, proto: port.Proto}]; ok {
			port.Docker = true
			port.Container = name
		}
	}
}

// sortPorts orders the sockets by port, then protocol, then address.
func sortPorts(ports []ListenPort) {
	slices.SortFunc(ports, func(a, b ListenPort) int {
		if n := cmp.Compare(a.Port, b.Port); n != 0 {
			return n
		}
		if n := strings.Compare(a.Proto, b.Proto); n != 0 {
			return n
		}
		return strings.Compare(a.Addr, b.Addr)
	})
}

// systemDaemons names the programs that provide the system itself:
// SSH access, name resolution, DHCP, D-Bus, RPC, logging, and time
// sync. The process names are the short comm names of ss, so long
// names appear truncated.
var systemDaemons = map[string]bool{
	"sshd":              true,
	"systemd":           true,
	"systemd-resolve":   true,
	"systemd-resolved":  true,
	"systemd-timesyn":   true,
	"systemd-timesyncd": true,
	"dhclient":          true,
	"dhcpcd":            true,
	"dbus-daemon":       true,
	"rpcbind":           true,
	"rpc.statd":         true,
	"rsyslogd":          true,
	"syslog-ng":         true,
	"chronyd":           true,
	"ntpd":              true,
	"cupsd":             true,
	"avahi-daemon":      true,
}

// systemPortFallback holds the well-known ports of the system daemons
// above. It classifies a port whose process is unknown, which happens
// when minitower runs without root.
var systemPortFallback = map[int]bool{
	22:  true, // ssh
	53:  true, // dns
	68:  true, // dhcp client
	111: true, // rpcbind
	123: true, // time sync
	137: true, // netbios name service
	138: true, // netbios datagram service
	139: true, // netbios session service
	514: true, // syslog
}

// SystemDaemon reports whether a process name belongs to the system
// itself rather than to an app, a database, or a container.
func SystemDaemon(name string) bool {
	return systemDaemons[name]
}

// SystemPort reports whether a listening port belongs to the system
// itself. Everything else belongs to apps, databases, and containers,
// so the Apps tab collects all that is not on the system list.
func SystemPort(port ListenPort) bool {
	if port.Docker {
		return false
	}
	if port.Process != "" {
		return systemDaemons[port.Process]
	}
	return systemPortFallback[port.Port]
}

// IsCommandMissing reports whether the read failed because the
// command is not installed on this system.
func IsCommandMissing(err error) bool {
	return errors.Is(err, exec.ErrNotFound)
}

// PortsRead is the result of one ports read. The parts fail on their
// own: a broken ports read keeps the firewall state, and a broken ufw
// read keeps the ports.
type PortsRead struct {
	Ports     []ListenPort
	PortsErr  error
	UFW       UFWStatus
	UFWErr    error
	DockerErr error // nil when Docker is absent or the read worked
}

// ReadPorts reads the listening sockets with their owners, the ufw
// state, and the Docker published ports.
func ReadPorts(ctx context.Context, run Runner) PortsRead {
	read := PortsRead{}
	out, err := run.Run(ctx, "ss", "-H", "-tulpn")
	if err != nil {
		read.PortsErr = err
	} else {
		read.Ports = ParseSSPorts(out)
		owners := readProcessOwners(ctx, run, read.Ports)
		for i := range read.Ports {
			if owner, ok := owners[read.Ports[i].PID]; ok {
				read.Ports[i].User = owner.user
				read.Ports[i].Args = owner.args
			}
		}
	}
	published, dockerErr := readDockerPorts(ctx, run)
	switch {
	case dockerErr == nil:
		markDockerPorts(read.Ports, published)
	case !IsCommandMissing(dockerErr):
		read.DockerErr = dockerErr
	}
	read.UFW, read.UFWErr = ReadUFW(ctx, run)
	sortPorts(read.Ports)
	return read
}

// ReadUFW reads the firewall state. A missing command is a plain
// state, and a read without root keeps its own reason.
func ReadUFW(ctx context.Context, run Runner) (UFWStatus, error) {
	out, err := run.Run(ctx, "ufw", "status", "verbose")
	if err != nil && IsCommandMissing(err) {
		return UFWStatus{State: UFWMissing}, nil
	}
	status := ParseUFWStatus(out)
	if status.State == UFWUnknown && err != nil {
		// ufw refuses every state read without root and tells it on
		// stderr, which reads drop. The reason in the output wins; a
		// blind failure of a non-root account means the same.
		if strings.Contains(strings.ToLower(out), "root") || !runningAsRoot(ctx, run) {
			return status, errors.New("ufw needs root")
		}
		return status, err
	}
	return status, nil
}

// runningAsRoot reports whether this process runs as root. A cheap
// account probe answers it where a failed command cannot.
func runningAsRoot(ctx context.Context, run Runner) bool {
	out, err := run.Run(ctx, "id", "-u")
	return err == nil && strings.TrimSpace(out) == "0"
}
