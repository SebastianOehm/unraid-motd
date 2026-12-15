package datasources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SebastianOehm/unraid-motd/utils"
)

// zpoolTimeout bounds how long `zpool status` may run, so a hung pool cannot
// stall the whole MOTD.
const zpoolTimeout = 5 * time.Second

// zpoolDateLayout is the date format of the scan line under LC_ALL=C, after
// the fields were joined with single spaces.
const zpoolDateLayout = "Mon Jan 2 15:04:05 2006"

// zfsUnknownState is shown when `zpool status` prints no state for a pool
const zfsUnknownState = "unknown"

// errNoPools is used when `zpool status` reports no imported pool.
var errNoPools = errors.New("no ZFS pools imported")

// zpoolFieldKeys are the field names of `zpool status`. Lines that start with
// one of them open a field, all other lines continue the current one.
var zpoolFieldKeys = map[string]bool{
	"pool": true, "id": true, "state": true, "status": true, "action": true, "see": true,
	"scan": true, "scrub": true, "remove": true, "checkpoint": true, "expand": true,
	"raidz expand": true, "config": true, "errors": true,
}

var (
	zfsScrubDoneRe  = regexp.MustCompile(`^scrub repaired (\S+) in (\S+) with (\d+) errors on (.+)$`)
	zfsResilverRe   = regexp.MustCompile(`^resilvered (\S+) in (\S+) with (\d+) errors on (.+)$`)
	zfsPercentRe    = regexp.MustCompile(`([\d.]+)% done`)
	zfsToGoRe       = regexp.MustCompile(`, (\S+) to go`)
	zfsLeadingSpace = regexp.MustCompile(`^[ ]{0,7}\S`)
)

// zfsLevel is the severity of a pool reading, ordered from best to worst.
type zfsLevel int

const (
	zfsOK zfsLevel = iota
	zfsWarning
	zfsCritical
)

// zfsDevice is one line of the config section of `zpool status`.
type zfsDevice struct {
	name  string
	state string
	read  string
	write string
	cksum string
}

// zfsPool holds the fields of one pool in `zpool status`.
type zfsPool struct {
	name    string
	state   string
	scan    string
	errors  string
	devices []zfsDevice
}

// zfsRow is one line of the ZFS table.
type zfsRow struct {
	pool  string
	text  string
	level zfsLevel
}

// ConfZFS extends ConfBase with ZFS pool settings
type ConfZFS struct {
	ConfBase `yaml:",inline"`
	// Days after the last completed scrub at which a warning is shown, 0 disables the check
	ScrubWarnDays int `yaml:"scrub_warn_days"`
}

// Init sets default values
func (c *ConfZFS) Init() {
	c.ConfBase.Init()
	c.ScrubWarnDays = 35
}

// GetZFS reports the health of all imported ZFS pools, as read with `zpool status`.
func GetZFS(channel chan<- SourceReturn, conf *Conf) {
	sourceConf := conf.ZFS
	sourceConf.Load(conf)

	returnData := NewSourceReturn(conf.debug)
	defer func() {
		channel <- returnData.Return()
	}()

	path, err := exec.LookPath("zpool")
	if err != nil {
		returnData.Error = &ModuleNotAvailable{"zfs", err}

		return
	}

	pools, err := getZpoolStatus(path)
	if err != nil {
		returnData.Content, returnData.Error = unavailable(sourceConf, "ZFS Pools", "zfs", err)

		return
	}

	if len(pools) == 0 {
		// Like a missing zpool: nothing to report, so the module is skipped
		returnData.Error = &ModuleNotAvailable{"zfs", errNoPools}

		return
	}

	returnData.Content = formatZFS(pools, &sourceConf, time.Now())
}

// getZpoolStatus runs `zpool status` and parses the result
func getZpoolStatus(zpoolPath string) ([]zfsPool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), zpoolTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, zpoolPath, "status") // #nosec G204
	cmd.WaitDelay = time.Second
	cmd.Env = append(os.Environ(), "LC_ALL=C")

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("zpool status: %w", err)
	}

	return parseZpoolStatus(string(out)), nil
}

// zpoolField splits a field line such as "  scan: none requested" into key
// and value. Device lines in the config section are indented by a tab or
// eight spaces and never count as a field.
func zpoolField(line string) (string, string, bool) {
	if !zfsLeadingSpace.MatchString(line) {
		return "", "", false
	}

	key, value, found := strings.Cut(line, ":")
	key = strings.TrimSpace(key)

	if !found || !zpoolFieldKeys[key] {
		return "", "", false
	}

	return key, strings.TrimSpace(value), true
}

// parseZpoolStatus parses the output of `zpool status` into one entry per pool.
// The status and action texts (for example the hint to run `zpool upgrade`)
// are not kept: problems they describe also show in the state, the device
// counters or the errors line.
func parseZpoolStatus(out string) []zfsPool {
	var pools []zfsPool

	var pool *zfsPool

	field := ""

	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}

		if key, value, ok := zpoolField(line); ok {
			if key == "pool" {
				pools = append(pools, zfsPool{name: value})
				pool = &pools[len(pools)-1]
			}

			field = key

			if pool != nil {
				pool.setField(key, value)
			}

			continue
		}

		if pool == nil {
			continue
		}

		switch field {
		case "scan":
			pool.scan = strings.TrimSpace(pool.scan + " " + strings.TrimSpace(line))
		case "errors":
			pool.errors = strings.TrimSpace(pool.errors + " " + strings.TrimSpace(line))
		case "config":
			if device, ok := parseZpoolDevice(line); ok {
				pool.devices = append(pool.devices, device)
			}
		}
	}

	for i := range pools {
		pools[i].scan = strings.Join(strings.Fields(pools[i].scan), " ")
	}

	return pools
}

// setField stores the value of a field line in the pool
func (p *zfsPool) setField(key string, value string) {
	switch key {
	case "state":
		p.state = value
	case "scan":
		p.scan = value
	case "errors":
		p.errors = value
	}
}

// zfsStateRe matches a device state such as ONLINE, UNAVAIL or INUSE
var zfsStateRe = regexp.MustCompile(`^[A-Z]+$`)

// parseZpoolDevice parses a device line of the config section, recognized by
// its state in the second column. The header line and vdev class lines
// ("logs", "cache", "spares") are kept out. Spares often have text instead of
// counters ("sdc  INUSE  currently in use", "sdd  UNAVAIL  cannot open") or
// nothing at all ("sdd  AVAIL"): such a line is a device without counters.
func parseZpoolDevice(line string) (zfsDevice, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 || fields[0] == "NAME" || !zfsStateRe.MatchString(fields[1]) {
		return zfsDevice{}, false
	}

	device := zfsDevice{name: fields[0], state: fields[1]}
	if len(fields) >= 5 && isCount(fields[2]) && isCount(fields[3]) && isCount(fields[4]) {
		device.read, device.write, device.cksum = fields[2], fields[3], fields[4]
	}

	return device, true
}

// zfsStateLevel classifies a pool or device state
func zfsStateLevel(state string) zfsLevel {
	switch state {
	case "ONLINE", "AVAIL", "INUSE":
		return zfsOK
	case "FAULTED", "UNAVAIL", "SUSPENDED":
		return zfsCritical
	default:
		return zfsWarning
	}
}

// parseCount parses a counter such as "0", "0B" or "1.2K"
func parseCount(count string) (float64, bool) {
	number, err := strconv.ParseFloat(strings.TrimRight(count, "BKMGTPE"), 64)

	return number, err == nil
}

// isCount reports whether a column of a device line is a counter
func isCount(count string) bool {
	_, ok := parseCount(count)

	return ok
}

// isZeroCount reports whether a counter such as "0", "0B" or "1.2K" is zero
func isZeroCount(count string) bool {
	number, ok := parseCount(count)

	return ok && number == 0
}

// parseZpoolDate parses a date of the scan line, ignoring extra spacing
func parseZpoolDate(text string) (time.Time, bool) {
	fields := strings.Fields(text)
	if len(fields) < 5 {
		return time.Time{}, false
	}

	date, err := time.ParseInLocation(zpoolDateLayout, strings.Join(fields[:5], " "), time.Local)

	return date, err == nil
}

// calendarDaysSince counts the calendar days from date to now in now's time
// zone, so a scrub on Dec 12 is "3 days ago" on Dec 15 at any time of day
func calendarDaysSince(date time.Time, now time.Time) int {
	date = date.In(now.Location())
	from := time.Date(date.Year(), date.Month(), date.Day(), 12, 0, 0, 0, now.Location())
	to := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location())

	// Noon to noon, rounded, so a DST change never shifts the count
	return int(to.Sub(from).Round(24*time.Hour) / (24 * time.Hour))
}

// formatScrubDate renders a date as "2026-12-01 (11 days ago)"
func formatScrubDate(date time.Time, now time.Time) string {
	days := calendarDaysSince(date, now)

	switch {
	case days <= 0:
		return date.Format("2006-01-02") + " (today)"
	case days == 1:
		return date.Format("2006-01-02") + " (1 day ago)"
	default:
		return fmt.Sprintf("%s (%d days ago)", date.Format("2006-01-02"), days)
	}
}

// zfsProgress renders the progress of a running scan, for example "42.1% done, 00:10:00 to go"
func zfsProgress(scan string) string {
	parts := []string{}

	if match := zfsPercentRe.FindStringSubmatch(scan); match != nil {
		parts = append(parts, match[1]+"% done")
	}

	if match := zfsToGoRe.FindStringSubmatch(scan); match != nil {
		parts = append(parts, match[1]+" to go")
	}

	if len(parts) == 0 {
		return ""
	}

	return ", " + strings.Join(parts, ", ")
}

// zfsLine is the text and level of one row, before the pool name is added
type zfsLine struct {
	text  string
	level zfsLevel
}

// zfsScanLines classifies the scan line: the age and result of the last
// scrub, or the progress of a running scrub or resilver
func zfsScanLines(scan string, conf *ConfZFS, now time.Time) []zfsLine {
	if match := zfsScrubDoneRe.FindStringSubmatch(scan); match != nil {
		return zfsScrubDone(match[1], match[3], match[4], conf, now)
	}

	switch {
	case scan == "" || scan == "none requested":
		return []zfsLine{{"Scrub: never", zfsWarning}}
	case strings.HasPrefix(scan, "scrub in progress"):
		return []zfsLine{{"Scrub: running" + zfsProgress(scan), zfsOK}}
	case strings.HasPrefix(scan, "resilver in progress"):
		return []zfsLine{{"Resilver: running" + zfsProgress(scan), zfsWarning}}
	case strings.HasPrefix(scan, "scrub canceled on "):
		return []zfsLine{{"Scrub: canceled" + zfsDateSuffix(strings.TrimPrefix(scan, "scrub canceled on "), now), zfsWarning}}
	case strings.HasPrefix(scan, "scrub paused since "):
		return []zfsLine{{"Scrub: paused since" + zfsDateSuffix(strings.TrimPrefix(scan, "scrub paused since "), now), zfsWarning}}
	}

	if match := zfsResilverRe.FindStringSubmatch(scan); match != nil {
		return []zfsLine{{"Scrub: none since resilver" + zfsDateSuffix(match[4], now), zfsWarning}}
	}

	return []zfsLine{{"Scan: " + scan, zfsWarning}}
}

// zfsDateSuffix renders " <date>" when the date can be parsed
func zfsDateSuffix(text string, now time.Time) string {
	date, ok := parseZpoolDate(text)
	if !ok {
		return ""
	}

	return " " + formatScrubDate(date, now)
}

// zfsScrubDone classifies a completed scrub by its age and, on a second line
// shown only when the scrub found something, its result
func zfsScrubDone(repaired string, errorCount string, dateText string, conf *ConfZFS, now time.Time) []zfsLine {
	age := zfsLine{"Scrub: " + strings.TrimSpace(dateText), zfsOK}

	if date, ok := parseZpoolDate(dateText); ok {
		age.text = "Scrub: " + formatScrubDate(date, now)

		if conf.ScrubWarnDays > 0 && calendarDaysSince(date, now) > conf.ScrubWarnDays {
			age.level = zfsWarning
		}
	}

	result := zfsLine{level: zfsOK}
	found := []string{}

	if !isZeroCount(repaired) {
		found = append(found, "repaired "+repaired)
		result.level = zfsWarning
	}

	if errorCount != "0" {
		found = append(found, errorCount+" errors")
		result.level = zfsCritical
	}

	if len(found) == 0 {
		return []zfsLine{age}
	}

	result.text = "Scrub found: " + strings.Join(found, ", ")

	return []zfsLine{age, result}
}

// zfsDeviceRow returns a row for a device with a bad state or error counters.
// Only the counters that are not zero are listed.
func zfsDeviceRow(device zfsDevice) (string, zfsLevel, bool) {
	level := zfsStateLevel(device.state)
	counters := []string{}

	for _, counter := range []struct{ name, value string }{
		{"read", device.read}, {"write", device.write}, {"cksum", device.cksum},
	} {
		if counter.value != "" && !isZeroCount(counter.value) {
			counters = append(counters, counter.value+" "+counter.name)
		}
	}

	text := device.name + ": " + device.state

	if len(counters) > 0 {
		level = max(level, zfsWarning)
		text += ", errors: " + strings.Join(counters, ", ")
	}

	return text, level, level != zfsOK
}

// zfsRows builds the table rows of one pool
func zfsRows(pool zfsPool, conf *ConfZFS, now time.Time) []zfsRow {
	state := pool.state
	if state == "" {
		state = zfsUnknownState
	}

	rows := []zfsRow{{pool.name, "State: " + state, zfsStateLevel(pool.state)}}

	for _, line := range zfsScanLines(pool.scan, conf, now) {
		rows = append(rows, zfsRow{pool.name, line.text, line.level})
	}

	if pool.errors == "" || pool.errors == "No known data errors" {
		rows = append(rows, zfsRow{pool.name, "Data errors: none", zfsOK})
	} else {
		// "2 data errors, use '-v' for a list": the hint does not fit the table
		summary, _, _ := strings.Cut(pool.errors, ",")
		rows = append(rows, zfsRow{pool.name, "Data errors: " + summary, zfsCritical})
	}

	for _, device := range pool.devices {
		// The first device line is the pool itself, its state is already shown
		if device.name == pool.name && device.state == pool.state && isZeroCount(device.read) &&
			isZeroCount(device.write) && isZeroCount(device.cksum) {
			continue
		}

		if text, level, show := zfsDeviceRow(device); show {
			rows = append(rows, zfsRow{pool.name, text, level})
		}
	}

	return rows
}

// colorZFS colors text according to its level
func colorZFS(level zfsLevel, text string) string {
	switch level {
	case zfsCritical:
		return utils.Err(text)
	case zfsWarning:
		return utils.Warn(text)
	case zfsOK:
		return utils.Good(text)
	default:
		return utils.Good(text)
	}
}

// formatZFS renders the pool table. The title reflects the worst row.
func formatZFS(pools []zfsPool, conf *ConfZFS, now time.Time) string {
	outputTable := GetTableWriter(conf)
	worst := zfsOK

	for _, pool := range pools {
		for _, row := range zfsRows(pool, conf, now) {
			worst = max(worst, row.level)

			if *conf.WarnOnly && row.level == zfsOK {
				continue
			}

			outputTable.AppendRow([]interface{}{row.pool, colorZFS(row.level, row.text)})
		}
	}

	title := "ZFS Pools: " + colorZFS(worst, [...]string{"OK", "Warning", "Critical"}[worst])

	return RenderTable(outputTable, title)
}
