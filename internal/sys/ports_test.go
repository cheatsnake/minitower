package sys

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

// ssFixture holds the sockets of a small server: SSH, the systemd
// resolver, nginx with two workers, a Docker proxy, a DHCP client,
// PostgreSQL, and one broken line.
const ssFixture = `tcp   LISTEN 0      128          0.0.0.0:22        0.0.0.0:*    users:(("sshd",pid=489,fd=3))
tcp   LISTEN 0      128             [::]:22           [::]:*    users:(("sshd",pid=489,fd=4))
tcp   LISTEN 0      4096       127.0.0.53%lo:53    0.0.0.0:*    users:(("systemd-resolve",pid=521,fd=13))
tcp   LISTEN 0      511          0.0.0.0:80        0.0.0.0:*    users:(("nginx",pid=900,fd=6),("nginx",pid=901,fd=6))
tcp   LISTEN 0      4096               *:8080             *:*    users:(("docker-proxy",pid=1234,fd=4))
udp   UNCONN 0      0            127.0.0.53%lo:53    0.0.0.0:*    users:(("systemd-resolve",pid=521,fd=12))
udp   UNCONN 0      0                 0.0.0.0:68        0.0.0.0:*
tcp   LISTEN 0      128          0.0.0.0:5432      0.0.0.0:*    users:(("postgres",pid=777,fd=7))
broken line
`

// psFixture answers the owner read of the fixture sockets.
const psFixture = `    489 root     sshd: /usr/sbin/sshd -D
    521 systemd-resolve /usr/lib/systemd/systemd-resolved
    900 root     nginx: master process /usr/sbin/nginx -g daemon off;
   1234 root     /usr/bin/docker-proxy -proto tcp -host-ip 0.0.0.0 -host-port 8080
    777 postgres /usr/lib/postgresql/16/bin/postgres -D /var/lib/postgresql/16/main
`

// ufwFixture holds an active firewall with v4 and v6 rules, a port
// range, an app profile, and a deny rule.
const ufwFixture = `Status: active
Logging: on (low)
Default: deny (incoming), allow (outgoing), disabled (routed)
New profiles: skip

To                         Action      From
--                         ------      ----
22/tcp                     ALLOW       Anywhere
80/tcp                     ALLOW       Anywhere
80/tcp (v6)                ALLOW       Anywhere (v6)
3000:3100/tcp              ALLOW       10.0.0.0/8
OpenSSH                    ALLOW       Anywhere
8080/tcp                   DENY        Anywhere
`

// dockerFixture holds two containers: a web app published on both
// address families, a database bound to loopback, and an exposed but
// unpublished port.
const dockerFixture = `web|0.0.0.0:8080->80/tcp, :::8080->80/tcp
db|127.0.0.1:5433->5432/tcp
exposed|9000/tcp
`

func TestParseSSPorts(t *testing.T) {
	ports := ParseSSPorts(ssFixture)
	if len(ports) != 8 {
		t.Fatalf("got %d ports, want 8 (broken lines skipped)", len(ports))
	}
	ssh := ports[0]
	if ssh.Proto != "tcp" || ssh.State != "LISTEN" || ssh.Addr != "0.0.0.0" ||
		ssh.Port != 22 || ssh.Process != "sshd" || ssh.PID != 489 {
		t.Errorf("ssh port = %+v", ssh)
	}
	if ports[1].Addr != "::" || ports[1].Port != 22 {
		t.Errorf("ipv6 port = %+v", ports[1])
	}
	resolver := ports[2]
	if resolver.Addr != "127.0.0.53" || resolver.Port != 53 || resolver.Process != "systemd-resolve" {
		t.Errorf("resolver port = %+v (the interface suffix should fall away)", resolver)
	}
	nginx := ports[3]
	if nginx.Process != "nginx" || nginx.PID != 900 {
		t.Errorf("nginx port = %+v (the first process should name the row)", nginx)
	}
	if ports[4].Addr != "0.0.0.0" || ports[4].Process != "docker-proxy" {
		t.Errorf("docker port = %+v (the wildcard should read as 0.0.0.0)", ports[4])
	}
	if ports[5].Proto != "udp" || ports[5].State != "UNCONN" {
		t.Errorf("udp port = %+v", ports[5])
	}
	dhcp := ports[6]
	if dhcp.Proto != "udp" || dhcp.Port != 68 || dhcp.Process != "" || dhcp.PID != 0 {
		t.Errorf("dhcp port = %+v (a row without a process column is fine)", dhcp)
	}
	if ports[7].Process != "postgres" {
		t.Errorf("postgres port = %+v", ports[7])
	}
}

func TestParseSSPortsEmpty(t *testing.T) {
	for name, out := range map[string]string{
		"empty output": "",
		"header only":  "Netid State Recv-Q Send-Q Local Address:Port Peer Address:Port\n",
		"broken lines": "broken line\nanother one\n",
	} {
		if got := ParseSSPorts(out); len(got) != 0 {
			t.Errorf("%s: got %d ports, want none", name, len(got))
		}
	}
}

func TestParseProcessOwners(t *testing.T) {
	owners := parseProcessOwners(psFixture)
	if len(owners) != 5 {
		t.Fatalf("got %d owners, want 5", len(owners))
	}
	if owner := owners[900]; owner.user != "root" || !strings.Contains(owner.args, "nginx: master") {
		t.Errorf("nginx owner = %+v", owner)
	}
	if owner := owners[777]; owner.user != "postgres" {
		t.Errorf("postgres owner = %+v", owner)
	}
	if got := parseProcessOwners("broken\n\n"); len(got) != 0 {
		t.Errorf("broken owner output = %v, want none", got)
	}
}

func TestReadPorts(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"ss -H -tulpn": {out: ssFixture},
		"ps -ww -o pid=,user=,args= -p 489,521,900,1234,777": {out: psFixture},
		"ufw status verbose":                       {out: ufwFixture},
		"docker ps --format {{.Names}}|{{.Ports}}": {out: dockerFixture},
	}}
	read := ReadPorts(t.Context(), run)
	if read.PortsErr != nil {
		t.Fatalf("ports err = %v", read.PortsErr)
	}
	if read.UFWErr != nil || read.UFW.State != UFWActive {
		t.Fatalf("ufw = %+v, err = %v", read.UFW, read.UFWErr)
	}
	if read.DockerErr != nil {
		t.Fatalf("docker err = %v", read.DockerErr)
	}
	if len(read.Ports) != 8 {
		t.Fatalf("got %d ports, want 8", len(read.Ports))
	}

	// The rows sort by port, then protocol, then address.
	wantOrder := []int{22, 22, 53, 53, 68, 80, 5432, 8080}
	for i, want := range wantOrder {
		if read.Ports[i].Port != want {
			t.Errorf("port %d = %d, want %d", i, read.Ports[i].Port, want)
		}
	}
	if read.Ports[2].Proto != "tcp" || read.Ports[3].Proto != "udp" {
		t.Errorf("protocol order = %q then %q, want tcp then udp", read.Ports[2].Proto, read.Ports[3].Proto)
	}

	// The owner read fills the user and the command line.
	nginx := read.Ports[5]
	if nginx.Process != "nginx" || nginx.User != "root" || !strings.Contains(nginx.Args, "/usr/sbin/nginx") {
		t.Errorf("nginx row = %+v", nginx)
	}

	// Docker marks the proxy row and names its container.
	web := read.Ports[7]
	if !web.Docker || web.Container != "web" {
		t.Errorf("docker row = %+v", web)
	}
	if read.Ports[0].Docker {
		t.Errorf("the ssh row should not count as Docker: %+v", read.Ports[0])
	}
}

func TestReadPortsMissingTools(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"ss -H -tulpn": {out: "tcp LISTEN 0 128 0.0.0.0:22 0.0.0.0:*\n"},
		"docker ps --format {{.Names}}|{{.Ports}}": {err: fmt.Errorf("run docker: %w", exec.ErrNotFound)},
		"ufw status verbose":                       {err: fmt.Errorf("run ufw: %w", exec.ErrNotFound)},
	}}
	read := ReadPorts(t.Context(), run)
	if read.PortsErr != nil || len(read.Ports) != 1 {
		t.Fatalf("ports = %v, err = %v", read.Ports, read.PortsErr)
	}
	if read.DockerErr != nil {
		t.Errorf("a missing docker should stay quiet, err = %v", read.DockerErr)
	}
	if read.UFW.State != UFWMissing || read.UFWErr != nil {
		t.Errorf("ufw = %+v, err = %v, want the missing state", read.UFW, read.UFWErr)
	}
}

func TestReadPortsSSFails(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"ss -H -tulpn": {err: errors.New("ss boom")},
		"docker ps --format {{.Names}}|{{.Ports}}": {err: fmt.Errorf("run docker: %w", exec.ErrNotFound)},
		"ufw status verbose":                       {out: "Status: inactive\n"},
	}}
	read := ReadPorts(t.Context(), run)
	if read.PortsErr == nil {
		t.Fatal("a broken ss read should keep its error")
	}
	if read.UFW.State != UFWInactive {
		t.Errorf("ufw = %+v, want the state read to survive a broken ports read", read.UFW)
	}
}

func TestReadPortsWithoutRoot(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"ss -H -tulpn":                             {out: "tcp LISTEN 0 128 0.0.0.0:8080 0.0.0.0:*\n"},
		"ps -ww -o pid=,user=,args= -p 0":          {},
		"docker ps --format {{.Names}}|{{.Ports}}": {out: dockerFixture},
		"ufw status verbose":                       {out: "ERROR: You need to be root to run this script\n", err: errors.New("exit status 1")},
	}}
	read := ReadPorts(t.Context(), run)
	if len(read.Ports) != 1 {
		t.Fatalf("ports = %v", read.Ports)
	}
	// The socket has no process details, so the published port still
	// marks it as Docker.
	if !read.Ports[0].Docker || read.Ports[0].Container != "web" {
		t.Errorf("docker match without a process name = %+v", read.Ports[0])
	}
	if read.UFWErr == nil || read.UFWErr.Error() != "ufw needs root" {
		t.Errorf("ufw err = %v, want the root hint", read.UFWErr)
	}
}

func TestReadUFWWithoutRootProbe(t *testing.T) {
	// ufw fails blind: its root complaint goes to stderr, which reads
	// drop. The account probe names the reason.
	run := &cmdRunner{answers: map[string]cmdResult{
		"ufw status verbose": {err: errors.New("exit status 1")},
		"id -u":              {out: "1000\n"},
	}}
	status, err := ReadUFW(t.Context(), run)
	if status.State != UFWUnknown {
		t.Fatalf("state = %v, want unknown", status.State)
	}
	if err == nil || err.Error() != "ufw needs root" {
		t.Fatalf("err = %v, want the root hint from the probe", err)
	}
}

func TestReadUFWRootKeepsOwnError(t *testing.T) {
	// A root account meets no root wall: the blind failure is ufw's
	// own, so the read keeps its error.
	run := &cmdRunner{answers: map[string]cmdResult{
		"ufw status verbose": {err: errors.New("exit status 1")},
		"id -u":              {out: "0\n"},
	}}
	_, err := ReadUFW(t.Context(), run)
	if err == nil || err.Error() != "exit status 1" {
		t.Fatalf("err = %v, want the raw error of a root read", err)
	}
}

func TestParseUFWStatus(t *testing.T) {
	status := ParseUFWStatus(ufwFixture)
	if status.State != UFWActive {
		t.Fatalf("state = %v, want active", status.State)
	}
	if status.DefaultIn != "deny" {
		t.Errorf("default incoming = %q, want deny", status.DefaultIn)
	}
	if len(status.Rules) != 6 {
		t.Fatalf("got %d rules, want 6", len(status.Rules))
	}
	ssh := status.Rules[0]
	if ssh.To != "22/tcp" || ssh.Port != 22 || ssh.PortHi != 22 || ssh.Proto != "tcp" ||
		ssh.Action != "ALLOW" || ssh.From != "Anywhere" {
		t.Errorf("ssh rule = %+v", ssh)
	}
	v6 := status.Rules[2]
	if v6.Port != 80 || v6.Proto != "tcp" || !strings.Contains(v6.From, "(v6)") {
		t.Errorf("v6 rule = %+v (the (v6) mark should not break the proto)", v6)
	}
	span := status.Rules[3]
	if span.Port != 3000 || span.PortHi != 3100 || span.From != "10.0.0.0/8" {
		t.Errorf("range rule = %+v", span)
	}
	profile := status.Rules[4]
	if profile.To != "OpenSSH" || profile.Port != 0 || profile.Action != "ALLOW" {
		t.Errorf("profile rule = %+v (an app profile names no port)", profile)
	}
	if status.Rules[5].Action != "DENY" || status.Rules[5].Port != 8080 {
		t.Errorf("deny rule = %+v", status.Rules[5])
	}
}

func TestParseUFWStatusStates(t *testing.T) {
	if got := ParseUFWStatus("Status: inactive\n"); got.State != UFWInactive {
		t.Errorf("inactive state = %v", got.State)
	}
	for name, out := range map[string]string{
		"empty output": "",
		"error output": "ERROR: You need to be root to run this script\n",
	} {
		if got := ParseUFWStatus(out); got.State != UFWUnknown || len(got.Rules) != 0 {
			t.Errorf("%s: status = %+v, want unknown without rules", name, got)
		}
	}
}

func TestMatchUFW(t *testing.T) {
	rules := ParseUFWStatus(ufwFixture).Rules
	if rule, ok := MatchUFW(rules, 22, "tcp"); !ok || rule.Action != "ALLOW" {
		t.Errorf("port 22 tcp = %+v, %v", rule, ok)
	}
	if _, ok := MatchUFW(rules, 22, "udp"); ok {
		t.Error("port 22 udp should not match a tcp rule")
	}
	if rule, ok := MatchUFW(rules, 3050, "tcp"); !ok || rule.Port != 3000 {
		t.Errorf("port 3050 = %+v, %v (a range should match)", rule, ok)
	}
	if _, ok := MatchUFW(rules, 22, "sctp"); ok {
		t.Error("an unknown protocol should not match")
	}
	if _, ok := MatchUFW(rules, 9000, "tcp"); ok {
		t.Error("port 9000 has no rule")
	}
	// A rule without a protocol matches both protocols.
	both := []UFWRule{{Port: 25, PortHi: 25, Action: "ALLOW", From: "Anywhere"}}
	if _, ok := MatchUFW(both, 25, "udp"); !ok {
		t.Error("a proto-less rule should match udp too")
	}
}

func TestParseDockerPorts(t *testing.T) {
	ports := parseDockerPorts(dockerFixture)
	if len(ports) != 3 {
		t.Fatalf("got %d ports, want 3 (the exposed port has no host side)", len(ports))
	}
	if ports[0].Port != 8080 || ports[0].Proto != "tcp" || ports[0].Container != "web" {
		t.Errorf("web port = %+v", ports[0])
	}
	if ports[1].Port != 8080 || ports[1].Container != "web" {
		t.Errorf("web v6 port = %+v", ports[1])
	}
	if ports[2].Port != 5433 || ports[2].Container != "db" {
		t.Errorf("db port = %+v", ports[2])
	}
	for name, out := range map[string]string{
		"empty":   "",
		"broken":  "no separator here\nname|garbage\n",
		"exposed": "app|9000/tcp\n",
	} {
		if got := parseDockerPorts(out); len(got) != 0 {
			t.Errorf("%s: got %v, want none", name, got)
		}
	}
}

func TestSystemPort(t *testing.T) {
	cases := []struct {
		name string
		port ListenPort
		want bool
	}{
		{"ssh daemon", ListenPort{Process: "sshd", Port: 22}, true},
		{"resolver", ListenPort{Process: "systemd-resolve", Port: 53}, true},
		{"dhcp client", ListenPort{Process: "dhclient", Port: 68}, true},
		{"web server", ListenPort{Process: "nginx", Port: 80}, false},
		{"database", ListenPort{Process: "postgres", Port: 5432}, false},
		{"docker proxy", ListenPort{Process: "docker-proxy", Port: 8080, Docker: true}, false},
		{"unknown system port", ListenPort{Port: 22}, true},
		{"unknown app port", ListenPort{Port: 8080}, false},
	}
	for _, c := range cases {
		if got := SystemPort(c.port); got != c.want {
			t.Errorf("%s: SystemPort = %v, want %v", c.name, got, c.want)
		}
	}
	if !SystemDaemon("sshd") || SystemDaemon("nginx") {
		t.Error("SystemDaemon should know sshd and not nginx")
	}
}

func TestIsCommandMissing(t *testing.T) {
	if !IsCommandMissing(fmt.Errorf("run docker: %w", exec.ErrNotFound)) {
		t.Error("a wrapped ErrNotFound should count as missing")
	}
	if IsCommandMissing(errors.New("exit status 1")) {
		t.Error("a plain failure should not count as missing")
	}
}
