package datasources

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// disksTower is the real disks.ini of a server without parity, reduced to the fields in use
const disksTower = `["parity"]
name="parity"
device=""
id=""
transport=""
rotational=""
spundown="0"
status="DISK_NP"
temp="*"
numErrors="0"
type="Parity"
color="grey-off"
["cache"]
name="cache"
device="nvme0n1"
id="CT4000T710SSD8_1"
transport="nvme"
rotational="0"
spundown="0"
status="DISK_OK"
temp="32"
numErrors="0"
type="Cache"
color="green-on"
["flash"]
name="flash"
device="sdb"
id="Flash_Drive_FIT"
transport="usb"
rotational="1"
spundown="0"
status="DISK_OK"
temp="*"
numErrors="0"
type="Flash"
color="green-on"
`

const devsTower = `["dev1"]
name="dev1"
device="sdc"
id="SanDisk_SDSSDA120G_2"
transport="ata"
rotational="0"
spundown="0"
temp="37"
["dev2"]
name="dev2"
device="sda"
id="WDC_WD50NDZM-11BCXS1_3"
transport="ata"
rotational="1"
spundown="0"
temp="40"
`

const smartHeader = `smartctl 7.5 2025-04-30 r5714 [x86_64-linux-6.18.64-Unraid] (local build)
Copyright (C) 2002-25, Bruce Allen, Christian Franke, www.smartmontools.org

`

// smartNvme, smartSSD and smartHDD are real files of /var/local/emhttp/smart
const smartNvme = smartHeader + `=== START OF SMART DATA SECTION ===
SMART/Health Information (NVMe Log 0x02, NSID 0xffffffff)
Critical Warning:                   0x00
Temperature:                        32 Celsius
Available Spare:                    100%
Available Spare Threshold:          5%
Percentage Used:                    0%
Data Units Read:                    47,274,548 [24.2 TB]
Data Units Written:                 53,560,847 [27.4 TB]
Controller Busy Time:               361
Power On Hours:                     5,104
Media and Data Integrity Errors:    0
Error Information Log Entries:      0
Temperature Sensor 1:               32 Celsius

`

const smartSSD = smartHeader + `=== START OF READ SMART DATA SECTION ===
SMART Attributes Data Structure revision number: 1
Vendor Specific SMART Attributes with Thresholds:
ID# ATTRIBUTE_NAME          FLAG     VALUE WORST THRESH TYPE      UPDATED  WHEN_FAILED RAW_VALUE
  5 Retired_Block_Count     0x0032   100   100   000    Old_age   Always       -       0
165 Unknown_Attribute       0x0032   100   100   000    Old_age   Always       -       1928502969255
187 Reported_Uncorrect      0x0032   100   100   000    Old_age   Always       -       0
188 Command_Timeout         0x0032   100   100   000    Old_age   Always       -       0
194 Temperature_Celsius     0x0022   063   025   000    Old_age   Always       -       37 (Min/Max 0/75)
199 UDMA_CRC_Error_Count    0x0032   100   100   000    Old_age   Always       -       0
232 Available_Reservd_Space 0x0033   100   100   004    Pre-fail  Always       -       100

`

const smartHDD = smartHeader + `=== START OF READ SMART DATA SECTION ===
SMART Attributes Data Structure revision number: 16
Vendor Specific SMART Attributes with Thresholds:
ID# ATTRIBUTE_NAME          FLAG     VALUE WORST THRESH TYPE      UPDATED  WHEN_FAILED RAW_VALUE
  1 Raw_Read_Error_Rate     0x002f   100   253   051    Pre-fail  Always       -       0
  5 Reallocated_Sector_Ct   0x0033   200   200   140    Pre-fail  Always       -       0
193 Load_Cycle_Count        0x0032   200   200   000    Old_age   Always       -       259
197 Current_Pending_Sector  0x0032   200   200   000    Old_age   Always       -       0
199 UDMA_CRC_Error_Count    0x0032   200   200   000    Old_age   Always       -       0

`

const smartUnknownBridge = smartHeader + `/dev/sdb: Unknown USB bridge [0x04e8:0x6300 (0x1100)]
Please specify device type with the -d option.

Use smartctl -h to get a usage summary
`

const smartStandby = smartHeader + "Device is in STANDBY mode, exit(2)\n"

const nvmeIDCtrl = `NVME Identify Controller:
vid       : 0xc0a9
wctemp    : 356
cctemp    : 358
`

// diskFixture creates the files of the Tower server in a temporary directory.
// Files are overwritten with set.
type diskFixture struct {
	t     *testing.T
	files diskFiles
	conf  ConfDisks
}

func newDiskFixture(t *testing.T) *diskFixture {
	t.Helper()
	useNoColors(t)
	installFakeBin(t, "nvme", "exit 1")

	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	fixture := &diskFixture{t: t, files: diskFiles{
		disks: path("disks.ini"), devs: path("devs.ini"), smartDir: path("smart"), monitor: path("monitor.ini"),
		defaults: path("default.cfg"), settings: path("dynamix.cfg"), smartAll: path("smart-all.cfg"), smartOne: path("smart-one.cfg"),
	}}
	if err := os.Mkdir(fixture.files.smartDir, 0o750); err != nil {
		t.Fatal(err)
	}
	fixture.set(fixture.files.disks, disksTower)
	fixture.set(fixture.files.devs, devsTower)
	fixture.smart("cache", smartNvme)
	fixture.smart("dev1", smartSSD)
	fixture.smart("dev2", smartHDD)
	fixture.set(fixture.files.defaults, "[display]\nhot=\"45\"\nmax=\"55\"\nhotssd=\"60\"\nmaxssd=\"70\"\n")

	conf := newTestConf()
	fixture.conf = conf.Disks
	fixture.conf.Load(conf)
	fixture.conf.WarnOnly = new(bool)

	return fixture
}

func (f *diskFixture) set(path string, content string) {
	f.t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *diskFixture) smart(name string, content string) {
	f.t.Helper()
	f.set(filepath.Join(f.files.smartDir, name), content)
}

// rows returns the rows by disk name
func (f *diskFixture) rows() map[string]diskRow {
	f.t.Helper()
	list, err := readDisks(f.files, &f.conf)
	if err != nil {
		f.t.Fatal(err)
	}
	names := map[string]string{"nvme0n1": "cache", "sdc": "dev1", "sda": "dev2"}
	rows := map[string]diskRow{}
	for _, row := range list {
		_, device, _ := strings.Cut(row.label, "(")
		rows[names[strings.TrimSuffix(device, ")")]] = row
	}

	return rows
}

func (f *diskFixture) requireHealth(name string, want string, level int) {
	f.t.Helper()
	if row := f.rows()[name]; row.health != want || row.healthLevel != level {
		f.t.Errorf("%s health = %q level %d, want %q level %d", name, row.health, row.healthLevel, want, level)
	}
}

func (f *diskFixture) requireTemp(name string, want string, level int) {
	f.t.Helper()
	if row := f.rows()[name]; row.temp != want || row.tempLevel != level {
		f.t.Errorf("%s temp = %q level %d, want %q level %d", name, row.temp, row.tempLevel, want, level)
	}
}

// editDisks replaces text in both disk lists, which must contain it
func (f *diskFixture) editDisks(old string, replacement string) {
	f.t.Helper()
	if !strings.Contains(disksTower+devsTower, old) {
		f.t.Fatalf("fixture has no %q", old)
	}
	f.set(f.files.disks, strings.Replace(disksTower, old, replacement, 1))
	f.set(f.files.devs, strings.Replace(devsTower, old, replacement, 1))
}

func TestDisksTower(t *testing.T) {
	fixture := newDiskFixture(t)

	list, err := readDisks(fixture.files, &fixture.conf)
	if err != nil {
		t.Fatal(err)
	}
	want := []diskRow{
		{"cache (nvme0n1)", "32°C", diskOK, "healthy, wear 0%", diskOK},
		{"SanDisk SDSSDA120G (sdc)", "37°C", diskOK, "healthy", diskOK},
		{"WDC WD50NDZM (sda)", "40°C", diskOK, "healthy", diskOK},
	}
	if len(list) != len(want) {
		t.Fatalf("rows = %+v", list)
	}
	for i := range want {
		if list[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, list[i], want[i])
		}
	}
}

func TestDiskModel(t *testing.T) {
	tests := map[string]string{
		"WDC_WD50NDZM-11BCXS1_WD-WX123":  "WDC WD50NDZM",
		"ST8000VN004-2M2101_WKD123":      "ST8000VN004",
		"SanDisk_SDSSDA120G_1640":        "SanDisk SDSSDA120G",
		"Samsung_SSD_870_EVO_1TB_S5Y123": "Samsung SSD 870 EVO 1TB",
		"KINGSTON_SA400S37-240G_50026":   "KINGSTON SA400S37-240G",
		"SERIALONLY":                     "",
		"_123":                           "",
		"":                               "",
	}
	for id, want := range tests {
		if got := diskModel(id); got != want {
			t.Errorf("diskModel(%q) = %q, want %q", id, got, want)
		}
	}

	dev := diskFields{"name": "dev1", "device": "sdc", diskModelKey: diskModel("SERIALONLY")}
	if got := dev.label(); got != "dev1 (sdc)" {
		t.Errorf("label without a model = %q", got)
	}
}

func TestDisksTemperature(t *testing.T) {
	const hdd, ssd, nvme = "dev2", "dev1", "cache"
	nvmeLimits := func(f *diskFixture) {
		installFakeBin(f.t, "nvme", "cat <<'END'\n"+nvmeIDCtrl+"END")
	}
	oldTemp := map[string]string{hdd: `temp="40"`, ssd: `temp="37"`, nvme: `temp="32"`}

	tests := []struct {
		name  string
		disk  string
		temp  string
		setup func(*diskFixture)
		shown string
		level int
	}{
		{"hdd at the limit", hdd, "45", nil, "45°C", diskOK},
		{"hdd above the limit", hdd, "46", nil, "46°C", diskWarning},
		{"hdd at the critical limit", hdd, "55", nil, "55°C", diskWarning},
		{"hdd above the critical limit", hdd, "56", nil, "56°C", diskCritical},
		{"ssd at the limit", ssd, "60", nil, "60°C", diskOK},
		{"ssd above the limit", ssd, "61", nil, "61°C", diskWarning},
		{"ssd above the critical limit", ssd, "71", nil, "71°C", diskCritical},
		{"implausible", hdd, "121", nil, "121°C", diskOK},
		{"no reading", hdd, "*", nil, diskUnknown, diskOK},
		{"nvme falls back to the ssd limit", nvme, "61", nil, "61°C", diskWarning},
		{"nvme own limit", nvme, "83", nvmeLimits, "83°C", diskOK},
		{"nvme above its own limit", nvme, "84", nvmeLimits, "84°C", diskWarning},
		{"nvme above its own critical limit", nvme, "86", nvmeLimits, "86°C", diskCritical},
		{"user settings", hdd, "41", func(f *diskFixture) {
			f.set(f.files.settings, "[display]\nhot=\"40\"\n")
		}, "41°C", diskWarning},
		{"limit 0 disables", hdd, "54", func(f *diskFixture) {
			f.set(f.files.settings, "[display]\nhot=\"0\"\n")
		}, "54°C", diskOK},
		{"per disk", hdd, "51", func(f *diskFixture) {
			f.set(f.files.smartOne, "[WDC_WD50NDZM-11BCXS1_3]\nhotTemp=\"50\"\nmaxTemp=\"60\"\n")
		}, "51°C", diskWarning},
		{"per disk not set", hdd, "46", func(f *diskFixture) {
			f.set(f.files.smartOne, "[WDC_WD50NDZM-11BCXS1_3]\nhotTemp=\"-1\"\nmaxTemp=\"\"\n")
		}, "46°C", diskWarning},
		{"no settings files", hdd, "46", func(f *diskFixture) {
			f.files.defaults = f.files.settings
		}, "46°C", diskWarning},
		{"config warn is at or above", ssd, "50", func(f *diskFixture) { f.conf.Warn = 50 }, "50°C", diskWarning},
		{"config crit is at or above", ssd, "50", func(f *diskFixture) { f.conf.Crit = 50 }, "50°C", diskCritical},
		{"config wins over per disk", hdd, "50", func(f *diskFixture) {
			f.set(f.files.smartOne, "[WDC_WD50NDZM-11BCXS1_3]\nhotTemp=\"40\"\n")
			f.conf.Warn = 51
		}, "50°C", diskOK},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newDiskFixture(t)
			fixture.editDisks(oldTemp[test.disk], `temp="`+test.temp+`"`)
			if test.setup != nil {
				test.setup(fixture)
			}
			fixture.requireTemp(test.disk, test.shown, test.level)
		})
	}
}

// The drive is only asked for limits that are not set elsewhere
func TestDisksNvmeNotAskedWithoutNeed(t *testing.T) {
	fixture := newDiskFixture(t)
	marker := filepath.Join(t.TempDir(), "called")
	installFakeBin(t, "nvme", "echo x >> '"+marker+"'")

	fixture.conf.Warn, fixture.conf.Crit = 50, 60
	fixture.rows()
	fixture.conf.Warn, fixture.conf.Crit = 0, 0
	fixture.editDisks(`spundown="0"
status="DISK_OK"
temp="32"`, `spundown="1"
status="DISK_OK"
temp="*"`)
	fixture.rows()
	if _, err := os.Stat(marker); err == nil {
		t.Error("nvme was called")
	}

	fixture.set(fixture.files.disks, disksTower)
	fixture.rows()
	if _, err := os.Stat(marker); err != nil {
		t.Error("nvme was not called")
	}
}

func TestDisksAsleep(t *testing.T) {
	fixture := newDiskFixture(t)
	fixture.editDisks(`spundown="0"
temp="40"`, `spundown="1"
temp="*"`)

	// The last known SMART data still counts
	fixture.requireTemp("dev2", diskAsleep, diskOK)
	fixture.requireHealth("dev2", "healthy", diskOK)

	fixture.smart("dev2", smartStandby)
	fixture.requireHealth("dev2", diskUnknown, diskOK)

	fixture.editDisks(`color="green-on"`, `color="green-blink"`)
	fixture.requireTemp("cache", diskAsleep, diskOK)
}

func TestDisksSmartAttributes(t *testing.T) {
	const crcOK = "199 UDMA_CRC_Error_Count    0x0032   200   200   000    Old_age   Always       -       0"
	crcBad := strings.TrimSuffix(crcOK, "0") + "12"
	const readOK = "0x002f   100   253   051    Pre-fail  Always       -  "
	const readFailing = "0x002f   050   050   051    Pre-fail  Always   FAILING_NOW"
	const reallocated = "0x0033   200   200   140    Pre-fail  Always       -       "

	tests := []struct {
		name     string
		old, new string
		setup    func(*diskFixture)
		want     string
		level    int
	}{
		{"watched value", crcOK, crcBad, nil, "udma crc error count: 12", diskWarning},
		{"raw value with extra text", reallocated + "0", reallocated + "8 (0 1)", nil, "reallocated sector ct: 8", diskWarning},
		{"not watched", "       259", "       999", nil, "healthy", diskOK},
		{"failing now", readOK, readFailing, nil, "raw read error rate: failing now", diskWarning},
		{"acknowledged", crcOK, crcBad, func(f *diskFixture) {
			f.set(f.files.monitor, "[smart]\ndev2.199=\"12\"\ndev2.ack=\"true\"\n")
		}, "healthy, udma crc error count: 12 (acknowledged)", diskOK},
		{"other disk acknowledged", crcOK, crcBad, func(f *diskFixture) {
			f.set(f.files.monitor, "[smart]\ndev1.ack=\"true\"\n")
		}, "udma crc error count: 12", diskWarning},
		{"other attributes for all disks", crcOK, crcBad, func(f *diskFixture) {
			f.set(f.files.smartAll, "smEvents=\"5|193\"\n")
		}, "load cycle count: 259", diskWarning},
		{"per disk wins over all disks", crcOK, crcBad, func(f *diskFixture) {
			f.set(f.files.smartAll, "smEvents=\"5|193\"\n")
			f.set(f.files.smartOne, "[WDC_WD50NDZM-11BCXS1_3]\nsmEvents=\"5\"\n")
		}, "healthy", diskOK},
		{"by value ignores raw", crcOK, crcBad, func(f *diskFixture) {
			f.set(f.files.smartAll, "smSelect=\"1\"\n")
		}, "healthy", diskOK},
		{"by value with tolerance", reallocated, strings.Replace(reallocated, "200", "150", 1), func(f *diskFixture) {
			f.set(f.files.smartAll, "smSelect=\"1\"\nsmLevel=\"1.1\"\n")
		}, "reallocated sector ct: 150 (limit 140)", diskWarning},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newDiskFixture(t)
			changed := strings.Replace(smartHDD, test.old, test.new, 1)
			if changed == smartHDD {
				t.Fatal("fixture not changed")
			}
			fixture.smart("dev2", changed)
			if test.setup != nil {
				test.setup(fixture)
			}
			fixture.requireHealth("dev2", test.want, test.level)
		})
	}
}

func TestDisksSmartOther(t *testing.T) {
	tests := []struct {
		name  string
		smart string
		want  string
		level int
	}{
		{"empty", "", diskUnknown, diskOK},
		{"unknown bridge", smartUnknownBridge, diskUnknown, diskOK},
		{"passed", smartHeader + "SMART overall-health self-assessment test result: PASSED\n", "healthy", diskOK},
		{"failed", smartHeader + "SMART overall-health self-assessment test result: FAILED!\n", "SMART check failed", diskCritical},
		{"sas", smartHeader + "SMART Health Status: OK\n", "healthy", diskOK},
		{"sas failing", smartHeader + "SMART Health Status: FAILURE PREDICTION THRESHOLD EXCEEDED [asc=5d, ascq=0]\n", "SMART check failed", diskCritical},
		{"information section only", smartHeader + "SMART support is: Available - device has SMART capability.\nSMART support is: Enabled\n", diskUnknown, diskOK},
		{"sas without status", smartHeader + "Current Drive Temperature:     35 C\nElements in grown defect list: 0\n", diskUnknown, diskOK},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newDiskFixture(t)
			fixture.smart("dev2", test.smart)
			fixture.requireHealth("dev2", test.want, test.level)
		})
	}

	t.Run("missing file", func(t *testing.T) {
		fixture := newDiskFixture(t)
		fixture.files.smartDir = filepath.Join(fixture.files.smartDir, "gone")
		fixture.requireHealth("dev2", diskUnknown, diskOK)
	})
}

func TestDisksNvmeHealth(t *testing.T) {
	const wear = "Percentage Used:                    0%"
	used := func(percent string) string { return strings.TrimSuffix(wear, "0%") + percent }

	tests := []struct {
		name     string
		old, new string
		setup    func(*ConfDisks)
		want     string
		level    int
	}{
		{"wear below", wear, used("89%"), nil, "healthy, wear 89%", diskOK},
		{"wear warning", wear, used("90%"), nil, "wear 90%", diskWarning},
		{"wear critical", wear, used("100%"), nil, "wear 100%", diskCritical},
		{"wear warning off", wear, used("95%"), func(c *ConfDisks) { c.WearWarn = 0 }, "healthy, wear 95%", diskOK},
		{"wear critical off", wear, used("120%"), func(c *ConfDisks) { c.WearCrit = 0 }, "wear 120%", diskWarning},
		{"critical warning", "0x00", "0x04", nil, "critical warning 0x04, wear 0%", diskCritical},
		{"spare at the threshold", "Spare:                    100%", "Spare:                    5%", nil, "healthy, wear 0%", diskOK},
		{"spare below", "Spare:                    100%", "Spare:                    4%", nil, "spare 4%, wear 0%", diskCritical},
		{"media errors", "Integrity Errors:    0", "Integrity Errors:    1,234", nil, "1234 media errors, wear 0%", diskWarning},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newDiskFixture(t)
			changed := strings.Replace(smartNvme, test.old, test.new, 1)
			if changed == smartNvme {
				t.Fatal("fixture not changed")
			}
			fixture.smart("cache", changed)
			if test.setup != nil {
				test.setup(&fixture.conf)
			}
			fixture.requireHealth("cache", test.want, test.level)
		})
	}
}

func TestDisksState(t *testing.T) {
	const okState = "status=\"DISK_OK\"\ntemp=\"32\"\nnumErrors=\"0\"\ntype=\"Cache\"\ncolor=\"green-on\""
	state := func(status, errorCount, color string) string {
		return "status=\"" + status + "\"\ntemp=\"32\"\nnumErrors=\"" + errorCount + "\"\ntype=\"Cache\"\ncolor=\"" + color + "\""
	}
	tests := []struct {
		name  string
		state string
		want  string
		level int
	}{
		{"disabled", state("DISK_DSBL", "0", "red-on"), "disabled, wear 0%", diskCritical},
		{"disabled and removed", state("DISK_NP_DSBL", "0", "red-off"), "disabled, wear 0%", diskCritical},
		{"missing", state("DISK_NP_MISSING", "0", "red-off"), "missing, wear 0%", diskCritical},
		{"wrong", state("DISK_WRONG", "0", "red-off"), "wrong disk, wear 0%", diskCritical},
		{"faulty", state("DISK_OK", "0", "red-off"), "faulty, wear 0%", diskCritical},
		{"invalid", state("DISK_INVALID", "0", "yellow-on"), "contents invalid, wear 0%", diskWarning},
		{"new", state("DISK_NEW", "0", "blue-on"), "healthy, wear 0%", diskOK},
		{"read errors", state("DISK_OK", "3", "green-on"), "3 read errors, wear 0%", diskWarning},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newDiskFixture(t)
			fixture.editDisks(okState, test.state)
			fixture.requireHealth("cache", test.want, test.level)
		})
	}
}

func TestDisksSelection(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*diskFixture)
		want  []string
	}{
		{"default", func(*diskFixture) {}, []string{"cache", "dev1", "dev2"}},
		{"no unassigned", func(f *diskFixture) { f.conf.ShowUnassigned = false }, []string{"cache"}},
		{"no devs.ini", func(f *diskFixture) { f.files.devs += ".gone" }, []string{"cache"}},
		{"ignore name", func(f *diskFixture) { f.conf.Ignore = []string{"cache"} }, []string{"dev1", "dev2"}},
		{"ignore device", func(f *diskFixture) { f.conf.Ignore = []string{"sdc"} }, []string{"cache", "dev2"}},
		{"ignore id", func(f *diskFixture) { f.conf.Ignore = []string{"WDC_WD50NDZM-11BCXS1_3"} }, []string{"cache", "dev1"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newDiskFixture(t)
			test.setup(fixture)
			rows := fixture.rows()
			if len(rows) != len(test.want) {
				t.Errorf("rows = %+v, want %v", rows, test.want)
			}
			for _, name := range test.want {
				if _, ok := rows[name]; !ok {
					t.Errorf("%s is missing", name)
				}
			}
		})
	}
}

func TestFormatDisks(t *testing.T) {
	fixture := newDiskFixture(t)
	rows := []diskRow{
		{"cache (nvme0n1)", "32°C", diskOK, "healthy, wear 0%", diskOK},
		{"disk1 (sdd)", diskAsleep, diskOK, "a long list of problems that does not fit into one line of the table", diskWarning},
	}

	all := formatDisks(rows, &fixture.conf)
	for _, want := range []string{"Disks: ", "Warning", "cache (nvme0n1)", "32°C", "healthy, wear 0%", diskAsleep, "the table"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q is missing in\n%s", want, all)
		}
	}

	warnOnly := true
	fixture.conf.WarnOnly = &warnOnly
	if out := formatDisks(rows, &fixture.conf); strings.Contains(out, "cache") || !strings.Contains(out, "disk1") {
		t.Errorf("warnings_only:\n%s", out)
	}
	if out := formatDisks(rows[:1], &fixture.conf); strings.Contains(out, "cache") || !strings.Contains(out, "OK") {
		t.Errorf("warnings_only without problems:\n%s", out)
	}
}

func TestFormatDisksNarrow(t *testing.T) {
	const health = "healthy, udma crc error count: 12 (acknowledged)"
	tables := map[string][]diskRow{
		"long labels": {
			{"SanDisk SDSSDA120G (sdc)", "37°C", diskOK, health, diskOK},
			{"Samsung SSD 870 EVO 1TB (sdaa)", diskAsleep, diskOK, "healthy", diskOK},
		},
		"short label":        {{"ssd (sdb)", "37°C", diskOK, health, diskOK}},
		"short label asleep": {{"ssd (sdb)", diskAsleep, diskOK, health, diskOK}},
	}
	fixture := newDiskFixture(t)
	for name, rows := range tables {
		for _, border := range []bool{true, false} {
			// Width 0 sizes the table to its content
			for width := range 81 {
				if width > 0 && width < 20 {
					continue
				}
				fixture.conf.FixedTableWidth = &width
				fixture.conf.Border = &border
				out := formatDisks(rows, &fixture.conf)
				// The table writer marks cut off rows with this character
				if strings.Contains(out, "≈") {
					t.Errorf("%s, width %d, border %v is cut off:\n%s", name, width, border, out)
				}
				// Words are only split when there is no other way
				if (width == 0 || width >= 40) && !strings.Contains(out, "(acknowledged)") {
					t.Errorf("%s, width %d, border %v splits words:\n%s", name, width, border, out)
				}
			}
		}
	}
}

func TestDisksJSON(t *testing.T) {
	fixture := newDiskFixture(t)
	useJSONMode(t)

	out := formatDisks([]diskRow{
		{"cache (nvme0n1)", "61°C", diskWarning, "healthy, wear 0%", diskOK},
		{"dev2 (sda)", diskAsleep, diskOK, diskUnknown, diskOK},
	}, &fixture.conf)
	for _, want := range []string{
		`"title":"Disks","status":"warning"`,
		`{"label":"cache (nvme0n1)","values":["61°C","healthy, wear 0%"],"status":"warning"}`,
		`{"label":"dev2 (sda)","values":["asleep","n/a"],"status":null}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("%s is missing in %s", want, out)
		}
	}
}

func TestGetDisks(t *testing.T) {
	fixture := newDiskFixture(t)
	saved := unraidDiskFiles
	t.Cleanup(func() { unraidDiskFiles = saved })
	unraidDiskFiles = fixture.files

	if ret := runModule(GetDisks, newTestConf()); ret.Error != nil || !strings.Contains(ret.Content, "Disks: ") {
		t.Errorf("GetDisks() = %+v", ret)
	}

	conf := newTestConf()
	conf.Disks.Ignore = []string{"cache", "dev1", "dev2"}
	if ret := runModule(GetDisks, conf); ret.Content != "" || !errors.Is(ret.Error, errNoDisks) {
		t.Errorf("without disks = %+v", ret)
	}

	unraidDiskFiles.disks += ".gone"
	requireUnavailable(t, "disks", "Disks", runModule(GetDisks, newTestConf()))
}
