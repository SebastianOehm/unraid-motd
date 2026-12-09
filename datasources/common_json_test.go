package datasources

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SebastianOehm/unraid-motd/utils"
)

// useJSONMode turns on JSONMode with colors for the duration of the test
func useJSONMode(t *testing.T) {
	t.Helper()

	oldJSON, oldColors := JSONMode, utils.NoColors
	JSONMode, utils.NoColors = true, false
	t.Cleanup(func() { JSONMode, utils.NoColors = oldJSON, oldColors })
}

// decodeResult parses the JSON RenderTable returned
func decodeResult(t *testing.T, content string) ModuleResult {
	t.Helper()

	var result ModuleResult
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, content)
	}
	if strings.Contains(content, "\x1b") {
		t.Errorf("JSON contains escape codes: %q", content)
	}

	return result
}

func statusString(status *string) string {
	if status == nil {
		return "<nil>"
	}

	return *status
}

func TestColorLevel(t *testing.T) {
	useJSONMode(t)

	tests := []struct {
		name string
		in   string
		want int
	}{
		{"plain", "running", 0},
		{"good", utils.Good("ok"), 1},
		{"warn", utils.Warn("Warning"), 2},
		{"err", utils.Err("Critical"), 3},
		{"worst wins", utils.Good("52") + ", " + utils.Err("95") + ", " + utils.Warn("x"), 3},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if got := colorLevel(testCase.in); got != testCase.want {
				t.Errorf("colorLevel(%q) = %d, want %d", testCase.in, got, testCase.want)
			}
		})
	}
}

func TestStatusSeverityRoundTrip(t *testing.T) {
	if StatusName(0) != nil || StatusName(4) != nil {
		t.Error("StatusName out of range should be nil")
	}
	for level := 1; level <= 3; level++ {
		if got := StatusSeverity(StatusName(level)); got != level {
			t.Errorf("StatusSeverity(StatusName(%d)) = %d", level, got)
		}
	}
	unknown := "unknown"
	if StatusSeverity(nil) != 0 || StatusSeverity(&unknown) != 0 {
		t.Error("nil or unknown status should be 0")
	}
}

type renderJSONCase struct {
	name           string
	title          string
	rows           [][]interface{}
	wantTitle      string
	wantStatus     string
	wantStatusText string
	wantRows       []Row
}

// Built at package init, when utils.NoColors is still false, so the colored cells keep their codes
var renderJSONCases = []renderJSONCase{
	{
		name:           "title status and colored rows",
		title:          "Docker: " + utils.Warn("Warning"),
		rows:           [][]interface{}{{"plex", utils.Err("exited")}, {"web", utils.Good("running")}},
		wantTitle:      "Docker",
		wantStatus:     StatusWarning,
		wantStatusText: "Warning",
		wantRows: []Row{
			{Label: "plex", Values: []string{"exited"}, Status: StatusName(3)},
			{Label: "web", Values: []string{"running"}, Status: StatusName(1)},
		},
	},
	{
		name:           "unavailable without rows",
		title:          "UPS: " + utils.Warn("Unavailable"),
		wantTitle:      "UPS",
		wantStatus:     StatusWarning,
		wantStatusText: "Unavailable",
		wantRows:       []Row{},
	},
	{
		name:           "title with colon in name",
		title:          "UPS (APC: 1500): " + utils.Good("OK"),
		wantTitle:      "UPS (APC: 1500)",
		wantStatus:     StatusOK,
		wantStatusText: "OK",
		wantRows:       []Row{},
	},
	{
		name:       "no title status takes worst row",
		title:      "",
		rows:       [][]interface{}{{"Version", "7.2.0"}, {"RAM", utils.Err("95%")}, {"Load", utils.Warn("4.0")}},
		wantStatus: StatusCritical,
		wantRows: []Row{
			{Label: "Version", Values: []string{"7.2.0"}},
			{Label: "RAM", Values: []string{"95%"}, Status: StatusName(3)},
			{Label: "Load", Values: []string{"4.0"}, Status: StatusName(2)},
		},
	},
	{
		name:       "no colors at all",
		title:      "Networks",
		rows:       [][]interface{}{{"eth0", "192.168.1.2/24\nfd00::2/64"}},
		wantTitle:  "Networks",
		wantStatus: "<nil>",
		wantRows:   []Row{{Label: "eth0", Values: []string{"192.168.1.2/24\nfd00::2/64"}}},
	},
	{
		name:           "several values and non-string cells",
		title:          "User Drives: " + utils.Err("Critical"),
		rows:           [][]interface{}{{"/mnt/disk1", utils.Err("95%"), "1.90 TB used out of 2.00 TB"}, {"Core 0", 42}},
		wantTitle:      "User Drives",
		wantStatus:     StatusCritical,
		wantStatusText: "Critical",
		wantRows: []Row{
			{Label: "/mnt/disk1", Values: []string{"95%", "1.90 TB used out of 2.00 TB"}, Status: StatusName(3)},
			{Label: "Core 0", Values: []string{"42"}},
		},
	},
}

func TestRenderTableJSON(t *testing.T) {
	useJSONMode(t)

	for _, testCase := range renderJSONCases {
		t.Run(testCase.name, func(t *testing.T) {
			outputTable := GetTableWriter(testTableConf())
			for _, row := range testCase.rows {
				outputTable.AppendRow(row)
			}
			result := decodeResult(t, RenderTable(outputTable, testCase.title))

			if result.Title != testCase.wantTitle {
				t.Errorf("title = %q, want %q", result.Title, testCase.wantTitle)
			}
			if got := statusString(result.Status); got != testCase.wantStatus {
				t.Errorf("status = %s, want %s", got, testCase.wantStatus)
			}
			if result.StatusText != testCase.wantStatusText {
				t.Errorf("status_text = %q, want %q", result.StatusText, testCase.wantStatusText)
			}
			if len(result.Rows) != len(testCase.wantRows) {
				t.Fatalf("rows = %+v, want %+v", result.Rows, testCase.wantRows)
			}
			for i, want := range testCase.wantRows {
				got := result.Rows[i]
				if got.Label != want.Label || strings.Join(got.Values, "|") != strings.Join(want.Values, "|") ||
					statusString(got.Status) != statusString(want.Status) {
					t.Errorf("row %d = %+v (status %s), want %+v (status %s)",
						i, got, statusString(got.Status), want, statusString(want.Status))
				}
			}
		})
	}
}

func TestRenderTableOK(t *testing.T) {
	useJSONMode(t)

	// No colored row: ok instead of null
	healthy := GetTableWriter(testTableConf())
	healthy.AppendRow([]interface{}{"RAM", "38% used"})
	if got := statusString(decodeResult(t, RenderTableOK(healthy, "")).Status); got != StatusOK {
		t.Errorf("healthy status = %s, want ok", got)
	}

	// A colored row still wins
	loaded := GetTableWriter(testTableConf())
	loaded.AppendRow([]interface{}{"RAM", utils.Err("95% used")})
	if got := statusString(decodeResult(t, RenderTableOK(loaded, "")).Status); got != StatusCritical {
		t.Errorf("loaded status = %s, want critical", got)
	}

	// Plain RenderTable keeps null
	plain := GetTableWriter(testTableConf())
	plain.AppendRow([]interface{}{"eth0", "192.168.1.2/24"})
	if got := statusString(decodeResult(t, RenderTable(plain, "Networks")).Status); got != "<nil>" {
		t.Errorf("networks status = %s, want null", got)
	}
}

func TestRenderTableTerminalUnchanged(t *testing.T) {
	// Outside JSONMode the recording wrapper must not change the rendered table
	outputTable := GetTableWriter(testTableConf())
	outputTable.AppendRow([]interface{}{"web", "running"})
	out := RenderTable(outputTable, "Docker: OK")
	if !strings.Contains(out, "Docker: OK") || !strings.Contains(out, "web") || strings.HasPrefix(out, "{") {
		t.Errorf("unexpected terminal output:\n%s", out)
	}
}

func TestJSONModeListsAllRows(t *testing.T) {
	useJSONMode(t)

	// warnings_only is on globally and for the module, JSON still lists the healthy container
	conf := Conf{}
	conf.Init()
	warnOnly := true
	conf.Docker.WarnOnly = &warnOnly
	sourceConf := conf.Docker
	sourceConf.Load(&conf)
	if *sourceConf.WarnOnly {
		t.Fatal("JSONMode should turn warnings_only off")
	}

	content := dockerList(containerStatus{"web", "running"}, containerStatus{"batch", "exited"}).
		getContent(nil, nil, *sourceConf.WarnOnly, sourceConf)
	result := decodeResult(t, content)
	if len(result.Rows) != 2 {
		t.Errorf("rows = %+v, want both containers", result.Rows)
	}
}

func TestTimeoutJSON(t *testing.T) {
	useJSONMode(t)

	// The timeout result of RunSources goes through RenderTable as well
	conf := Conf{}
	conf.Init()
	base := conf.CPU.ConfBase
	base.Load(&conf)
	result := decodeResult(t, RenderTable(GetTableWriter(base), "CPU Temp: "+utils.Warn("Timed out")))
	if result.Title != "CPU Temp" || result.StatusText != "Timed out" || statusString(result.Status) != StatusWarning {
		t.Errorf("timeout result = %+v", result)
	}
}
