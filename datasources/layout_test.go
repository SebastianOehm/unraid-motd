package datasources

import (
	"errors"
	"strings"
	"testing"
)

// Tests without display use [sysinfo], [docker, vms]
var setLayoutTests = []struct {
	name         string
	text         string
	display      [][]string
	want         string
	wantComments bool
}{
	{
		name: "block rows, everything else untouched",
		text: "# my config\nglobal:\n  warnings_only: false   # all\n  display:  # rows\n    - [cpu]\n    - [docker, cpu]\n\n  # space\n  padding: 2\n\ncpu:\n    warn: 60\n",
		want: "# my config\nglobal:\n  warnings_only: false   # all\n  display:  # rows\n    - [sysinfo]\n    - [docker, vms]\n\n  # space\n  padding: 2\n\ncpu:\n    warn: 60\n",
	},
	{
		name: "display is the last key",
		text: "cpu:\n  warn: 60\nglobal:\n  display:\n    - [cpu]\n    # - [ups]\n",
		want: "cpu:\n  warn: 60\nglobal:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n    # - [ups]\n",
	},
	{
		name: "next section keeps its comment",
		text: "global:\n  display:\n    - [cpu]\n# CPU\ncpu:\n  warn: 60\n",
		want: "global:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n# CPU\ncpu:\n  warn: 60\n",
	},
	{
		name:         "comments between rows are reported",
		text:         "global:\n  display:\n    - [cpu] # temps\n    # - [ups]\n    - [docker]\n",
		want:         "global:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n",
		wantComments: true,
	},
	{
		name: "nested block rows",
		text: "global:\n  display:\n  - - cpu\n    - docker\n  - - ups\n  border: false\n",
		want: "global:\n  display:\n  - [sysinfo]\n  - [docker, vms]\n  border: false\n",
	},
	{
		name: "flow on one line",
		text: "global:\n    display: [[cpu], [docker]]\n    border: false\n",
		want: "global:\n    display:\n      - [sysinfo]\n      - [docker, vms]\n    border: false\n",
	},
	{
		name: "flow on several lines",
		text: "global:\n  display: [\n    [cpu],\n    [docker]\n  ]\n  border: false\n",
		want: "global:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n  border: false\n",
	},
	{
		name: "global without display",
		text: "global:\n  # frame\n  border: false\n",
		want: "global:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n  # frame\n  border: false\n",
	},
	{
		name: "empty display",
		text: "global:\n  display:\n  border: false\n",
		want: "global:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n  border: false\n",
	},
	{
		name: "no global, no final line break",
		text: "cpu:\n  warn: 60",
		want: "cpu:\n  warn: 60\nglobal:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n",
	},
	{
		name: "no final line break",
		text: "global:\n  display:\n    - [cpu]",
		want: "global:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n",
	},
	{name: "empty file", text: "", want: "global:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n"},
	{name: "only comments", text: "# todo\n", want: "# todo\nglobal:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n"},
	{
		name: "document start",
		text: "---\nglobal:\n  display:\n    - [cpu]\n",
		want: "---\nglobal:\n  display:\n    - [sysinfo]\n    - [docker, vms]\n",
	},
	{
		name: "CRLF",
		text: "global:\r\n  display:\r\n    - [cpu]\r\n  border: false\r\n",
		want: "global:\r\n  display:\r\n    - [sysinfo]\r\n    - [docker, vms]\r\n  border: false\r\n",
	},
	{
		name:    "unchanged layout keeps its style and comments",
		text:    "global:\n  display: [[cpu], [docker]] # mine\n",
		display: [][]string{{"cpu"}, {}, {"docker"}},
		want:    "global:\n  display: [[cpu], [docker]] # mine\n",
	},
	{
		name:    "no modules",
		text:    "global:\n  display:\n    - [cpu]\n  border: false\n",
		display: [][]string{},
		want:    "global:\n  display: []\n  border: false\n",
	},
	{
		name:    "unknown and repeated names",
		text:    "global:\n  display:\n    - [cpu]\n",
		display: [][]string{{"cpu", "cpu"}, {"true", "null", "a: b # \"c\"", "ä'\n"}},
		want:    "global:\n  display:\n    - [cpu, cpu]\n    - [\"true\", \"null\", \"a: b # \\\"c\\\"\", \"ä'\\n\"]\n",
	},
}

func TestSetLayout(t *testing.T) {
	display := [][]string{{"sysinfo"}, {"docker", "vms"}}
	for _, testCase := range setLayoutTests {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.display == nil {
				testCase.display = display
			}
			got, comments, err := SetLayout(testCase.text, testCase.display)
			if err != nil {
				t.Fatal(err)
			}
			if got != testCase.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, testCase.want)
			}
			if comments != testCase.wantComments {
				t.Errorf("commentsRemoved = %v, want %v", comments, testCase.wantComments)
			}
		})
	}
}

func TestSetLayoutNotEditable(t *testing.T) {
	tests := map[string]string{
		"flow global":              "global: {display: [[cpu]]}\n",
		"flow document":            "{global: {border: false}}\n",
		"global alias":             "x: &g\n  border: false\nglobal: *g\n",
		"anchor used elsewhere":    "global:\n  display: &rows\n    - &names [cpu]\ndocker:\n  ignore: *names\n",
		"second document":          "global:\n  display:\n    - [cpu]\n---\nfoo: bar\n",
		"second document appended": "cpu:\n  warn: 60\n---\nfoo: bar\n",
		"empty global":             "global:\ncpu:\n  warn: 60\n",
		"explicit null global":     "global: ~\n",
	}
	for name, text := range tests {
		t.Run(name, func(t *testing.T) {
			got, _, err := SetLayout(text, [][]string{{"docker"}})
			if !errors.Is(err, ErrLayoutNotEditable) {
				t.Errorf("err = %v, result:\n%s", err, got)
			}
			if got != "" {
				t.Errorf("a failed edit must not return text, got %q", got)
			}
		})
	}
}

func TestLayoutInvalidYAML(t *testing.T) {
	const text = "global:\n  display: [cpu\n"
	if _, err := ParseLayout(text); err == nil {
		t.Error("ParseLayout: expected an error")
	}
	if _, _, err := SetLayout(text, [][]string{{"cpu"}}); err == nil {
		t.Error("SetLayout: expected an error")
	}
}

func TestParseLayout(t *testing.T) {
	var defaults Conf
	defaults.Init()
	tests := map[string]struct {
		text string
		want [][]string
	}{
		"defaults":     {"cpu:\n  warn: 60\n", defaults.ColDef},
		"empty rows":   {"global:\n  display: [[], [cpu], []]\n", [][]string{{"cpu"}}},
		"empty list":   {"global:\n  display: []\n", [][]string{}},
		"unknown name": {"global:\n  display: [[nope, cpu]]\n", [][]string{{"nope", "cpu"}}},
	}
	for name, testCase := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ParseLayout(testCase.text)
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || !sameLayout(got, testCase.want) {
				t.Errorf("got %#v, want %#v", got, testCase.want)
			}
		})
	}
}

func TestLayoutModules(t *testing.T) {
	list := LayoutModules()
	if len(list) != len(modules) {
		t.Fatalf("%d modules, want %d", len(list), len(modules))
	}
	for i, module := range list {
		if module.Title == "" {
			t.Errorf("%s has no title", module.Name)
		}
		if i > 0 && strings.Compare(list[i-1].Title, module.Title) > 0 {
			t.Errorf("%s is not sorted", module.Name)
		}
	}
}
