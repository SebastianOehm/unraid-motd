package datasources

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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
	// notifyCfgFile holds Unraid's notification settings, section [notify] key path
	notifyCfgFile = "/boot/config/plugins/dynamix/dynamix.cfg"
	// notifyDefaultPath is the notification directory when dynamix.cfg sets none
	notifyDefaultPath = "/tmp/notifications"
	// notifyHiddenMode is the file mode Unraid gives a notification it hides
	notifyHiddenMode = 0o400
	// notifyDefaultMaxShown is the default number of notification rows
	notifyDefaultMaxShown = 5
	// notifyLineBuffer and notifyMaxLine size the line buffer, descriptions can be long
	notifyLineBuffer = 64 * 1024
	notifyMaxLine    = 1024 * 1024
	// notifyBorderOverhead and notifyPlainOverhead are the characters a row
	// takes besides its three cells, with and without border
	notifyBorderOverhead = 10
	notifyPlainOverhead  = 6
	// notifyMinSubject is the narrowest the subject column is wrapped to
	notifyMinSubject = 10
)

// errNotifyEmpty is used for a notification file without event and subject
var errNotifyEmpty = errors.New("no event or subject")

// notifySubjectPrefixRe matches the "Notice [TOWER] - " prefix Unraid's own
// notifications put before the subject, the row color already shows the importance
var notifySubjectPrefixRe = regexp.MustCompile(`^(?:Notice|Warning|Alert) \[[^\]]*\] - `)

// Importance values written by Unraid's notify script
const (
	notifyAlert   = "alert"
	notifyWarning = "warning"
)

// Severity of a notification, higher is worse
const (
	notifySevNormal = iota
	notifySevWarning
	notifySevAlert
)

// ConfNotifications extends ConfBase with notification settings
type ConfNotifications struct {
	ConfBase `yaml:",inline"`
	// Maximum number of notification rows, 0 shows only the status
	MaxShown int `yaml:"max_shown"`
	// Event names to ignore
	Ignore []string `yaml:"ignore"`
}

// Init sets default values
func (c *ConfNotifications) Init() {
	c.ConfBase.Init()
	c.MaxShown = notifyDefaultMaxShown
	c.Ignore = []string{}
}

// notification is one unread Unraid notification
type notification struct {
	Event      string
	Subject    string
	Importance string
	Time       time.Time
}

// severity maps the importance to notifySevNormal, notifySevWarning or notifySevAlert
func (n notification) severity() int {
	switch strings.ToLower(n.Importance) {
	case notifyAlert:
		return notifySevAlert
	case notifyWarning:
		return notifySevWarning
	default:
		return notifySevNormal
	}
}

// GetNotifications reports the unread Unraid notifications
func GetNotifications(channel chan<- SourceReturn, conf *Conf) {
	sourceConf := conf.Notifications
	sourceConf.Load(conf)

	returnData := NewSourceReturn(conf.debug)
	defer func() {
		channel <- returnData.Return()
	}()

	dir := filepath.Join(readNotifyPath(notifyCfgFile), "unread")
	list, err := readUnreadNotifications(dir)
	if err != nil {
		returnData.Content, returnData.Error = unavailable(sourceConf, "Notifications", "notifications", err)

		return
	}

	returnData.Content = renderNotifications(list, sourceConf.Ignore, sourceConf.MaxShown, *sourceConf.WarnOnly, time.Now(), sourceConf)
}

// readNotifyPath returns the notification directory set in Unraid's dynamix.cfg,
// or the default when the file or the key is missing.
func readNotifyPath(cfgPath string) string {
	cfg, err := ini.Load(cfgPath)
	if err != nil {
		return notifyDefaultPath
	}

	path := strings.TrimSpace(cfg.Section("notify").Key("path").String())
	if path == "" {
		return notifyDefaultPath
	}

	return path
}

// readUnreadNotifications reads all visible notifications in dir, newest first.
// Files Unraid hides (mode 0400) and files that cannot be read are skipped.
func readUnreadNotifications(dir string) ([]notification, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read notification directory: %w", err)
	}

	var list []notification
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".notify") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Mode().Perm() == notifyHiddenMode {
			continue
		}

		item, err := parseNotifyFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			log.Debugf("Skipping notification %s: %v", entry.Name(), err)

			continue
		}
		if item.Time.IsZero() {
			item.Time = info.ModTime()
		}
		list = append(list, item)
	}

	sort.SliceStable(list, func(i, j int) bool { return list[i].Time.After(list[j].Time) })

	return list, nil
}

// parseNotifyFile reads one notification file. Unraid writes key="value" lines
// with backslashes and double quotes escaped.
func parseNotifyFile(path string) (notification, error) {
	file, err := os.Open(path) // #nosec G304 -- path comes from listing the notification directory
	if err != nil {
		return notification{}, fmt.Errorf("open notification: %w", err)
	}
	defer file.Close()

	var item notification
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, notifyLineBuffer), notifyMaxLine)
	for scanner.Scan() {
		key, value, found := strings.Cut(scanner.Text(), "=")
		if !found {
			continue
		}
		value = decodeNotifyValue(value)
		switch strings.TrimSpace(key) {
		case "timestamp":
			if secs, convErr := strconv.ParseInt(value, 10, 64); convErr == nil {
				item.Time = time.Unix(secs, 0)
			}
		case "event":
			item.Event = sanitizeText(value)
		case "subject":
			item.Subject = notifySubjectPrefixRe.ReplaceAllString(sanitizeText(value), "")
		case "importance":
			item.Importance = strings.TrimSpace(value)
		}
	}
	if err = scanner.Err(); err != nil {
		return notification{}, fmt.Errorf("read notification: %w", err)
	}
	if item.Event == "" && item.Subject == "" {
		return notification{}, errNotifyEmpty
	}

	return item, nil
}

// decodeNotifyValue strips the surrounding quotes and undoes the escaping of
// backslashes and double quotes
func decodeNotifyValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		value = value[1 : len(value)-1]
	}

	var builder strings.Builder
	escaped := false
	for _, char := range value {
		if char == '\\' && !escaped {
			escaped = true

			continue
		}
		escaped = false
		builder.WriteRune(char)
	}

	return builder.String()
}

// sanitizeText removes control characters, including the escape character of
// terminal sequences, because notifications come from any plugin or script.
func sanitizeText(text string) string {
	return strings.TrimSpace(strings.Map(func(char rune) rune {
		if char < 0x20 || (char >= 0x7f && char <= 0x9f) {
			return -1
		}

		return char
	}, text))
}

// formatAge formats how long ago t was, for example 45s, 5m, 3h or 2d
func formatAge(t, now time.Time) string {
	age := now.Sub(t)
	switch {
	case age < time.Minute:
		return fmt.Sprintf("%ds", max(int(age.Seconds()), 0))
	case age < time.Hour:
		return fmt.Sprintf("%dm", int(age.Minutes()))
	case age < 24*time.Hour:
		return fmt.Sprintf("%dh", int(age.Hours()))
	default:
		return fmt.Sprintf("%dd", int(age.Hours()/24))
	}
}

// colorBySeverity colors text like the module status of that severity
func colorBySeverity(severity int, text string) string {
	switch severity {
	case notifySevAlert:
		return utils.Err(text)
	case notifySevWarning:
		return utils.Warn(text)
	default:
		return utils.Good(text)
	}
}

// renderNotifications renders the notifications newest first. Ignored events
// are left out, with warnOnly normal ones are hidden, and at most maxShown rows
// are listed before a "+N more" row.
func renderNotifications(list []notification, ignore []string, maxShown int, warnOnly bool, now time.Time, tableConf TableConfig) string {
	outputTable := GetTableWriter(tableConf)
	ignored := utils.StringSet{}.FromList(ignore)

	worst := notifySevNormal
	var shown []notification
	for _, item := range list {
		if ignored.Contains(item.Event) {
			continue
		}
		worst = max(worst, item.severity())
		if warnOnly && item.severity() == notifySevNormal {
			continue
		}
		shown = append(shown, item)
	}

	maxShown = max(maxShown, 0)
	wrapSubject(outputTable, shown[:min(maxShown, len(shown))], now, tableConf)
	for idx, item := range shown {
		if idx == maxShown {
			break
		}
		outputTable.AppendRow([]interface{}{item.Event, colorBySeverity(item.severity(), formatAge(item.Time, now)), colorBySeverity(item.severity(), item.Subject)})
	}
	if len(shown) > maxShown {
		rest := notifySevNormal
		for _, item := range shown[maxShown:] {
			rest = max(rest, item.severity())
		}
		outputTable.AppendRow([]interface{}{"", "", colorBySeverity(rest, fmt.Sprintf("+%d more", len(shown)-maxShown))})
	}
	if len(shown) == 0 && !warnOnly {
		outputTable.AppendRow([]interface{}{"Unread", "", utils.Good("none")})
	}

	title := "Notifications: "
	switch worst {
	case notifySevAlert:
		title += utils.Err("Critical")
	case notifySevWarning:
		title += utils.Warn("Warning")
	default:
		title += utils.Good("OK")
	}

	return RenderTable(outputTable, title)
}

// wrapSubject wraps the subject column so a row fits a fixed table width
// instead of being cut off at the border
func wrapSubject(outputTable table.Writer, rows []notification, now time.Time, tableConf TableConfig) {
	labelWidth, ageWidth := 0, 0
	for _, item := range rows {
		labelWidth = max(labelWidth, text.RuneWidthWithoutEscSequences(item.Event))
		ageWidth = max(ageWidth, len(formatAge(item.Time, now)))
	}
	wrapThirdColumn(outputTable, labelWidth, ageWidth, tableConf)
}

// wrapThirdColumn wraps the last of three columns to the width the first two
// leave in a table with a fixed width
func wrapThirdColumn(outputTable table.Writer, firstWidth, secondWidth int, tableConf TableConfig) {
	width := tableConf.GetTableWidth()
	if width <= 0 {
		return
	}

	outputTable.SetColumnConfigs([]table.ColumnConfig{
		{Number: 1, Align: text.AlignRight},
		{Number: 3, WidthMax: max(width-firstWidth-secondWidth-threeColumnOverhead(tableConf), notifyMinSubject), WidthMaxEnforcer: text.WrapSoft},
	})
}

// threeColumnOverhead returns the characters a row of three cells takes besides their content
func threeColumnOverhead(tableConf TableConfig) int {
	if tableConf.GetBorder() {
		return notifyBorderOverhead
	}

	return notifyPlainOverhead
}
