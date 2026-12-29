package datasources

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v2"
)

func TestCheckConfigClean(t *testing.T) {
	var conf Conf
	conf.Init()
	defaults, err := yaml.Marshal(&conf)
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		"defaults":      string(defaults),
		"empty":         "",
		"comments only": "# nothing\n",
		"null":          "~\n",
		"empty section": "vms:\n",
		"empty display": "global:\n  display: []\n",
		"null row":      "global:\n  display:\n    -\n    - [cpu]\n",
		"quoted":        "\"docker\":\n  'ignore': [a]\n",
		"CRLF":          "docker:\r\n  ignore: [a]\r\n",
		"values":        "docker:\n  ignore: [not_a_key]\nheader:\n  custom_text: unknown\n",
		"anchor holder": "x-common: &common {border: false}\ndocker:\n  <<: *common\n",
		"merged again":  "x: &a {warn: 1}\ncpu:\n  <<: *a\n  warn: 2\n",
		"two sections":  "cpu: {warn: 1}\ngpu: {warn: 1}\n",
	}
	for name, text := range tests {
		if got := CheckConfig(text); len(got) != 0 {
			t.Errorf("%s: unexpected warnings %q", name, got)
		}
	}
}

// Every module section takes the common options, which --dump-config leaves out when they are not set
func TestCheckConfigCommonOptions(t *testing.T) {
	var conf Conf
	conf.Init()
	var sections yaml.MapSlice
	defaults, err := yaml.Marshal(&conf)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(defaults, &sections); err != nil {
		t.Fatal(err)
	}
	if len(sections) != len(modules)+2 {
		t.Errorf("%d sections, want one per module, global and header", len(sections))
	}
	for _, section := range sections {
		name, _ := section.Key.(string)
		if name == "global" || name == "header" {
			continue
		}
		text := name + ":\n  warnings_only: true\n  table_width: 1\n  border: true\n  timeout: 1\n"
		if got := CheckConfig(text); len(got) != 0 {
			t.Errorf("%s: unexpected warnings %q", name, got)
		}
	}
}

func TestCheckConfigWarnings(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"top level", "networks:\n  show_ipv4: true\n", []string{`line 1: unknown key "networks", did you mean "network"?`}},
		{"no suggestion", "something: 1\n", []string{`line 1: unknown key "something"`}},
		{"global", "global:\n  diplay: []\n", []string{`line 2: unknown key "diplay" in global, did you mean "display"?`}},
		{"module", "docker:\n  ignore: []\n  warning_only: true\n", []string{`line 3: unknown key "warning_only" in docker, did you mean "warnings_only"?`}},
		{"inlined threshold", "cpu:\n  warm: 1\n", []string{`line 2: unknown key "warm" in cpu, did you mean "warn"?`}},
		{"option of another module", "vms:\n  check_health: true\n", []string{`line 2: unknown key "check_health" in vms`}},
		{"upper case", "Docker: {}\n", []string{`line 1: unknown key "Docker", did you mean "docker"?`}},
		{"flow style", "docker: {ignored: [a]}\n", []string{`line 1: unknown key "ignored" in docker, did you mean "ignore"?`}},
		{"CRLF", "docker:\r\n  ignores: [a]\r\n", []string{`line 2: unknown key "ignores" in docker, did you mean "ignore"?`}},
		{"modules", "global:\n  display:\n    - [dokcer, cpu]\n    - [network]\n    - [weather, \"\"]\n", []string{
			`line 3: unknown module "dokcer" in global.display, did you mean "docker"?`,
			`line 4: unknown module "network" in global.display, did you mean "networks"?`,
			`line 5: unknown module "weather" in global.display`,
			`line 5: unknown module "" in global.display`,
		}},
		{"same name twice", "global:\n  display:\n    - [foo, foo]\n    - [foo]\n", []string{
			`line 3: unknown module "foo" in global.display`,
			`line 4: unknown module "foo" in global.display`,
		}},
		{"alias used twice", "cpu: &limits\n  wrn: 1\ngpu: *limits\n", []string{
			`line 2: unknown key "wrn" in cpu, did you mean "warn"?`,
			`line 2: unknown key "wrn" in gpu, did you mean "warn"?`,
		}},
		{"merged keys", "x: &a {warn: 1, foo: 1}\ny: &b {bar: 1}\ncpu:\n  <<: [*a, *b]\n", []string{
			`line 1: unknown key "foo" in cpu`,
			`line 2: unknown key "bar" in cpu`,
		}},
		{"quoted merge key is a key", "cpu:\n  \"<<\": {warn: 1}\n", []string{`line 2: unknown key "<<" in cpu`}},
		{"control characters", "docker:\n  \"\\e[31mred\\nline\": 1\n", []string{`line 2: unknown key "\x1b[31mred\nline" in docker`}},
		{"section repeated", "network:\n  show_ipv6: true\nnetwork:\n  show_ipv6: false\n", []string{
			`line 3: "network" is already set in line 1, later values override earlier ones`,
		}},
		{"option repeated", "cpu:\n  warn: 1\n  \"warn\": 2\n  warn: 3\n", []string{
			`line 3: "warn" in cpu is already set in line 2, later values override earlier ones`,
			`line 4: "warn" in cpu is already set in line 2, later values override earlier ones`,
		}},
		{"both sections checked", "docker:\n  foo: 1\ndocker:\n  bar: 1\n", []string{
			`line 2: unknown key "foo" in docker`,
			`line 3: "docker" is already set in line 1, later values override earlier ones`,
			`line 4: unknown key "bar" in docker`,
		}},
		{"unknown key repeated", "foo: 1\nfoo: 2\n", []string{`line 1: unknown key "foo"`, `line 2: unknown key "foo"`}},
		{"first document only", "cpu: {}\n---\nfoo: 1\n", nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := parseConf(testCase.text); err != nil {
				t.Fatalf("not a valid config: %v", err)
			}
			if got := CheckConfig(testCase.text); !slices.Equal(got, testCase.want) {
				t.Errorf("got  %q\nwant %q", got, testCase.want)
			}
		})
	}
}

// An empty section is only reported when motd really drops a default
func TestCheckConfigEmptySections(t *testing.T) {
	tests := map[string][]string{
		"network:\n": {`line 1: "network" is empty, these options lose their default: show_ipv4`},
		"cpu:\n  # warn: 1\nnetwork: ~\n": {
			`line 1: "cpu" is empty, these options lose their default: crit, warn`,
			`line 3: "network" is empty, these options lose their default: show_ipv4`,
		},
		"cpu:\r\n":         {`line 1: "cpu" is empty, these options lose their default: crit, warn`},
		"network: {}\n":    nil,
		"x: &a\ngpu: *a\n": {`line 2: "gpu" is empty, these options lose their default: crit, show_processes, warn`},
		"system-drives:\n": {`line 1: "system-drives" is empty, these options lose their default: crit, warn, warnings_only`},
	}
	for text, want := range tests {
		if got := CheckConfig(text); !slices.Equal(got, want) {
			t.Errorf("%q:\ngot  %q\nwant %q", text, got, want)
		}
	}

	var defaults Conf
	defaults.Init()
	for name := range yamlFields(reflect.ValueOf(defaults)) {
		conf, err := parseConf(name + ":\n")
		if err != nil {
			t.Fatal(err)
		}
		before, _ := yaml.Marshal(&defaults)
		after, _ := yaml.Marshal(&conf)
		changed := string(before) != string(after)
		if got := CheckConfig(name + ":\n"); (len(got) == 1) != changed {
			t.Errorf("%s: config changed: %v, warnings %q", name, changed, got)
		}
	}
}

// The parser motd uses must treat repeated keys the way the warning says
func TestRepeatedKeysOverride(t *testing.T) {
	conf, err := parseConf("network:\n  show_ipv6: true\n  show_ipv4: true\nnetwork:\n  show_ipv6: false\n")
	if err != nil {
		t.Fatal(err)
	}
	if conf.Networks.IPv6 || !conf.Networks.IPv4 {
		t.Errorf("got IPv6 %v, IPv4 %v, want false, true", conf.Networks.IPv6, conf.Networks.IPv4)
	}
	// An empty section resets the options
	conf, err = parseConf("network:\n  show_ipv4: true\nnetwork:\n")
	if err != nil || conf.Networks.IPv4 {
		t.Errorf("empty section: IPv4 %v, %v", conf.Networks.IPv4, err)
	}
}

func TestCheckConfigUnreadable(t *testing.T) {
	got := CheckConfig("global: [")
	if len(got) != 1 || !strings.HasPrefix(got[0], "could not check for unknown keys and other mistakes") {
		t.Errorf("got %q", got)
	}
}
