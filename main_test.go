package main

import (
	"testing"

	"github.com/SebastianOehm/unraid-motd/datasources"
)

func TestRenderWidth(t *testing.T) {
	tests := []struct {
		name           string
		forceFlagWidth bool
		allowNoTTY     bool
		termWidth      int
		termOK         bool
		flagWidth      int
		wantWidth      int
		wantOK         bool
	}{
		// --preview / --dump-config: always the flag width, terminal or not
		{name: "preview without terminal", forceFlagWidth: true, flagWidth: 120, wantWidth: 120, wantOK: true},
		{name: "preview in terminal ignores terminal width", forceFlagWidth: true, termWidth: 200, termOK: true, flagWidth: 120, wantWidth: 120, wantOK: true},
		{name: "preview default width", forceFlagWidth: true, wantWidth: 80, wantOK: true},
		{name: "preview negative width", forceFlagWidth: true, flagWidth: -5, wantWidth: 80, wantOK: true},
		{name: "preview in terminal default width", forceFlagWidth: true, termWidth: 200, termOK: true, wantWidth: 80, wantOK: true},
		{name: "preview with no-color", forceFlagWidth: true, allowNoTTY: true, termWidth: 200, termOK: true, flagWidth: 100, wantWidth: 100, wantOK: true},

		// --no-color
		{name: "no-color in terminal uses terminal width", allowNoTTY: true, termWidth: 132, termOK: true, flagWidth: 120, wantWidth: 132, wantOK: true},
		{name: "no-color in terminal without flag width", allowNoTTY: true, termWidth: 132, termOK: true, wantWidth: 132, wantOK: true},
		{name: "no-color without terminal uses flag width", allowNoTTY: true, flagWidth: 120, wantWidth: 120, wantOK: true},
		{name: "no-color without terminal default width", allowNoTTY: true, wantWidth: 80, wantOK: true},
		{name: "no-color without terminal negative width", allowNoTTY: true, flagWidth: -1, wantWidth: 80, wantOK: true},
		{name: "no-color when terminal size unknown falls back to flag width", allowNoTTY: true, flagWidth: 120, wantWidth: 120, wantOK: true},

		// plain run (also NO_COLOR env only): terminal required
		{name: "plain in terminal", termWidth: 100, termOK: true, wantWidth: 100, wantOK: true},
		{name: "plain in terminal ignores flag width", termWidth: 100, termOK: true, flagWidth: 120, wantWidth: 100, wantOK: true},
		{name: "plain without terminal renders nothing", flagWidth: 120, wantOK: false},
		{name: "plain without terminal and no flag width renders nothing", wantOK: false},
		{name: "plain with unknown terminal size renders nothing", flagWidth: 0, wantOK: false},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			gotWidth, gotOK := renderWidth(testCase.forceFlagWidth, testCase.allowNoTTY, testCase.termWidth, testCase.termOK, testCase.flagWidth)
			if gotOK != testCase.wantOK {
				t.Fatalf("ok = %v, want %v", gotOK, testCase.wantOK)
			}
			if gotWidth != testCase.wantWidth {
				t.Errorf("width = %d, want %d", gotWidth, testCase.wantWidth)
			}
		})
	}
}

// moduleJSON returns the JSON a module renders in JSONMode
func moduleJSON(title, status string) string {
	if status == "" {
		return `{"title":"` + title + `","status":null,"rows":[]}`
	}

	return `{"title":"` + title + `","status":"` + status + `","rows":[]}`
}

func TestBuildJSON(t *testing.T) {
	unavailable := &datasources.ModuleNotAvailable{Name: "ups", ParentError: datasources.ErrCommandFailed}
	outData := map[string]datasources.SourceReturn{
		"sysinfo":  {Content: moduleJSON("", "ok")},
		"docker":   {Content: moduleJSON("Docker", "critical")},
		"networks": {Content: moduleJSON("Networks", "")},
		// What an unavailable module returns: "UPS: Unavailable" plus a *ModuleNotAvailable
		"ups":    {Content: `{"title":"UPS","status":"warning","status_text":"Unavailable","rows":[]}`, Error: unavailable},
		"empty":  {Content: ""},
		"broken": {Content: "not json"},
	}
	order := []string{"sysinfo", "docker", "networks", "ups", "empty", "broken", "missing"}

	out := buildJSON(order, outData, false)
	if got := *out.Status; got != "critical" {
		t.Errorf("status = %s, want critical", got)
	}
	for _, name := range []string{"sysinfo", "docker", "networks", "ups"} {
		if _, ok := out.Modules[name]; !ok {
			t.Errorf("module %s missing", name)
		}
	}
	for _, name := range []string{"empty", "broken", "missing"} {
		if _, ok := out.Modules[name]; ok {
			t.Errorf("module %s should be left out", name)
		}
	}
	if got := out.Modules["ups"].StatusText; got != "Unavailable" {
		t.Errorf("ups status_text = %q", got)
	}
	if got := out.Modules["ups"].Error; got != unavailable.Error() {
		t.Errorf("ups error = %q", got)
	}
	if out.Modules["docker"].Error != "" {
		t.Error("docker should have no error")
	}

	hidden := buildJSON(order, outData, true)
	if _, ok := hidden.Modules["ups"]; ok {
		t.Error("hide-unavailable should drop ups")
	}

	// Only modules without a status: overall ok
	quiet := buildJSON([]string{"networks"}, outData, false)
	if got := *quiet.Status; got != "ok" {
		t.Errorf("status without module statuses = %s, want ok", got)
	}
}
