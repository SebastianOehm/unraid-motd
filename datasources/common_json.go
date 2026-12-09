package datasources

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"

	"github.com/SebastianOehm/unraid-motd/utils"
)

// JSONMode makes RenderTable return the JSON of a ModuleResult instead of a rendered table, and makes every
// module list all rows (warnings_only off). Set it once before the modules run.
var JSONMode = false

// Status levels in JSON output, worst last
const (
	StatusOK       = "ok"
	StatusWarning  = "warning"
	StatusCritical = "critical"
)

// ModuleResult is the JSON form of one module's table
type ModuleResult struct {
	// Title without the status, e.g. "Docker"
	Title string `json:"title"`
	// ok, warning, critical, or nil when the module shows no status
	Status *string `json:"status"`
	// Status word as displayed, e.g. "Warning", "Unavailable" or "Timed out"
	StatusText string `json:"status_text,omitempty"`
	Rows       []Row  `json:"rows"`
	// Error the module returned, set by the caller
	Error string `json:"error,omitempty"`
}

// Row is one table row: the first cell is the label, the others are the values
type Row struct {
	Label  string   `json:"label"`
	Values []string `json:"values"`
	// ok, warning, critical, or nil when the row is not colored
	Status *string `json:"status"`
}

// recordingWriter is a table.Writer that keeps the raw cells for the JSON output
type recordingWriter struct {
	table.Writer
	rows []table.Row
}

func (w *recordingWriter) AppendRow(row table.Row, configs ...table.RowConfig) {
	w.rows = append(w.rows, row)
	w.Writer.AppendRow(row, configs...)
}

// colorRe matches the color codes of utils.Good, utils.Warn and utils.Err
var colorRe = regexp.MustCompile("\x1b\\[1;3([123])m")

var severityNames = []string{"", StatusOK, StatusWarning, StatusCritical}

// colorSeverity maps the color digit of colorRe (green, yellow, red) to a severity
var colorSeverity = map[string]int{"2": 1, "3": 2, "1": 3}

// colorLevel returns the worst color in s: 0 none, 1 ok, 2 warning, 3 critical
func colorLevel(s string) int {
	worst := 0
	for _, m := range colorRe.FindAllStringSubmatch(s, -1) {
		worst = max(worst, colorSeverity[m[1]])
	}

	return worst
}

// StatusName returns the status name of a severity, nil for none
func StatusName(level int) *string {
	if level <= 0 || level >= len(severityNames) {
		return nil
	}
	name := severityNames[level]

	return &name
}

// StatusSeverity returns the severity of a status name (0 for nil or unknown), for picking the worst status
func StatusSeverity(status *string) int {
	if status == nil {
		return 0
	}
	for i, name := range severityNames {
		if i > 0 && name == *status {
			return i
		}
	}

	return 0
}

// splitTitle splits "Docker: <colored Warning>" into "Docker" and the colored status part
func splitTitle(title string) (name string, status string) {
	i := strings.Index(title, "\x1b[")
	if i < 0 {
		return strings.TrimSpace(title), ""
	}

	return strings.TrimSuffix(strings.TrimSpace(title[:i]), ":"), title[i:]
}

// moduleResult builds the JSON form of a table and its title. defaultLevel is the module status when neither the
// title nor any row has one.
func moduleResult(outputTable table.Writer, title string, defaultLevel int) ModuleResult {
	name, statusPart := splitTitle(title)
	result := ModuleResult{
		Title:      utils.StripANSI(name),
		StatusText: strings.TrimSpace(utils.StripANSI(statusPart)),
		Rows:       []Row{},
	}
	moduleLevel := colorLevel(statusPart)
	rowsLevel := 0

	if recorder, ok := outputTable.(*recordingWriter); ok {
		for _, cells := range recorder.rows {
			if len(cells) == 0 {
				continue
			}
			row := Row{Label: utils.StripANSI(fmt.Sprint(cells[0])), Values: []string{}}
			level := 0
			for i, cell := range cells {
				text := fmt.Sprint(cell)
				level = max(level, colorLevel(text))
				if i > 0 {
					row.Values = append(row.Values, utils.StripANSI(text))
				}
			}
			row.Status = StatusName(level)
			rowsLevel = max(rowsLevel, level)
			result.Rows = append(result.Rows, row)
		}
	}

	// Modules without a status in the title (sysinfo) take the worst row
	if moduleLevel == 0 {
		moduleLevel = rowsLevel
	}
	if moduleLevel == 0 {
		moduleLevel = defaultLevel
	}
	result.Status = StatusName(moduleLevel)

	return result
}

// renderJSON returns the JSON of a table and its title
func renderJSON(outputTable table.Writer, title string, defaultLevel int) string {
	out, err := json.Marshal(moduleResult(outputTable, title, defaultLevel))
	if err != nil {
		return ""
	}

	return string(out)
}
