package datasources

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
)

// zpoolTower is real `zpool status` output of a single-disk pool that was never scrubbed
const zpoolTower = `  pool: cache
 state: ONLINE
status: Some supported and requested features are not enabled on the pool.
        The pool can still be used, but some features are unavailable.
action: Enable all features using 'zpool upgrade'. Once this is done,
        the pool may no longer be accessible by software that does not support
        the features. See zpool-features(7) for details.
config:

        NAME         STATE     READ WRITE CKSUM
        cache        ONLINE       0     0     0
          nvme0n1p1  ONLINE       0     0     0

errors: No known data errors
`

const zpoolScrubbed = `  pool: cache
 state: ONLINE
  scan: scrub repaired 0B in 00:02:11 with 0 errors on Sun Dec  1 00:24:06 2026
config:

	NAME         STATE     READ WRITE CKSUM
	cache        ONLINE       0     0     0
	  nvme0n1p1  ONLINE       0     0     0

errors: No known data errors
`

// zpoolTowerScrubbed is the real Tower output after its first scrub
const zpoolTowerScrubbed = `  pool: cache
 state: ONLINE
status: Some supported and requested features are not enabled on the pool.
        The pool can still be used, but some features are unavailable.
action: Enable all features using 'zpool upgrade'. Once this is done,
        the pool may no longer be accessible by software that does not support
        the features. See zpool-features(7) for details.
  scan: scrub repaired 0B in 00:14:26 with 0 errors on Sat Dec 12 15:30:24 2026
config:

        NAME         STATE     READ WRITE CKSUM
        cache        ONLINE       0     0     0
          nvme0n1p1  ONLINE       0     0     0

errors: No known data errors
`

const zpoolScrubRunning = `  pool: tank
 state: ONLINE
  scan: scrub in progress since Thu Dec 10 22:00:01 2026
	1.20T / 3.50T scanned at 512M/s, 900G / 3.50T issued at 400M/s
	0B repaired, 25.11% done, 01:52:03 to go
config:

	NAME        STATE     READ WRITE CKSUM
	tank        ONLINE       0     0     0
	  mirror-0  ONLINE       0     0     0
	    sda     ONLINE       0     0     0
	    sdb     ONLINE       0     0     0

errors: No known data errors
`

const zpoolScrubErrors = `  pool: tank
 state: ONLINE
status: One or more devices has experienced an error resulting in data
	corruption.  Applications may be affected.
action: Restore the file in question if possible.
   see: https://openzfs.github.io/openzfs-docs/msg/ZFS-8000-8A
  scan: scrub repaired 128K in 01:10:00 with 2 errors on Sat Dec  5 03:00:00 2026
config:

	NAME        STATE     READ WRITE CKSUM
	tank        ONLINE       0     0     0
	  sda       ONLINE       0     0     4

errors: 2 data errors, use '-v' for a list
`

const zpoolDegradedAndCache = `  pool: tank
 state: DEGRADED
status: One or more devices could not be used because the label is missing or
	invalid.
action: Replace the device using 'zpool replace'.
  scan: resilver in progress since Fri Dec 11 08:00:00 2026
	10G / 1T scanned, 5G / 1T issued, 0B resilvered, 3.20% done, 05:00:00 to go
config:

	NAME        STATE     READ WRITE CKSUM
	tank        DEGRADED     0     0     0
	  mirror-0  DEGRADED     0     0     0
	    sda     ONLINE       0     0     0
	    sdb     UNAVAIL      0     0     0  was /dev/sdb1
	cache
	  nvme1n1   ONLINE       0     0     0
	spares
	  sdc       INUSE     currently in use
	  sdd       AVAIL
	  sde       UNAVAIL   cannot open

errors: No known data errors

  pool: cache
 state: ONLINE
  scan: scrub repaired 0B in 00:00:10 with 0 errors on Wed Nov  4 01:00:00 2026
config:

	NAME        STATE     READ WRITE CKSUM
	cache       ONLINE       0     0     0
	  nvme0n1   ONLINE       0     0     0

errors: No known data errors
`

// zfsTestPool is the pool name of the Tower output
const zfsTestPool = "cache"

// zfsTestNow is a fixed "now" for the scrub age checks
var zfsTestNow = time.Date(2026, 12, 12, 12, 0, 0, 0, time.Local)

func newZFSConf(warnOnly bool) *ConfZFS {
	var conf Conf
	conf.Init()

	sourceConf := conf.ZFS
	sourceConf.Load(&conf)
	*sourceConf.WarnOnly = warnOnly

	return &sourceConf
}

func TestParseZpoolStatusTower(t *testing.T) {
	pools := parseZpoolStatus(zpoolTower)
	if len(pools) != 1 {
		t.Fatalf("got %d pools, want 1", len(pools))
	}

	pool := pools[0]
	if pool.name != zfsTestPool || pool.state != "ONLINE" || pool.scan != "" || pool.errors != "No known data errors" {
		t.Errorf("pool = %#v", pool)
	}

	want := []zfsDevice{
		{zfsTestPool, "ONLINE", "0", "0", "0"},
		{"nvme0n1p1", "ONLINE", "0", "0", "0"},
	}
	if len(pool.devices) != len(want) {
		t.Fatalf("devices = %#v, want %#v", pool.devices, want)
	}

	for i := range want {
		if pool.devices[i] != want[i] {
			t.Errorf("device %d = %#v, want %#v", i, pool.devices[i], want[i])
		}
	}
}

func TestParseZpoolStatusMultiline(t *testing.T) {
	pools := parseZpoolStatus(zpoolScrubRunning)
	if len(pools) != 1 {
		t.Fatalf("got %d pools, want 1", len(pools))
	}

	want := "scrub in progress since Thu Dec 10 22:00:01 2026 1.20T / 3.50T scanned at 512M/s, " +
		"900G / 3.50T issued at 400M/s 0B repaired, 25.11% done, 01:52:03 to go"
	if pools[0].scan != want {
		t.Errorf("scan = %q, want %q", pools[0].scan, want)
	}

	if len(pools[0].devices) != 4 {
		t.Errorf("devices = %#v, want 4", pools[0].devices)
	}
}

func TestParseZpoolStatusMultilineErrors(t *testing.T) {
	in := "  pool: tank\n state: ONLINE\nconfig:\n\n\tNAME  STATE  READ WRITE CKSUM\n\ttank  ONLINE    0     0     0\n\n" +
		"errors: Permanent errors have been detected\n        in the following files:\n"

	pools := parseZpoolStatus(in)
	if len(pools) != 1 {
		t.Fatalf("got %d pools, want 1", len(pools))
	}

	if want := "Permanent errors have been detected in the following files:"; pools[0].errors != want {
		t.Errorf("errors = %q, want %q", pools[0].errors, want)
	}
}

func TestParseZpoolStatusMultiplePools(t *testing.T) {
	pools := parseZpoolStatus(strings.ReplaceAll(zpoolDegradedAndCache, "\n", "\r\n"))
	if len(pools) != 2 {
		t.Fatalf("got %d pools, want 2", len(pools))
	}

	if pools[0].name != "tank" || pools[0].state != "DEGRADED" || pools[1].name != zfsTestPool {
		t.Errorf("pools = %#v", pools)
	}

	// The "cache" vdev class line has no counters and is no device
	for _, device := range pools[0].devices {
		if device.name == zfsTestPool {
			t.Errorf("vdev class line parsed as device: %#v", device)
		}
	}

	if len(pools[0].devices) != 8 {
		t.Errorf("devices = %#v, want 8", pools[0].devices)
	}

	// A spare in use has text instead of counters
	if spare := pools[0].devices[5]; spare.name != "sdc" || spare.state != "INUSE" || spare.read != "" {
		t.Errorf("spare = %#v, want sdc INUSE without counters", spare)
	}
}

func TestParseZpoolDevice(t *testing.T) {
	tests := map[string]zfsDevice{
		"sdx  UNKNOWN  0  0  1":                {name: "sdx", state: "UNKNOWN", read: "0", write: "0", cksum: "1"},
		"sdb  UNAVAIL  0  0  0  was /dev/sdb1": {name: "sdb", state: "UNAVAIL", read: "0", write: "0", cksum: "0"},
		"sdc  INUSE  currently in use":         {name: "sdc", state: "INUSE"},
		"sdd  AVAIL":                           {name: "sdd", state: "AVAIL"},
	}

	for line, want := range tests {
		if got, ok := parseZpoolDevice(line); !ok || got != want {
			t.Errorf("parseZpoolDevice(%q) = %#v, %v, want %#v", line, got, ok, want)
		}
	}

	for _, line := range []string{"NAME  STATE  READ WRITE CKSUM", "spares", "logs", ""} {
		if got, ok := parseZpoolDevice(line); ok {
			t.Errorf("parseZpoolDevice(%q) = %#v, want no device", line, got)
		}
	}
}

func TestParseZpoolStatusEmpty(t *testing.T) {
	for _, in := range []string{"", "no pools available\n"} {
		if pools := parseZpoolStatus(in); len(pools) != 0 {
			t.Errorf("parseZpoolStatus(%q) = %#v, want none", in, pools)
		}
	}
}

// zfsScanCases are scan lines with their joined row texts and worst level
var zfsScanCases = []struct {
	scan      string
	wantText  string
	wantLevel zfsLevel
}{
	{"", "Scrub: never", zfsWarning},
	{"none requested", "Scrub: never", zfsWarning},
	{
		"scrub repaired 0B in 00:02:11 with 0 errors on Sun Dec 1 00:24:06 2026",
		"Scrub: 2026-12-01 (11 days ago)", zfsOK,
	},
	{
		"scrub repaired 0B in 00:00:10 with 0 errors on Wed Nov 4 01:00:00 2026",
		"Scrub: 2026-11-04 (38 days ago)", zfsWarning,
	},
	{
		"scrub repaired 128K in 01:10:00 with 0 errors on Sat Dec 5 03:00:00 2026",
		"Scrub: 2026-12-05 (7 days ago) | Scrub found: repaired 128K", zfsWarning,
	},
	{
		"scrub repaired 128K in 01:10:00 with 2 errors on Sat Dec 5 03:00:00 2026",
		"Scrub: 2026-12-05 (7 days ago) | Scrub found: repaired 128K, 2 errors", zfsCritical,
	},
	{
		"scrub in progress since Thu Dec 10 22:00:01 2026 0B repaired, 25.11% done, 01:52:03 to go",
		"Scrub: running, 25.11% done, 01:52:03 to go", zfsOK,
	},
	{
		"scrub in progress since Thu Dec 10 22:00:01 2026 0B repaired, 0.00% done, no estimated completion time",
		"Scrub: running, 0.00% done", zfsOK,
	},
	{
		"resilver in progress since Fri Dec 11 08:00:00 2026 0B resilvered, 3.20% done, 05:00:00 to go",
		"Resilver: running, 3.20% done, 05:00:00 to go", zfsWarning,
	},
	{"scrub canceled on Fri Dec 11 08:00:00 2026", "Scrub: canceled 2026-12-11 (1 day ago)", zfsWarning},
	{"scrub paused since Fri Dec 11 08:00:00 2026", "Scrub: paused since 2026-12-11 (1 day ago)", zfsWarning},
	{
		"resilvered 1.2G in 00:01:00 with 0 errors on Fri Dec 11 08:00:00 2026",
		"Scrub: none since resilver 2026-12-11 (1 day ago)", zfsWarning,
	},
	{"something new", "Scan: something new", zfsWarning},
}

func TestZFSScanLines(t *testing.T) {
	conf := newZFSConf(false)

	for _, testCase := range zfsScanCases {
		t.Run(testCase.scan, func(t *testing.T) {
			texts := []string{}
			level := zfsOK

			for _, line := range zfsScanLines(testCase.scan, conf, zfsTestNow) {
				texts = append(texts, line.text)
				level = max(level, line.level)
			}

			text := strings.Join(texts, " | ")
			if text != testCase.wantText || level != testCase.wantLevel {
				t.Errorf("zfsScanLines() = (%q, %d), want (%q, %d)", text, level, testCase.wantText, testCase.wantLevel)
			}
		})
	}
}

func TestZFSScrubWarnDaysDisabled(t *testing.T) {
	conf := newZFSConf(false)
	conf.ScrubWarnDays = 0

	lines := zfsScanLines("scrub repaired 0B in 00:00:10 with 0 errors on Wed Nov 4 01:00:00 2025", conf, zfsTestNow)
	if len(lines) != 1 || lines[0].level != zfsOK {
		t.Errorf("lines = %#v, want one OK line with scrub_warn_days 0", lines)
	}
}

func TestZFSTowerScrubbed(t *testing.T) {
	useNoColors(t)

	now := time.Date(2026, 12, 15, 11, 42, 0, 0, time.Local)
	out := formatZFS(parseZpoolStatus(zpoolTowerScrubbed), newZFSConf(false), now)

	for _, want := range []string{"ZFS Pools: OK", "State: ONLINE", "Scrub: 2026-12-12 (3 days ago)", "Data errors: none"} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}

	if strings.Contains(out, "Scrub found") || strings.Contains(out, "upgrade") {
		t.Errorf("output has a scrub result or upgrade note:\n%s", out)
	}
}

func TestCalendarDaysSince(t *testing.T) {
	dayAt := func(month time.Month, day int, hour int, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, time.Local)
	}

	tests := []struct {
		date time.Time
		now  time.Time
		want int
	}{
		{dayAt(12, 12, 15, 30), dayAt(12, 15, 11, 42), 3},
		{dayAt(12, 11, 23, 0), dayAt(12, 12, 8, 0), 1},
		{dayAt(12, 12, 0, 1), dayAt(12, 12, 23, 59), 0},
		{dayAt(3, 1, 12, 0), dayAt(4, 5, 12, 0), 35},
		{dayAt(10, 20, 12, 0), dayAt(11, 24, 12, 0), 35},
	}

	for _, tt := range tests {
		if got := calendarDaysSince(tt.date, tt.now); got != tt.want {
			t.Errorf("calendarDaysSince(%v, %v) = %d, want %d", tt.date, tt.now, got, tt.want)
		}
	}
}

func TestZFSScrubWarnBoundary(t *testing.T) {
	conf := newZFSConf(false)
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.Local)

	for date, want := range map[string]zfsLevel{"Sat Nov  7 23:00:00 2026": zfsOK, "Fri Nov  6 23:00:00 2026": zfsWarning} {
		lines := zfsScrubDone("0B", "0", date, conf, now)
		if len(lines) == 0 || lines[0].level != want {
			t.Errorf("scrub on %s: lines = %#v, want level %d", date, lines, want)
		}
	}
}

func TestZFSStateLevel(t *testing.T) {
	tests := map[string]zfsLevel{
		"ONLINE": zfsOK, "DEGRADED": zfsWarning, "OFFLINE": zfsWarning, "REMOVED": zfsWarning,
		"FAULTED": zfsCritical, "UNAVAIL": zfsCritical, "SUSPENDED": zfsCritical, "": zfsWarning,
	}

	for state, want := range tests {
		if got := zfsStateLevel(state); got != want {
			t.Errorf("zfsStateLevel(%q) = %d, want %d", state, got, want)
		}
	}
}

func TestIsZeroCount(t *testing.T) {
	tests := map[string]bool{"0": true, "0B": true, "0.00": true, "3": false, "1.2K": false, "128K": false, "x": false}

	for count, want := range tests {
		if got := isZeroCount(count); got != want {
			t.Errorf("isZeroCount(%q) = %v, want %v", count, got, want)
		}
	}
}

// formatZFSCases are zpool outputs with texts the table must or must not contain
var formatZFSCases = []struct {
	name     string
	in       string
	warnOnly bool
	want     []string
	notWant  []string
}{
	{
		name: "tower never scrubbed", in: zpoolTower, warnOnly: true,
		want:    []string{"ZFS Pools: Warning", "cache", "Scrub: never"},
		notWant: []string{"State", "Data errors", "upgrade", "features"},
	},
	{
		name: "tower all rows", in: zpoolTower, warnOnly: false,
		want:    []string{"ZFS Pools: Warning", "State: ONLINE", "Scrub: never", "Data errors: none"},
		notWant: []string{"nvme0n1p1"},
	},
	{
		name: "healthy warnings only", in: zpoolScrubbed, warnOnly: true,
		want:    []string{"ZFS Pools: OK"},
		notWant: []string{"cache", "Scrub"},
	},
	{
		name: "healthy all rows", in: zpoolScrubbed, warnOnly: false,
		want: []string{"ZFS Pools: OK", "State: ONLINE", "Scrub: 2026-12-01 (11 days ago)", "Data errors: none"},
	},
	{
		name: "scrub running", in: zpoolScrubRunning, warnOnly: false,
		want: []string{"ZFS Pools: OK", "Scrub: running, 25.11% done, 01:52:03 to go"},
	},
	{
		name: "scrub errors", in: zpoolScrubErrors, warnOnly: true,
		want: []string{
			"ZFS Pools: Critical", "Scrub found: repaired 128K, 2 errors", "Data errors: 2 data errors",
			"sda: ONLINE, errors: 4 cksum",
		},
		notWant: []string{"State", "use '-v'"},
	},
	{
		name: "degraded and second pool", in: zpoolDegradedAndCache, warnOnly: true,
		want: []string{
			"ZFS Pools: Critical", "State: DEGRADED", "Resilver: running, 3.20% done",
			"mirror-0: DEGRADED", "sdb: UNAVAIL", "2026-11-04 (38 days ago)", "sde: UNAVAIL",
		},
		notWant: []string{"sda:", "nvme1n1", "nvme0n1", "sdc", "sdd", "currently", "cannot"},
	},
}

func TestFormatZFS(t *testing.T) {
	useNoColors(t)

	for _, testCase := range formatZFSCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := formatZFS(parseZpoolStatus(testCase.in), newZFSConf(testCase.warnOnly), zfsTestNow)

			for _, want := range testCase.want {
				if !strings.Contains(got, want) {
					t.Errorf("formatZFS() missing %q in:\n%s", want, got)
				}
			}

			for _, notWant := range testCase.notWant {
				if strings.Contains(got, notWant) {
					t.Errorf("formatZFS() unexpectedly contains %q in:\n%s", notWant, got)
				}
			}
		})
	}
}

func TestGetZFSFakeZpool(t *testing.T) {
	useNoColors(t)

	if runtime.GOOS == osWindows {
		t.Skip("fake shell scripts require a POSIX system")
	}

	t.Run("tower", func(t *testing.T) {
		installFakeBin(t, "zpool", "cat <<'EOF'\n"+zpoolTower+"EOF")

		ret := runModule(GetZFS, newTestConf())
		if ret.Error != nil {
			t.Fatalf("unexpected error: %v", ret.Error)
		}

		if !strings.Contains(ret.Content, "ZFS Pools: Warning") || !strings.Contains(ret.Content, "Scrub: never") {
			t.Errorf("content:\n%s", ret.Content)
		}
	})

	t.Run("no pools", func(t *testing.T) {
		installFakeBin(t, "zpool", "echo 'no pools available'")

		ret := runModule(GetZFS, newTestConf())

		var mna *ModuleNotAvailable
		if !errors.As(ret.Error, &mna) || !errors.Is(ret.Error, errNoPools) || ret.Content != "" {
			t.Errorf("got (%q, %v), want skipped module", ret.Content, ret.Error)
		}
	})

	t.Run("zpool fails", func(t *testing.T) {
		installFakeBin(t, "zpool", "echo 'failed to initialize ZFS library' >&2; exit 1")
		requireUnavailable(t, "zfs", "ZFS Pools", runModule(GetZFS, newTestConf()))
	})

	t.Run("zpool missing", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())

		ret := runModule(GetZFS, newTestConf())

		var mna *ModuleNotAvailable
		if !errors.As(ret.Error, &mna) || mna.Name != "zfs" || ret.Content != "" {
			t.Errorf("got (%q, %v), want skipped module", ret.Content, ret.Error)
		}
	})
}
