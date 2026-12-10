package datasources

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/shirou/gopsutil/v3/cpu"
)

const (
	osWindows       = "windows"
	unavailableText = "unavailable"
)

var errNoProcStat = errors.New("no /proc/stat")

// installFakeBin puts an executable shell script `name` with the given body first in PATH.
func installFakeBin(t *testing.T, name string, body string) {
	t.Helper()

	if runtime.GOOS == osWindows {
		t.Skip("fake shell scripts require a POSIX system")
	}

	dir := t.TempDir()
	script := "#!/bin/sh\n" + body + "\n"

	//nolint:gosec // the fake command must be executable
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatalf("writing fake %s: %v", name, err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// requireUnavailable checks that a module rendered "<title>: Unavailable" and returned
// a *ModuleNotAvailable named name, as --hide-unavailable and the JSON error need.
func requireUnavailable(t *testing.T, name string, title string, ret SourceReturn) {
	t.Helper()

	if !strings.Contains(ret.Content, title+": ") || !strings.Contains(ret.Content, "Unavailable") {
		t.Errorf("%s: content %q is not \"%s: Unavailable\"", name, ret.Content, title)
	}

	var mna *ModuleNotAvailable
	if !errors.As(ret.Error, &mna) {
		t.Fatalf("%s: error %v is not *ModuleNotAvailable", name, ret.Error)
	}

	if mna.Name != name {
		t.Errorf("%s: Name = %q", name, mna.Name)
	}

	if mna.ParentError == nil {
		t.Errorf("%s: ParentError is nil", name)
	}

	if _, ok := ret.Error.(UnavailableError); !ok {
		t.Errorf("%s: error does not implement UnavailableError", name)
	}
}

func runModule(run func(chan<- SourceReturn, *Conf), conf *Conf) SourceReturn {
	channel := make(chan SourceReturn, 1)
	run(channel, conf)

	return <-channel
}

func newTestConf() *Conf {
	conf := &Conf{}
	conf.Init()

	return conf
}

func TestUnavailableDockerModulesSetError(t *testing.T) {
	useNoColors(t)

	badDocker := "unix://" + filepath.Join(t.TempDir(), "missing.sock")

	t.Run("docker", func(t *testing.T) {
		t.Setenv("DOCKER_HOST", badDocker)
		requireUnavailable(t, "docker", "Docker", runModule(GetDocker, newTestConf()))
	})

	t.Run("compose", func(t *testing.T) {
		t.Setenv("DOCKER_HOST", badDocker)
		root := t.TempDir()
		stack := filepath.Join(root, "stack")
		if err := os.MkdirAll(stack, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stack, "compose.yaml"), []byte("services: {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		conf := newTestConf()
		conf.Compose.ProjectsPath = root
		requireUnavailable(t, "compose", "Compose", runModule(GetCompose, conf))
	})
}

func TestUnavailableModulesSetError(t *testing.T) {
	useNoColors(t)

	if runtime.GOOS == osWindows {
		t.Skip("modules read Linux interfaces")
	}

	t.Run("vms", func(t *testing.T) {
		installFakeBin(t, "virsh", "exit 1")
		requireUnavailable(t, "vms", "VMs", runModule(GetVMs, newTestConf()))
	})

	t.Run("ups", func(t *testing.T) {
		installFakeBin(t, "upsc", "echo 'Error: Driver not connected' >&2; exit 1")
		requireUnavailable(t, "ups", "UPS", runModule(GetUPS, newTestConf()))
	})

	t.Run("ups without status", func(t *testing.T) {
		installFakeBin(t, "upsc", "echo 'battery.charge: 100'")
		requireUnavailable(t, "ups", "UPS", runModule(GetUPS, newTestConf()))
	})

	t.Run("gpu", func(t *testing.T) {
		installFakeBin(t, "nvidia-smi", "exit 9")
		requireUnavailable(t, "gpu", "GPU", runModule(GetGPU, newTestConf()))
	})

	t.Run("cpu", func(t *testing.T) {
		// gopsutil reads sensors below HOST_SYS: an empty tree has none
		t.Setenv("HOST_SYS", t.TempDir())
		ret := runModule(GetCPUTemp, newTestConf())
		requireUnavailable(t, "cpu", "CPU Temp", ret)
	})

	t.Run("user-drives", func(t *testing.T) {
		// gopsutil reads the mount table below HOST_PROC: an empty tree has none
		t.Setenv("HOST_PROC", t.TempDir())
		requireUnavailable(t, "user-drives", "User Drives", runModule(GetUserDrives, newTestConf()))
	})

	t.Run("system-drives", func(t *testing.T) {
		t.Setenv("HOST_PROC", t.TempDir())
		requireUnavailable(t, "system-drives", "System Drives", runModule(GetSystemDrives, newTestConf()))
	})
}

func TestUnavailableJSONStatusText(t *testing.T) {
	useJSONMode(t)

	content, err := unavailable(testTableConf(), "UPS", "ups", errNoUPSStatus)
	if err == nil {
		t.Fatal("error is nil")
	}

	if !strings.Contains(content, `"title":"UPS"`) || !strings.Contains(content, `"status":"warning"`) ||
		!strings.Contains(content, `"status_text":"Unavailable"`) {
		t.Errorf("JSON = %s", content)
	}
}

func TestModuleNotAvailableNilParent(t *testing.T) {
	err := &ModuleNotAvailable{Name: "x"}
	if got := err.Error(); got != "module x is not available" {
		t.Errorf("Error() = %q", got)
	}
}

func TestProcessDriveGenericMissingMount(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone")

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("processDriveGeneric panicked: %v", r)
		}
	}()

	status, _, _, _, err := processDrive(newDrivesConf(), missing, "xfs", "w")
	if err == nil {
		t.Fatal("expected an error for a missing mount")
	}

	if status != "w" {
		t.Errorf("status = %q, want the previous status", status)
	}
}

func TestHiddenInterface(t *testing.T) {
	tests := map[string]bool{
		"lo":         true,
		"docker0":    true,
		"vnet0":      true,
		"br-1a2b3c":  true,
		"veth12ab":   true,
		"eth0":       false,
		"br0":        false,
		"bond0":      false,
		"wlo1":       false,
		"wg-local":   false,
		"vlan-local": false,
		"global0":    false,
		"vnet1":      false,
		"shim-br0":   false,
	}

	for name, want := range tests {
		if got := hiddenInterface(name); got != want {
			t.Errorf("hiddenInterface(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestParseVirshListSingleToken(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("parseVirshList panicked: %v", r)
		}
	}()

	out := " Id   Name   State\n----------------------\n 1    win11  running\n stray\n"
	vms := parseVirshList(out)
	if len(vms) != 1 || vms[0].Name != "win11" || vms[0].Status != "running" {
		t.Errorf("parseVirshList() = %#v", vms)
	}

	if name, state := splitVMRow(""); name != "" || state != "" {
		t.Errorf("splitVMRow(\"\") = %q, %q", name, state)
	}
}

func TestFormatCPUTimes(t *testing.T) {
	useNoColors(t)

	if got := formatCPUTimes(nil, nil); got != unavailableText {
		t.Errorf("no times = %q", got)
	}

	if got := formatCPUTimes([]cpu.TimesStat{{User: 1}}, errNoProcStat); got != unavailableText {
		t.Errorf("error = %q", got)
	}

	if got := formatCPUTimes([]cpu.TimesStat{{}}, nil); got != unavailableText {
		t.Errorf("zero total = %q", got)
	}

	times := []cpu.TimesStat{{User: 20, Nice: 10, System: 10, Idle: 50, Iowait: 5, Irq: 2, Softirq: 2, Steal: 1}}
	want := "Usr: 20.0% Sys: 10.0% IO: 5.0% Idle: 50.0%"
	if got := formatCPUTimes(times, nil); got != want {
		t.Errorf("formatCPUTimes() = %q, want %q", got, want)
	}
}

func TestParsePlgEntitiesBounded(t *testing.T) {
	// Each entity references the previous one ten times: unbounded, the last
	// would grow to 10^9 bytes
	var doc strings.Builder
	doc.WriteString(`<!DOCTYPE PLUGIN [` + "\n" + `<!ENTITY e0 "abcdefghij">` + "\n")
	for i := 1; i <= 9; i++ {
		ref := "&e" + string(rune('0'+i-1)) + ";"
		doc.WriteString(`<!ENTITY e` + string(rune('0'+i)) + ` "` + strings.Repeat(ref, 10) + `">` + "\n")
	}
	doc.WriteString(`<!ENTITY name "motd">` + "\n" + `<!ENTITY full "&name;-&e0;">` + "\n]>")

	entities := parsePlgEntities(doc.String())
	for name, value := range entities {
		if len(value) > updatesMaxEntityLen {
			t.Errorf("entity %s has %d bytes, cap is %d", name, len(value), updatesMaxEntityLen)
		}
	}

	if got := entities["full"]; got != "motd-abcdefghij" {
		t.Errorf("full = %q", got)
	}

	if got := entities["e2"]; len(got) != 1000 {
		t.Errorf("e2 has %d bytes, want 1000", len(got))
	}
}

func TestExpandPlgEntity(t *testing.T) {
	entities := map[string]string{"a": "x", "big": strings.Repeat("y", updatesMaxEntityLen)}

	if got, ok := expandPlgEntity("n", "1&a;2&unknown;3&n;", entities); !ok || got != "1x2&unknown;3&n;" {
		t.Errorf("expandPlgEntity() = %q, %v", got, ok)
	}

	if got, ok := expandPlgEntity("n", "&big;", entities); !ok || len(got) != updatesMaxEntityLen {
		t.Errorf("exactly at the cap: %d bytes, %v", len(got), ok)
	}

	if _, ok := expandPlgEntity("n", "&big;&a;", entities); ok {
		t.Error("over the cap by a reference was expanded")
	}

	if _, ok := expandPlgEntity("n", "&big;z", entities); ok {
		t.Error("over the cap by trailing text was expanded")
	}
}

func TestModuleTableWidthCapped(t *testing.T) {
	conf := newTestConf()
	conf.FixedTableWidth = 120
	wide, narrow := 100, 40
	conf.Docker.FixedTableWidth = &wide
	conf.Services.FixedTableWidth = &narrow
	conf.SetMaxWidth(80)

	if conf.FixedTableWidth != 80 {
		t.Errorf("global table_width = %d, want 80", conf.FixedTableWidth)
	}

	docker := conf.Docker
	docker.Load(conf)
	if got := docker.GetTableWidth(); got != 80 {
		t.Errorf("docker table_width = %d, want 80", got)
	}

	if wide != 100 {
		t.Errorf("the configured value changed to %d", wide)
	}

	services := conf.Services
	services.Load(conf)
	if got := services.GetTableWidth(); got != 40 {
		t.Errorf("services table_width = %d, want 40", got)
	}

	sysinfo := conf.SysInfo
	sysinfo.Load(conf)
	if got := sysinfo.GetTableWidth(); got != 80 {
		t.Errorf("sysinfo table_width = %d, want the global 80", got)
	}
}
