package datasources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	log "github.com/sirupsen/logrus"
	"gopkg.in/ini.v1"

	"github.com/SebastianOehm/unraid-motd/utils"
)

const (
	// disksNvmeTimeout bounds all `nvme id-ctrl` calls together
	disksNvmeTimeout = 5 * time.Second
	// disksMaxTemp is the highest plausible temperature, Unraid ignores readings above it too
	disksMaxTemp = 120
	// disksKelvin converts the limits NVMe drives report in Kelvin
	disksKelvin = 273
	// smartMinFields is the number of columns of the SMART attribute table
	smartMinFields = 10

	// diskMinHealth and diskMinLabel are the widths kept for the health and the
	// label in a narrow table as long as both fit, "(acknowledged)" needs the first one
	diskMinHealth = 14
	diskMinLabel  = 10

	disksDefaultWearWarn = 90
	disksDefaultWearCrit = 100
)

// Severity of a disk, understood by colorBySeverity, higher is worse
const (
	diskOK = iota
	diskWarning
	diskCritical
)

// Texts for a disk without a reading
const (
	diskAsleep  = "asleep"
	diskUnknown = "n/a"
)

// smartDefaultEvents are the attributes Unraid watches when nothing else is set
const smartDefaultEvents = "5|187|197|198|199"

// errNoDisks is used when Unraid lists no disk to report
var errNoDisks = errors.New("no disks to report")

// diskModelKey is the key motd adds to unassigned disks for their model
const diskModelKey = "motd-model"

var (
	// diskModelSuffixRe matches the variant code behind WD and Seagate model numbers, such as "-11BCXS1"
	diskModelSuffixRe = regexp.MustCompile(`^(WDC WD\w+|ST\w+)-\w+$`)
	// smartOverallRe matches the overall result of SATA and NVMe drives: PASSED, FAILED! or UNKNOWN!
	smartOverallRe = regexp.MustCompile(`(?m)^SMART overall-health self-assessment test result: (\S+)`)
	// smartSASRe matches the overall result of SAS drives: OK, or a text that describes the failure
	smartSASRe     = regexp.MustCompile(`(?m)^SMART Health Status: (\S+)`)
	nvmeWarnTempRe = regexp.MustCompile(`(?m)^wctemp\s*:\s*(\d+)`)
	nvmeCritTempRe = regexp.MustCompile(`(?m)^cctemp\s*:\s*(\d+)`)
)

// ConfDisks extends ConfBaseWarn with disk health settings
type ConfDisks struct {
	// Warn and Crit are temperatures, 0 uses the limits set in Unraid
	ConfBaseWarn `yaml:",inline"`
	// Used endurance of NVMe drives in percent, 0 disables the check
	WearWarn int `yaml:"wear_warn"`
	WearCrit int `yaml:"wear_crit"`
	// Whether to list disks outside the array and pools
	ShowUnassigned bool `yaml:"show_unassigned"`
	// Disk names, devices or IDs to ignore
	Ignore []string `yaml:"ignore"`
}

// Init sets default values
func (c *ConfDisks) Init() {
	c.ConfBaseWarn.Init()
	c.Warn = 0
	c.Crit = 0
	c.WearWarn = disksDefaultWearWarn
	c.WearCrit = disksDefaultWearCrit
	c.ShowUnassigned = true
	c.Ignore = []string{}
}

// diskFiles are the files Unraid keeps about its disks
type diskFiles struct {
	disks    string // array and pool disks
	devs     string // unassigned disks
	smartDir string // cached smartctl output, one file per disk name
	monitor  string // state of Unraid's monitor, with the acknowledged SMART warnings
	defaults string // default.cfg of the webGUI
	settings string // user settings of the webGUI
	smartAll string // SMART settings for all disks
	smartOne string // SMART and temperature settings per disk
}

var unraidDiskFiles = diskFiles{
	disks:    "/var/local/emhttp/disks.ini",
	devs:     "/var/local/emhttp/devs.ini",
	smartDir: "/var/local/emhttp/smart",
	monitor:  "/var/local/emhttp/monitor.ini",
	defaults: "/usr/local/emhttp/plugins/dynamix/default.cfg",
	settings: "/boot/config/plugins/dynamix/dynamix.cfg",
	smartAll: "/boot/config/smart-all.cfg",
	smartOne: "/boot/config/smart-one.cfg",
}

// diskFields are the keys of one disk in disks.ini or devs.ini
type diskFields map[string]string

// number returns a numeric field, ok is false when it is missing, empty or not a number
func (f diskFields) number(key string) (value int, ok bool) {
	value, err := strconv.Atoi(strings.TrimSpace(f[key]))

	return value, err == nil
}

// asleep reports whether the disk is spun down
func (f diskFields) asleep() bool {
	return f["spundown"] == "1" || strings.HasSuffix(f["color"], "-blink")
}

// diskModel returns the model from an Unraid disk ID, which is the model and the
// serial number: "WDC_WD50NDZM-11BCXS1_WD-123" is a "WDC WD50NDZM". It is empty
// when the ID has no such form.
func diskModel(id string) string {
	end := strings.LastIndex(id, "_")
	if end < 0 {
		return ""
	}
	model := strings.Join(strings.Fields(strings.ReplaceAll(id[:end], "_", " ")), " ")

	return diskModelSuffixRe.ReplaceAllString(model, "$1")
}

// label is the name with the device, for example "cache (nvme0n1)". Unassigned
// disks have generic names such as "dev1", so their model is used instead.
func (f diskFields) label() string {
	name, device := sanitizeText(f["name"]), sanitizeText(f["device"])
	if model := sanitizeText(f[diskModelKey]); model != "" {
		name = model
	}
	if device == "" || device == name {
		return name
	}

	return name + " (" + device + ")"
}

// diskRow is one line of the disks table
type diskRow struct {
	label       string
	temp        string
	tempLevel   int
	health      string
	healthLevel int
}

// GetDisks reports the temperature and health of the disks. It only reads what
// Unraid has already collected, so it does not wake a disk that is spun down.
func GetDisks(channel chan<- SourceReturn, conf *Conf) {
	sourceConf := conf.Disks
	sourceConf.Load(conf)

	returnData := NewSourceReturn(conf.debug)
	defer func() {
		channel <- returnData.Return()
	}()

	rows, err := readDisks(unraidDiskFiles, &sourceConf)
	switch {
	case err != nil:
		returnData.Content, returnData.Error = unavailable(sourceConf, "Disks", "disks", err)
	case len(rows) == 0:
		// Nothing to report, so the module is skipped
		returnData.Error = &ModuleNotAvailable{"disks", errNoDisks}
	default:
		returnData.Content = formatDisks(rows, &sourceConf)
	}
}

// loadDiskIni reads an ini file as Unraid writes it
func loadDiskIni(path string) (*ini.File, error) {
	file, err := ini.LoadSources(ini.LoadOptions{
		IgnoreInlineComment:     true,
		IgnoreContinuation:      true,
		SkipUnrecognizableLines: true,
	}, path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}

	return file, nil
}

// loadOptionalIni is loadDiskIni for files that may be missing, it returns an empty file then
func loadOptionalIni(path string) *ini.File {
	file, err := loadDiskIni(path)
	if err != nil {
		log.Debugf("[disks] %v", err)

		return ini.Empty()
	}

	return file
}

// iniFields copies the keys of a section. Value() instead of KeysHash(), which would expand "%(name)s".
func iniFields(section *ini.Section) diskFields {
	fields := diskFields{}
	for _, key := range section.Keys() {
		fields[key.Name()] = key.Value()
	}

	return fields
}

// diskSections returns the disks of disks.ini or devs.ini in file order
func diskSections(file *ini.File) []diskFields {
	var list []diskFields
	for _, section := range file.Sections() {
		// The section names are quoted: ["cache"]
		name := strings.Trim(section.Name(), `"`)
		if name == ini.DefaultSection {
			continue
		}
		fields := iniFields(section)
		if fields["name"] == "" {
			fields["name"] = name
		}
		list = append(list, fields)
	}

	return list
}

// diskReader holds the settings needed to judge a disk
type diskReader struct {
	files   diskFiles
	conf    *ConfDisks
	display diskFields
	smart   diskFields
	monitor *ini.File
	// nvmeLimits returns the warning and critical temperature of an NVMe drive, 0 if unknown
	nvmeLimits func(device string) (warn, crit int)
}

// readDisks reads and judges all disks that are not ignored
func readDisks(files diskFiles, conf *ConfDisks) ([]diskRow, error) {
	file, err := loadDiskIni(files.disks)
	if err != nil {
		return nil, err
	}
	disks := diskSections(file)
	if conf.ShowUnassigned {
		for _, dev := range diskSections(loadOptionalIni(files.devs)) {
			dev[diskModelKey] = diskModel(dev["id"])
			disks = append(disks, dev)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), disksNvmeTimeout)
	defer cancel()

	display := iniFields(loadOptionalIni(files.defaults).Section("display"))
	for key, value := range iniFields(loadOptionalIni(files.settings).Section("display")) {
		display[key] = value
	}
	reader := diskReader{
		files:      files,
		conf:       conf,
		display:    display,
		smart:      iniFields(loadOptionalIni(files.smartAll).Section("")),
		monitor:    loadOptionalIni(files.monitor),
		nvmeLimits: func(device string) (int, int) { return readNvmeLimits(ctx, device) },
	}
	perDisk := loadOptionalIni(files.smartOne)
	ignored := utils.StringSet{}.FromList(conf.Ignore)

	var rows []diskRow
	for _, disk := range disks {
		// The Unraid flash drive has neither a temperature nor SMART data, DISK_NP is an empty slot
		if disk["name"] == "flash" || disk["status"] == "DISK_NP" {
			continue
		}
		if ignored.Contains(disk["name"]) || ignored.Contains(disk["device"]) || ignored.Contains(disk["id"]) {
			continue
		}
		if section, err := perDisk.GetSection(disk["id"]); err == nil && disk["id"] != "" {
			for key, value := range iniFields(section) {
				disk[key] = value
			}
		}
		rows = append(rows, reader.row(disk))
	}

	return rows, nil
}

// row judges one disk
func (r *diskReader) row(disk diskFields) diskRow {
	row := diskRow{label: disk.label()}
	row.temp, row.tempLevel = r.temperature(disk)
	row.health, row.healthLevel = r.health(disk)

	return row
}

// temperature returns the temperature of a disk as text and its severity
func (r *diskReader) temperature(disk diskFields) (string, int) {
	if disk.asleep() {
		return diskAsleep, diskOK
	}
	temp, ok := disk.number("temp")
	if !ok {
		return diskUnknown, diskOK
	}

	shown := strconv.Itoa(temp) + "°C"
	warn, crit := r.limits(disk)
	switch {
	case temp > disksMaxTemp:
		return shown, diskOK
	case crit > 0 && temp >= crit:
		return shown, diskCritical
	case warn > 0 && temp >= warn:
		return shown, diskWarning
	}

	return shown, diskOK
}

// limits returns the temperatures from which a disk is a warning or critical,
// 0 for no limit. After the values in config.yaml the order is the one Unraid
// uses, except that an NVMe drive that reports no limits gets the SSD limits.
func (r *diskReader) limits(disk diskFields) (warn, crit int) {
	var nvmeWarn, nvmeCrit int
	_, hasHot := disk.limit("hotTemp")
	_, hasMax := disk.limit("maxTemp")
	if disk["transport"] == "nvme" && ((r.conf.Warn <= 0 && !hasHot) || (r.conf.Crit <= 0 && !hasMax)) {
		nvmeWarn, nvmeCrit = r.nvmeLimits(disk["device"])
	}

	return r.limit(disk, r.conf.Warn, "hotTemp", nvmeWarn, "hot", 45),
		r.limit(disk, r.conf.Crit, "maxTemp", nvmeCrit, "max", 55)
}

// limit picks one temperature limit. Unraid warns above its limits, motd at or
// above, so Unraid's limits are raised by one degree. Its limit 0 means none.
func (r *diskReader) limit(disk diskFields, configured int, diskKey string, nvme int, displayKey string, fallback int) int {
	if configured > 0 {
		return configured
	}

	value, found := disk.limit(diskKey)
	if !found && nvme > 0 {
		value, found = nvme, true
	}
	if !found && disk["rotational"] == "0" {
		value, found = r.display.limit(displayKey + "ssd")
	}
	if !found {
		value, found = r.display.limit(displayKey)
	}
	if !found {
		value = fallback
	}
	if value <= 0 {
		return 0
	}

	return value + 1
}

// limit returns a temperature setting, negative values count as not set
func (f diskFields) limit(key string) (int, bool) {
	value, ok := f.number(key)

	return value, ok && value >= 0
}

// readNvmeLimits asks an NVMe drive for its own temperature limits, as Unraid does
func readNvmeLimits(ctx context.Context, device string) (warn, crit int) {
	cmd := exec.CommandContext(ctx, "nvme", "id-ctrl", "/dev/"+filepath.Base(device)) // #nosec G204
	cmd.WaitDelay = time.Second
	cmd.Env = append(os.Environ(), "LC_ALL=C")

	out, err := cmd.Output()
	if err != nil {
		log.Debugf("[disks] nvme id-ctrl %s: %v", device, err)

		return 0, 0
	}

	return parseNvmeLimits(string(out))
}

// parseNvmeLimits reads the limits from the output of `nvme id-ctrl`, 0 when the drive reports none
func parseNvmeLimits(out string) (warn, crit int) {
	celsius := func(limitRe *regexp.Regexp) int {
		match := limitRe.FindStringSubmatch(out)
		if match == nil {
			return 0
		}
		kelvin, err := strconv.Atoi(match[1])
		if err != nil {
			return 0
		}

		return max(kelvin-disksKelvin, 0)
	}

	return celsius(nvmeWarnTempRe), celsius(nvmeCritTempRe)
}

// diskFindings collects what is wrong with a disk
type diskFindings struct {
	texts []string
	level int
}

func (f *diskFindings) add(level int, text string) {
	f.texts = append(f.texts, text)
	f.level = max(f.level, level)
}

// health returns the health of a disk as text and its severity
func (r *diskReader) health(disk diskFields) (string, int) {
	found := diskFindings{}
	addDiskState(&found, disk)

	out, err := os.ReadFile(filepath.Join(r.files.smartDir, filepath.Base(disk["name"])))
	if err != nil {
		log.Debugf("[disks] %v", err)
	}
	report := parseSmart(string(out))

	if report.failed {
		found.add(diskCritical, "SMART check failed")
	}
	r.addAttributes(&found, disk, report)
	r.addNvme(&found, report)

	if len(found.texts) == 0 && !report.known {
		return diskUnknown, diskOK
	}
	if found.level == diskOK {
		found.texts = slices.Insert(found.texts, 0, "healthy")
	}

	return strings.Join(found.texts, ", "), found.level
}

// addDiskState adds the state and the read errors Unraid reports for a disk
func addDiskState(found *diskFindings, disk diskFields) {
	status := disk["status"]
	switch {
	case strings.Contains(status, "DSBL"):
		found.add(diskCritical, "disabled")
	case strings.Contains(status, "MISSING"):
		found.add(diskCritical, "missing")
	case strings.Contains(status, "WRONG"):
		found.add(diskCritical, "wrong disk")
	case strings.HasPrefix(disk["color"], "red-"):
		found.add(diskCritical, "faulty")
	case strings.Contains(status, "INVALID"), strings.HasPrefix(disk["color"], "yellow-"):
		found.add(diskWarning, "contents invalid")
	}

	if count, ok := disk.number("numErrors"); ok && count > 0 {
		found.add(diskWarning, fmt.Sprintf("%d read errors", count))
	}
}

// smartAttribute is one line of the SMART attribute table of a SATA disk
type smartAttribute struct {
	id     string
	name   string
	value  int
	thresh int
	failed string
	raw    int
}

// smartReport is the parsed output of smartctl
type smartReport struct {
	// known is set when the output has any health data
	known      bool
	failed     bool
	attributes []smartAttribute
	// nvme holds the fields of the NVMe health log, nil for other disks
	nvme map[string]string
}

// parseSmart parses the smartctl output Unraid caches: an attribute table for
// SATA disks or a list of fields for NVMe drives. Anything else, such as the
// message for a disk in standby or an unknown USB bridge, leaves it unknown.
func parseSmart(out string) smartReport {
	report := smartReport{}
	if match := smartOverallRe.FindStringSubmatch(out); match != nil {
		report.known = true
		report.failed = strings.HasPrefix(match[1], "FAILED")
	} else if match := smartSASRe.FindStringSubmatch(out); match != nil {
		report.known = true
		report.failed = match[1] != "OK"
	}

	inTable := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "ID#"):
			inTable = true
			report.known = true
		case strings.HasPrefix(line, "SMART/Health Information (NVMe"):
			report.known = true
			report.nvme = map[string]string{}
		case line == "":
			inTable = false
		case inTable:
			if attribute, ok := parseSmartAttribute(line); ok {
				report.attributes = append(report.attributes, attribute)
			}
		case report.nvme != nil:
			if key, value, ok := strings.Cut(line, ":"); ok {
				report.nvme[key] = strings.TrimSpace(value)
			}
		}
	}

	return report
}

// parseSmartAttribute parses a line of the attribute table:
// ID# ATTRIBUTE_NAME FLAG VALUE WORST THRESH TYPE UPDATED WHEN_FAILED RAW_VALUE
func parseSmartAttribute(line string) (smartAttribute, bool) {
	fields := strings.Fields(line)
	if len(fields) < smartMinFields {
		return smartAttribute{}, false
	}

	return smartAttribute{
		id:     fields[0],
		name:   sanitizeText(strings.ToLower(strings.ReplaceAll(fields[1], "_", " "))),
		value:  leadingNumber(fields[3]),
		thresh: leadingNumber(fields[5]),
		failed: fields[8],
		raw:    leadingNumber(fields[9]),
	}, true
}

// leadingNumber parses the digits at the start of values such as "8", "100%", "1,234" or "12h+30m", 0 if there are none
func leadingNumber(value string) int {
	value = strings.ReplaceAll(value, ",", "")
	end := strings.IndexFunc(value, func(char rune) bool { return char < '0' || char > '9' })
	if end >= 0 {
		value = value[:end]
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}

	return number
}

// setting returns a SMART setting of a disk, else the one for all disks, else fallback
func (r *diskReader) setting(disk diskFields, key string, fallback string) string {
	for _, fields := range []diskFields{disk, r.smart} {
		if value, ok := fields[key]; ok && value != "-1" {
			return value
		}
	}

	return fallback
}

// acknowledged reports whether the SMART warnings of a disk were acknowledged in
// the webGUI. Unraid withdraws that when a value gets worse.
func (r *diskReader) acknowledged(name string) bool {
	// Unraid's name for a subpool such as "tank~cache" in this file
	key := strings.ReplaceAll(name, "~", "__") + ".ack"
	value := r.monitor.Section("smart").Key(key).Value()

	return value != "" && value != "0"
}

// addAttributes checks the attribute table with the rules and settings of Unraid
func (r *diskReader) addAttributes(found *diskFindings, disk diskFields, report smartReport) {
	events := strings.Split(r.setting(disk, "smEvents", smartDefaultEvents), "|")
	selection := r.setting(disk, "smSelect", "0")
	byValue := selection != "0" && selection != ""
	tolerance, err := strconv.ParseFloat(r.setting(disk, "smLevel", "1"), 64)
	if err != nil {
		tolerance = 1
	}
	acknowledged := r.acknowledged(disk["name"])

	for _, attribute := range report.attributes {
		failing := strings.Contains(attribute.failed, "FAILING_NOW")
		if !failing && !slices.Contains(events, attribute.id) {
			continue
		}

		var message string
		switch {
		case failing:
			message = attribute.name + ": failing now"
		case byValue && attribute.thresh > 0 && float64(attribute.value) <= float64(attribute.thresh)*tolerance:
			message = fmt.Sprintf("%s: %d (limit %d)", attribute.name, attribute.value, attribute.thresh)
		case !byValue && attribute.raw > 0:
			message = fmt.Sprintf("%s: %d", attribute.name, attribute.raw)
		default:
			continue
		}

		if acknowledged {
			found.add(diskOK, message+" (acknowledged)")
		} else {
			found.add(diskWarning, message)
		}
	}
}

// addNvme checks the NVMe health log, which Unraid itself does not judge
func (r *diskReader) addNvme(found *diskFindings, report smartReport) {
	if report.nvme == nil {
		return
	}

	if flags, err := strconv.ParseUint(report.nvme["Critical Warning"], 0, 8); err == nil && flags != 0 {
		found.add(diskCritical, "critical warning "+report.nvme["Critical Warning"])
	}
	if spare, ok := report.nvme["Available Spare"]; ok {
		if leadingNumber(spare) < leadingNumber(report.nvme["Available Spare Threshold"]) {
			found.add(diskCritical, fmt.Sprintf("spare %d%%", leadingNumber(spare)))
		}
	}
	if count := leadingNumber(report.nvme["Media and Data Integrity Errors"]); count > 0 {
		found.add(diskWarning, fmt.Sprintf("%d media errors", count))
	}
	if used, ok := report.nvme["Percentage Used"]; ok {
		wear := leadingNumber(used)
		level := diskOK
		if r.conf.WearCrit > 0 && wear >= r.conf.WearCrit {
			level = diskCritical
		} else if r.conf.WearWarn > 0 && wear >= r.conf.WearWarn {
			level = diskWarning
		}
		found.add(level, fmt.Sprintf("wear %d%%", wear))
	}
}

// colorDiskCell colors a cell, a missing reading stays uncolored
func colorDiskCell(level int, cell string) string {
	if cell == diskAsleep || cell == diskUnknown {
		return cell
	}

	return colorBySeverity(level, cell)
}

// wrapDiskColumns wraps the health to the table width. When a long model name
// would leave too little space for the health, the labels are wrapped as well.
func wrapDiskColumns(outputTable table.Writer, labelWidth, tempWidth int, conf *ConfDisks) {
	if conf.GetTableWidth() <= 0 {
		return
	}

	space := conf.GetTableWidth() - threeColumnOverhead(conf) - tempWidth
	labelMax := space - diskMinHealth
	if labelMax < diskMinLabel {
		// Too narrow for both, share what is left
		labelMax = max(min(diskMinLabel, space/2), 1)
	}

	label := table.ColumnConfig{Number: 1, Align: text.AlignRight}
	if labelWidth > labelMax {
		labelWidth = labelMax
		label.WidthMax = labelMax
		label.WidthMaxEnforcer = text.WrapSoft
	}
	outputTable.SetColumnConfigs([]table.ColumnConfig{
		label,
		{Number: 3, WidthMax: max(space-labelWidth, 1), WidthMaxEnforcer: text.WrapSoft},
	})
}

// formatDisks renders the disk table. The title reflects the worst disk.
func formatDisks(rows []diskRow, conf *ConfDisks) string {
	outputTable := GetTableWriter(conf)
	worst, labelWidth, tempWidth := diskOK, 0, 0

	for _, row := range rows {
		level := max(row.tempLevel, row.healthLevel)
		worst = max(worst, level)

		if *conf.WarnOnly && level == diskOK {
			continue
		}

		labelWidth = max(labelWidth, text.RuneWidthWithoutEscSequences(row.label))
		tempWidth = max(tempWidth, text.RuneWidthWithoutEscSequences(row.temp))
		outputTable.AppendRow([]interface{}{
			row.label, colorDiskCell(row.tempLevel, row.temp), colorDiskCell(row.healthLevel, row.health),
		})
	}
	wrapDiskColumns(outputTable, labelWidth, tempWidth, conf)

	return RenderTable(outputTable, "Disks: "+colorBySeverity(worst, [...]string{"OK", "Warning", "Critical"}[worst]))
}
