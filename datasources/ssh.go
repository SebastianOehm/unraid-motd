package datasources

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/text"
	log "github.com/sirupsen/logrus"

	"github.com/SebastianOehm/unraid-motd/utils"
)

const (
	// sshLogFile is the system log, rotated to syslog.1, syslog.2, ...
	sshLogFile = "/var/log/syslog"
	// sshIdentCfg is relative to servicesCfgDir and holds Unraid's USE_SSH setting
	sshIdentCfg = "ident.cfg"
	// sshLogBuffer is the read buffer, the rest of a longer line is dropped
	sshLogBuffer = 64 * 1024
	// sshMaxMessage is the length at which OpenSSH cuts off a log message
	sshMaxMessage = 500
	// sshClockSkew is how far in the future a log time may be before it counts as last year's
	sshClockSkew = 24 * time.Hour

	sshDefaultFailedHours = 24
	sshDefaultFailedWarn  = 5
	sshDefaultFailedCrit  = 20
)

// ErrSSHDisabled is returned (wrapped in ModuleNotAvailable) when SSH is turned off in Unraid
var ErrSSHDisabled = errors.New("SSH is disabled")

// sshLineRe splits a syslog line of the SSH daemon into time, process id and message.
// Since OpenSSH 9.8 sshd-session handles the connections. The time is the classic
// "Dec 23 10:00:00" or RFC 3339.
var sshLineRe = regexp.MustCompile(`^([A-Z][a-z]{2} [ \d]\d \d{2}:\d{2}:\d{2}|\d{4}-\d{2}-\d{2}T\S+) \S+ sshd(?:-session)?\[(\d+)\]: (.*)$`)

// sshAcceptedRe matches a successful login: method, user, address and port. The user
// exists on the server and has no spaces, so the first address is the real one. Key
// details after "ssh2" can contain any text from a certificate.
var sshAcceptedRe = regexp.MustCompile(`^Accepted (\S+) for (\S+) from (\S+) port (\d+) ssh2(?:: .*)?$`)

// sshFailedRes match the messages of a login that was tried and did not succeed (yet),
// with the address as the only group. The user name is chosen by the client and may
// contain anything, so every pattern is anchored at both ends and the last
// address is the real one. "Failed publickey" lines with key details after "ssh2" are
// left out on purpose: a certificate can put more text of the client there. Such a
// connection is still counted by the message about its end.
var sshFailedRes = []*regexp.Regexp{
	regexp.MustCompile(`^Failed \S+ for .* from (\S+) port \d+ ssh2$`),
	regexp.MustCompile(`^Invalid user .* from (\S+)(?: port \d+)?$`),
	regexp.MustCompile(`^error: PAM: .* for .* from (\S+)$`),
	regexp.MustCompile(`^error: maximum authentication attempts exceeded for .* from (\S+) port \d+ ssh2(?: \[preauth\])?$`),
	regexp.MustCompile(`^(?:Connection closed by|Connection reset by|Disconnected from) (?:authenticating|invalid) user .* (\S+) port \d+(?: \[preauth\])?$`),
}

// ConfSSH extends ConfBase with the settings for failed logins
type ConfSSH struct {
	ConfBase `yaml:",inline"`
	// Hours to look back for failed logins, 0 counts everything in the log
	FailedHours int `yaml:"failed_hours"`
	// Failed logins at or above which the module is a warning, 0 disables
	FailedWarn int `yaml:"failed_warn"`
	// Failed logins at or above which the module is critical, 0 disables
	FailedCrit int `yaml:"failed_crit"`
	// IP addresses to ignore
	Ignore []string `yaml:"ignore"`
}

// Init sets default values
func (c *ConfSSH) Init() {
	c.ConfBase.Init()
	// The last login is never a warning, so it would be hidden by default
	c.WarnOnly = new(bool)
	c.FailedHours = sshDefaultFailedHours
	c.FailedWarn = sshDefaultFailedWarn
	c.FailedCrit = sshDefaultFailedCrit
	c.Ignore = []string{}
}

// sshConnection is one connection on which a login was tried
type sshConnection struct {
	Addr netip.Addr
	// Time of the login, or of the last failed attempt
	Time     time.Time
	Accepted bool
	// Only set when Accepted
	Port   string
	User   string
	Method string
}

// sshConnKey identifies a connection in the log, not every message has the port
type sshConnKey struct {
	pid  string
	addr netip.Addr
}

// sshLog collects the connections of one or more log files, oldest first
type sshLog struct {
	now         time.Time
	connections []*sshConnection
	open        map[sshConnKey]*sshConnection
}

// sshSource is an address with its number of failed logins
type sshSource struct {
	addr  netip.Addr
	count int
}

// GetSSH reports the last SSH login and the number of failed ones
func GetSSH(channel chan<- SourceReturn, conf *Conf) {
	sourceConf := conf.SSH
	sourceConf.Load(conf)

	returnData := NewSourceReturn(conf.debug)
	defer func() {
		channel <- returnData.Return()
	}()

	if serviceDisabled(filepath.Join(servicesCfgDir, sshIdentCfg), "USE_SSH") {
		returnData.Error = &ModuleNotAvailable{"ssh", ErrSSHDisabled}

		return
	}

	now := time.Now()
	connections, err := readSSHLogs(sshLogFile, now)
	if err != nil {
		returnData.Content, returnData.Error = unavailable(sourceConf, "SSH Logins", "ssh", err)

		return
	}

	returnData.Content = renderSSH(connections, &sourceConf, os.Getenv("SSH_CONNECTION"), now)
}

// readSSHLogs reads the log and its two latest rotated files, oldest first.
// Only the log itself has to exist.
func readSSHLogs(path string, now time.Time) ([]*sshConnection, error) {
	collected := sshLog{now: now, open: map[sshConnKey]*sshConnection{}}

	for _, rotated := range []string{path + ".2", path + ".1"} {
		if err := collected.readFile(rotated); err != nil {
			log.Debugf("[ssh] skipping rotated log: %v", err)
		}
	}
	if err := collected.readFile(path); err != nil {
		return nil, err
	}

	return collected.connections, nil
}

func (l *sshLog) readFile(path string) error {
	file, err := os.Open(path) // #nosec G304 -- fixed path, only tests use another one
	if err != nil {
		return fmt.Errorf("open log: %w", err)
	}
	defer file.Close()

	if err = l.read(file); err != nil {
		return fmt.Errorf("read log %s: %w", path, err)
	}

	return nil
}

func (l *sshLog) read(input io.Reader) error {
	reader := bufio.NewReaderSize(input, sshLogBuffer)
	continued := false
	for {
		line, isPrefix, err := reader.ReadLine()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err //nolint:wrapcheck // wrapped by readFile
		}
		if !continued {
			l.addLine(string(line))
		}
		continued = isPrefix
	}
}

// addLine updates the connections with one log line, other lines are ignored
func (l *sshLog) addLine(line string) {
	// Most lines are not from sshd, this is much cheaper than the regular expression
	if !strings.Contains(line, " sshd") {
		return
	}
	fields := sshLineRe.FindStringSubmatch(line)
	if fields == nil {
		return
	}
	logTime, ok := parseLogTime(fields[1], l.now)
	if !ok {
		return
	}
	pid, message := fields[2], fields[3]

	if match := sshAcceptedRe.FindStringSubmatch(message); match != nil {
		addr, addrOK := parseSSHAddr(match[3])
		if !addrOK {
			return
		}
		conn := l.connection(pid, addr)
		conn.Accepted = true
		conn.Time = logTime
		conn.Method = match[1]
		conn.User = sanitizeText(match[2])
		conn.Port = match[4]

		return
	}

	if addr, failed := parseSSHFailure(message); failed {
		l.connection(pid, addr).Time = logTime
	}
}

// connection returns the open connection of a process, or adds a new one. After a
// login the process id belongs to a new connection.
func (l *sshLog) connection(pid string, addr netip.Addr) *sshConnection {
	key := sshConnKey{pid, addr}
	conn, ok := l.open[key]
	if !ok || conn.Accepted {
		conn = &sshConnection{Addr: addr}
		l.open[key] = conn
		l.connections = append(l.connections, conn)
	}

	return conn
}

// parseSSHFailure returns the address of a message about a failed login. A message that
// was cut off is ignored: a long user name can push out the real address, so that the
// message ends with an address chosen by the client.
func parseSSHFailure(message string) (addr netip.Addr, ok bool) {
	if len(message) >= sshMaxMessage {
		return netip.Addr{}, false
	}

	for _, failedRe := range sshFailedRes {
		if match := failedRe.FindStringSubmatch(message); match != nil {
			return parseSSHAddr(match[1])
		}
	}

	return netip.Addr{}, false
}

// parseSSHAddr parses an IP address, IPv4 in IPv6 notation becomes plain IPv4
func parseSSHAddr(raw string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}, false
	}

	return addr.Unmap(), true
}

// parseLogTime parses the time of a syslog line. The classic format has no year, so
// the latest year that does not put the time in the future is used.
func parseLogTime(raw string, now time.Time) (time.Time, bool) {
	if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return parsed, true
	}

	for _, year := range []int{now.Year(), now.Year() - 1} {
		parsed, err := time.ParseInLocation("2006 Jan _2 15:04:05", strconv.Itoa(year)+" "+raw, now.Location())
		if err == nil && !parsed.After(now.Add(sshClockSkew)) {
			return parsed, true
		}
	}

	return time.Time{}, false
}

// isOwnSession reports whether the connection is the one motd runs in. sshConn is the
// SSH_CONNECTION variable: client address, client port, server address, server port.
func isOwnSession(conn *sshConnection, sshConn string) bool {
	fields := strings.Fields(sshConn)
	if len(fields) < 2 {
		return false
	}
	addr, ok := parseSSHAddr(fields[0])

	return ok && conn.Addr == addr && conn.Port == fields[1]
}

// ignoredAddrs parses the ignore list, entries that are not an IP address are skipped
func ignoredAddrs(ignore []string) map[netip.Addr]bool {
	ignored := map[netip.Addr]bool{}
	for _, entry := range ignore {
		addr, ok := parseSSHAddr(strings.TrimSpace(entry))
		if !ok {
			log.Warnf("[ssh] ignore: %q is not an IP address", entry)

			continue
		}
		ignored[addr] = true
	}

	return ignored
}

// summarizeSSH returns the last login other than the own session (nil without one) and
// the addresses with failed logins since the given time, most failures first.
func summarizeSSH(connections []*sshConnection, ignore []string, sshConn string, since time.Time) (last *sshConnection, sources []sshSource) {
	ignored := ignoredAddrs(ignore)
	counts := map[netip.Addr]int{}

	for _, conn := range connections {
		// An ignored link-local address matches on every interface
		if ignored[conn.Addr] || ignored[conn.Addr.WithZone("")] {
			continue
		}
		if !conn.Accepted {
			if !conn.Time.Before(since) {
				counts[conn.Addr]++
			}

			continue
		}
		if !isOwnSession(conn, sshConn) && (last == nil || !conn.Time.Before(last.Time)) {
			last = conn
		}
	}

	for addr, count := range counts {
		sources = append(sources, sshSource{addr, count})
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].count != sources[j].count {
			return sources[i].count > sources[j].count
		}

		return sources[i].addr.Less(sources[j].addr)
	})

	return last, sources
}

// formatSSHSources describes where the failed logins came from
func formatSSHSources(sources []sshSource) string {
	switch len(sources) {
	case 0:
		return ""
	case 1:
		return "from " + sources[0].addr.String()
	default:
		return fmt.Sprintf("%d IPs, most from %s (%d)", len(sources), sources[0].addr, sources[0].count)
	}
}

// renderSSH renders the last login and the failed logins. With warnings_only the last
// login is hidden, and the failed logins too while they are below the thresholds.
func renderSSH(connections []*sshConnection, sourceConf *ConfSSH, sshConn string, now time.Time) string {
	since := time.Time{}
	failedLabel := "Failed"
	if sourceConf.FailedHours > 0 {
		since = now.Add(-time.Duration(sourceConf.FailedHours) * time.Hour)
		failedLabel = fmt.Sprintf("Failed (%dh)", sourceConf.FailedHours)
	}
	last, sources := summarizeSSH(connections, sourceConf.Ignore, sshConn, since)

	failed := 0
	for _, source := range sources {
		failed += source.count
	}
	level := thresholdLevel(failed, sourceConf.FailedWarn, sourceConf.FailedCrit)

	var rows [][]string
	if !*sourceConf.WarnOnly {
		if last == nil {
			rows = append(rows, []string{"Last login", "none", ""})
		} else {
			rows = append(rows, []string{"Last login", formatAge(last.Time, now), fmt.Sprintf("%s from %s (%s)", last.User, last.Addr, last.Method)})
		}
	}
	if !*sourceConf.WarnOnly || level != sysOK {
		rows = append(rows, []string{failedLabel, sshStatus(strconv.Itoa(failed), level), formatSSHSources(sources)})
	}

	outputTable := GetTableWriter(sourceConf)
	labelWidth, valueWidth := 0, 0
	for _, row := range rows {
		labelWidth = max(labelWidth, len(row[0]))
		valueWidth = max(valueWidth, text.RuneWidthWithoutEscSequences(row[1]))
		outputTable.AppendRow([]interface{}{row[0], row[1], row[2]})
	}
	wrapThirdColumn(outputTable, labelWidth, valueWidth, sourceConf)

	title := map[sysLevel]string{sysOK: "OK", sysWarning: "Warning", sysCritical: "Critical"}[level]

	return RenderTable(outputTable, "SSH Logins: "+sshStatus(title, level))
}

// sshStatus colors text by level, green when it is OK
func sshStatus(value string, level sysLevel) string {
	if level == sysOK {
		return utils.Good(value)
	}

	return colorByLevel(value, level)
}
