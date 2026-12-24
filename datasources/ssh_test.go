package datasources

import (
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SebastianOehm/unraid-motd/utils"
)

const (
	testSSHClient   = "192.168.178.86"
	testSSHAttacker = "203.0.113.9"
	testSSHPrefix   = "Dec 23 09:00:00 Tower sshd-session[100]: "
	testSSHLogin    = "Dec 23 08:00:00 Tower sshd-session[200]: Accepted publickey for root from 192.168.178.86 port 50000 ssh2: ED25519 SHA256:abc"
	testSSHFailed   = "Dec 23 09:00:00 Tower sshd-session[100]: Failed password for root from 203.0.113.9 port 4000 ssh2"
)

var testSSHNow = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

// parseSSHLines runs log lines through the parser
func parseSSHLines(t *testing.T, now time.Time, lines ...string) []*sshConnection {
	t.Helper()

	collected := sshLog{now: now, open: map[sshConnKey]*sshConnection{}}
	if err := collected.read(strings.NewReader(strings.Join(lines, "\n") + "\n")); err != nil {
		t.Fatal(err)
	}

	return collected.connections
}

// newSSHConf returns the default config as it is used at runtime
func newSSHConf() *ConfSSH {
	conf := Conf{}
	conf.Init()
	conf.SSH.Load(&conf)

	return &conf.SSH
}

func renderSSHPlain(connections []*sshConnection, conf *ConfSSH, sshConn string) string {
	return utils.StripANSI(renderSSH(connections, conf, sshConn, testSSHNow))
}

func assertContains(t *testing.T, got string, wants ...string) {
	t.Helper()

	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestSSHAccepted(t *testing.T) {
	for name, testCase := range map[string]struct{ line, user, addr, port, method string }{
		"publickey": {testSSHLogin, "root", testSSHClient, "50000", "publickey"},
		"old daemon name": {
			"Dec  3 08:00:00 Tower sshd[7]: Accepted password for root from 10.0.0.2 port 22 ssh2",
			"root", "10.0.0.2", "22", "password",
		},
		"PAM and IPv6": {
			"2026-12-23T08:00:00.123456+01:00 Tower sshd-session[7]: Accepted keyboard-interactive/pam for root from 2001:db8::1 port 23 ssh2",
			"root", "2001:db8::1", "23", "keyboard-interactive/pam",
		},
		"IPv4 in IPv6": {
			"Dec 23 08:00:00 Tower sshd[7]: Accepted none for root from ::ffff:10.0.0.2 port 24 ssh2",
			"root", "10.0.0.2", "24", "none",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := parseSSHLines(t, testSSHNow, testCase.line)
			if len(got) != 1 {
				t.Fatalf("got %d connections, want 1", len(got))
			}
			conn := got[0]
			if !conn.Accepted || conn.User != testCase.user || conn.Addr != netip.MustParseAddr(testCase.addr) ||
				conn.Port != testCase.port || conn.Method != testCase.method {
				t.Errorf("got %+v, want %+v", *conn, testCase)
			}
		})
	}
}

func TestSSHFailed(t *testing.T) {
	for _, message := range []string{
		"Failed password for root from 203.0.113.9 port 4000 ssh2",
		"Failed password for invalid user admin from 203.0.113.9 port 4000 ssh2",
		"Failed keyboard-interactive/pam for root from 203.0.113.9 port 4000 ssh2",
		"Invalid user admin from 203.0.113.9 port 4000",
		"Invalid user  from 203.0.113.9 port 4000",
		"error: PAM: Authentication failure for root from 203.0.113.9",
		"error: PAM: User not known to the underlying authentication module for illegal user admin from 203.0.113.9",
		"error: maximum authentication attempts exceeded for root from 203.0.113.9 port 4000 ssh2 [preauth]",
		"Connection closed by authenticating user root 203.0.113.9 port 4000 [preauth]",
		"Connection reset by invalid user admin 203.0.113.9 port 4000 [preauth]",
		"Disconnected from authenticating user root 203.0.113.9 port 4000 [preauth]",
		// The client chooses the user name, the address at the end is the real one
		"Invalid user root from 1.2.3.4 port 1 from 203.0.113.9 port 4000",
		"Failed password for invalid user x from 1.2.3.4 port 1 ssh2 from 203.0.113.9 port 4000 ssh2",
		"Invalid user Accepted password for root from 1.2.3.4 port 1 ssh2 from 203.0.113.9 port 4000",
	} {
		got := parseSSHLines(t, testSSHNow, testSSHPrefix+message)
		if len(got) != 1 || got[0].Accepted || got[0].Addr.String() != testSSHAttacker {
			t.Errorf("%s: got %+v, want one failed login from %s", message, got, testSSHAttacker)
		}
	}
}

// The key ID of a certificate is chosen by the client and logged after the real address
func TestSSHCertificateKeyID(t *testing.T) {
	keyDetails := " ssh2: RSA-CERT SHA256:abc ID a from 9.9.9.9 port 1 ssh2: x from 9.9.9.9 port 1 ssh2 (serial 0) CA ED25519 SHA256:def"

	got := parseSSHLines(t, testSSHNow,
		testSSHPrefix+"Failed publickey for root from 203.0.113.9 port 4000"+keyDetails,
		testSSHPrefix+"Connection closed by authenticating user root 203.0.113.9 port 4000 [preauth]")
	if len(got) != 1 || got[0].Accepted || got[0].Addr.String() != testSSHAttacker {
		t.Errorf("failed: got %d connections, want one failed login from %s", len(got), testSSHAttacker)
	}

	got = parseSSHLines(t, testSSHNow, testSSHPrefix+"Accepted publickey for root from 192.168.178.86 port 50000"+keyDetails)
	if len(got) != 1 || got[0].Addr.String() != testSSHClient || got[0].User != "root" {
		t.Errorf("accepted: got %d connections, want one login from %s", len(got), testSSHClient)
	}
}

// OpenSSH cuts off long messages, the client can choose the text at the cut
func TestSSHTruncatedMessage(t *testing.T) {
	for _, parts := range [][2]string{
		{"Connection closed by invalid user ", "a 9.9.9.9 port 1"},
		{"Failed publickey for root from 203.0.113.9 port 4000 ssh2: RSA-CERT SHA256:abc ID ", " from 9.9.9.9 port 1 ssh2"},
	} {
		message := parts[0] + strings.Repeat("x", sshMaxMessage-len(parts[0])-len(parts[1])) + parts[1]
		got := parseSSHLines(t, testSSHNow,
			testSSHPrefix+"Invalid user xxx from 203.0.113.9 port 4000",
			testSSHPrefix+message)
		if len(got) != 1 || got[0].Addr.String() != testSSHAttacker {
			t.Errorf("%s: got %d connections, want one failed login from %s", parts[0], len(got), testSSHAttacker)
		}
	}
}

func TestSSHUnrelatedLines(t *testing.T) {
	got := parseSSHLines(t, testSSHNow,
		"",
		testSSHPrefix+"Connection closed by 203.0.113.9 port 4000 [preauth]",
		testSSHPrefix+"Disconnected from user root 192.168.178.86 port 50000",
		testSSHPrefix+"Received disconnect from 203.0.113.9 port 4000:11: disconnected by user [preauth]",
		testSSHPrefix+"Postponed keyboard-interactive for root from 203.0.113.9 port 4000 ssh2 [preauth]",
		testSSHPrefix+"Failed password for root from not-an-address port 4000 ssh2",
		"Dec 23 09:00:00 Tower app[1]: sshd[2]: Accepted password for root from 203.0.113.9 port 1 ssh2",
		"Xyz 23 09:00:00 Tower sshd[1]: Failed password for root from 203.0.113.9 port 4000 ssh2",
	)
	if len(got) != 0 {
		t.Errorf("got %d connections, want none", len(got))
	}
}

func TestSSHConnectionsAreCountedOnce(t *testing.T) {
	got := parseSSHLines(t, testSSHNow,
		// One connection with several messages
		testSSHPrefix+"Invalid user admin from 203.0.113.9 port 4000",
		testSSHPrefix+"Failed none for invalid user admin from 203.0.113.9 port 4000 ssh2",
		testSSHPrefix+"Failed password for invalid user admin from 203.0.113.9 port 4000 ssh2",
		testSSHPrefix+"Connection closed by invalid user admin 203.0.113.9 port 4000 [preauth]",
		// A typo before the login is no failed login
		"Dec 23 09:01:00 Tower sshd-session[300]: Failed password for root from 192.168.178.86 port 50001 ssh2",
		"Dec 23 09:01:05 Tower sshd-session[300]: Accepted password for root from 192.168.178.86 port 50001 ssh2",
		// The process id is used again after that login
		"Dec 23 09:30:00 Tower sshd-session[300]: Failed password for root from 192.168.178.86 port 50002 ssh2",
	)
	if len(got) != 3 || got[0].Accepted || !got[1].Accepted || got[2].Accepted {
		t.Errorf("got %d connections, want failed, accepted, failed", len(got))
	}
}

func TestParseLogTime(t *testing.T) {
	newYear := time.Date(2027, 1, 1, 0, 30, 0, 0, time.UTC)
	leapDay := time.Date(2029, 1, 5, 0, 0, 0, 0, time.UTC)
	for name, testCase := range map[string]struct {
		raw  string
		now  time.Time
		want time.Time
	}{
		"same year":      {"Dec 23 09:00:00", testSSHNow, time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)},
		"padded day":     {"Dec  3 09:00:00", testSSHNow, time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)},
		"last year":      {"Dec 31 23:59:00", newYear, time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)},
		"small skew":     {"Dec 23 10:05:00", testSSHNow, time.Date(2026, 12, 23, 10, 5, 0, 0, time.UTC)},
		"leap day":       {"Feb 29 01:00:00", leapDay, time.Date(2028, 2, 29, 1, 0, 0, 0, time.UTC)},
		"RFC 3339":       {"2026-12-23T09:00:00+01:00", testSSHNow, time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)},
		"invalid":        {"Dec 41 09:00:00", testSSHNow, time.Time{}},
		"invalid RFC":    {"2026-13-23T09:00:00Z", testSSHNow, time.Time{}},
		"no such date":   {"Feb 30 01:00:00", testSSHNow, time.Time{}},
		"unknown format": {"yesterday", testSSHNow, time.Time{}},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := parseLogTime(testCase.raw, testCase.now)
			if ok == testCase.want.IsZero() || !got.Equal(testCase.want) {
				t.Errorf("got %v (%v), want %v", got, ok, testCase.want)
			}
		})
	}
}

func TestRenderSSH(t *testing.T) {
	connections := parseSSHLines(t, testSSHNow, testSSHLogin, testSSHFailed,
		"Dec 23 09:10:00 Tower sshd-session[101]: Failed password for root from 203.0.113.9 port 4001 ssh2",
		"Dec 23 09:20:00 Tower sshd-session[102]: Failed password for root from 198.51.100.7 port 4002 ssh2",
		"Dec 20 09:00:00 Tower sshd-session[90]: Failed password for root from 198.51.100.8 port 4003 ssh2",
	)

	assertContains(t, renderSSHPlain(connections, newSSHConf(), ""),
		"SSH Logins: OK", "Last login │ 2h │ root from 192.168.178.86 (publickey)",
		"Failed (24h) │ 3 ", "2 IPs, most from 203.0.113.9 (2)")

	conf := newSSHConf()
	conf.FailedHours = 0
	assertContains(t, renderSSHPlain(connections, conf, ""), " Failed │ 4 ", "3 IPs")

	conf = newSSHConf()
	conf.Ignore = []string{testSSHClient, " 203.0.113.9 ", "not an address"}
	assertContains(t, renderSSHPlain(connections, conf, ""), "Last login │ none", "Failed (24h) │ 1 ", "from 198.51.100.7")
}

func TestRenderSSHThresholds(t *testing.T) {
	connections := parseSSHLines(t, testSSHNow, testSSHLogin, testSSHFailed,
		"Dec 23 09:10:00 Tower sshd-session[101]: Failed password for root from 203.0.113.9 port 4001 ssh2")

	for _, testCase := range []struct {
		warn, crit int
		want       string
	}{
		{3, 4, utils.Good("OK")},
		{2, 3, utils.Warn("Warning")},
		{1, 2, utils.Err("Critical")},
		{0, 2, utils.Err("Critical")},
		{0, 0, utils.Good("OK")},
	} {
		conf := newSSHConf()
		conf.FailedWarn, conf.FailedCrit = testCase.warn, testCase.crit
		assertContains(t, renderSSH(connections, conf, "", testSSHNow), "SSH Logins: "+testCase.want)
	}
}

func TestRenderSSHWarningsOnly(t *testing.T) {
	connections := parseSSHLines(t, testSSHNow, testSSHLogin, testSSHFailed)
	conf := newSSHConf()
	*conf.WarnOnly = true

	got := renderSSHPlain(connections, conf, "")
	if strings.Contains(got, "Last login") || strings.Contains(got, "Failed") {
		t.Errorf("rows without a warning are shown:\n%s", got)
	}

	conf.FailedWarn = 1
	got = renderSSHPlain(connections, conf, "")
	assertContains(t, got, "SSH Logins: Warning", "Failed (24h) │ 1 ")
	if strings.Contains(got, "Last login") {
		t.Errorf("last login is shown:\n%s", got)
	}
}

func TestRenderSSHOwnSession(t *testing.T) {
	connections := parseSSHLines(t, testSSHNow, testSSHLogin,
		"Dec 23 09:59:00 Tower sshd-session[400]: Accepted password for root from 192.168.178.86 port 50009 ssh2")

	for sshConn, want := range map[string]string{
		"192.168.178.86 50009 192.168.178.73 22": "Last login │ 2h ",
		"192.168.178.86 50008 192.168.178.73 22": "Last login │ 1m ",
		"192.168.178.99 50009 192.168.178.73 22": "Last login │ 1m ",
		"":                                       "Last login │ 1m ",
		"garbage":                                "Last login │ 1m ",
	} {
		assertContains(t, renderSSHPlain(connections, newSSHConf(), sshConn), want)
	}
}

func TestRenderSSHFitsWidth(t *testing.T) {
	connections := parseSSHLines(t, testSSHNow,
		"Dec 23 08:00:00 Tower sshd-session[1]: Accepted keyboard-interactive/pam for root from 2001:db8:1111:2222:3333:4444:5555:6666 port 1 ssh2")

	got := renderSSHPlain(connections, newSSHConf(), "")
	assertContains(t, got, "2001:db8:1111:2222:3333:4444:5555:", "pam)")
	for _, line := range strings.Split(got, "\n") {
		if width := len([]rune(line)); width != 60 {
			t.Errorf("line is %d wide, want 60: %s", width, line)
		}
	}
}

func TestRenderSSHJSON(t *testing.T) {
	JSONMode = true
	defer func() { JSONMode = false }()

	conf := newSSHConf()
	conf.FailedWarn = 1
	content := renderSSH(parseSSHLines(t, testSSHNow, testSSHLogin, testSSHFailed), conf, "", testSSHNow)

	var result ModuleResult
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		t.Fatal(err)
	}
	if result.Title != "SSH Logins" || result.Status == nil || *result.Status != StatusWarning || len(result.Rows) != 2 {
		t.Errorf("unexpected result %s", content)
	}
}

func TestReadSSHLogs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "syslog")
	if _, err := readSSHLogs(path, testSSHNow); err == nil {
		t.Error("expected an error for a missing log")
	}

	write := func(name, content string) {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, "")
	got, err := readSSHLogs(path, testSSHNow)
	if err != nil || len(got) != 0 {
		t.Errorf("empty log: got %d connections, error %v", len(got), err)
	}

	// The connection starts in the rotated log, the current one has a very long line
	write(path+".1", testSSHFailed+"\n")
	write(path, strings.Repeat("x", 3*sshLogBuffer)+" sshd\n"+
		"Dec 23 09:00:05 Tower sshd-session[100]: Accepted password for root from 203.0.113.9 port 4000 ssh2\n"+testSSHLogin)
	got, err = readSSHLogs(path, testSSHNow)
	if err != nil || len(got) != 2 || !got[0].Accepted || !got[1].Accepted {
		t.Errorf("rotated log: got %d connections, error %v", len(got), err)
	}
}
