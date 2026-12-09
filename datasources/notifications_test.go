package datasources

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	testNotifyEvent  = "Unraid Status"
	testNotifyNvidia = "Nvidia Driver"
)

var testNotifyNow = time.Unix(1_800_000_000, 0)

// writeNotify writes a notification file with the given mode
func writeNotify(t *testing.T, dir, name, content string, mode os.FileMode) {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func notifyContent(timestamp, event, subject, importance string) string {
	return "timestamp=" + timestamp + "\nevent=\"" + event + "\"\nsubject=\"" + subject +
		"\"\ndescription=\"desc\"\nimportance=\"" + importance + "\"\nlink=\"/Main\"\n"
}

func TestParseNotifyFile(t *testing.T) {
	dir := t.TempDir()
	content := "timestamp=1796195838\nevent=\"Nvidia Driver\"\nsubject=\"Say \\\"hi\\\" C:\\\\x\"\n" +
		"description=\"New driver\"\nimportance=\"normal\"\nlink=\"/Main\"\n"
	writeNotify(t, dir, "a.notify", content, 0o644)

	got, err := parseNotifyFile(filepath.Join(dir, "a.notify"))
	if err != nil {
		t.Fatal(err)
	}
	want := notification{Event: testNotifyNvidia, Subject: `Say "hi" C:\x`, Importance: "normal", Time: time.Unix(1796195838, 0)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseNotifyFileMissing(t *testing.T) {
	if _, err := parseNotifyFile(filepath.Join(t.TempDir(), "missing.notify")); err == nil {
		t.Error("expected an error for a missing file")
	}
}

func TestParseNotifyFileLongLine(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("x", 200_000)
	writeNotify(t, dir, "a.notify", "event=\"E\"\ndescription=\""+long+"\"\nsubject=\"S\"\n", 0o644)

	got, err := parseNotifyFile(filepath.Join(dir, "a.notify"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Event != "E" || got.Subject != "S" {
		t.Errorf("got %+v", got)
	}
}

func TestSanitizeText(t *testing.T) {
	tests := map[string]string{
		"plain":                 "plain",
		"\x1b[31mred\x1b[0m":    "[31mred[0m",
		"a\tb\x07c\x7fd\u009be": "abcde",
		"  Ümlaut → ok  ":       "Ümlaut → ok",
	}
	for in, want := range tests {
		if got := sanitizeText(in); got != want {
			t.Errorf("sanitizeText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDecodeNotifyValue(t *testing.T) {
	tests := map[string]string{
		`"quoted"`:      "quoted",
		`unquoted`:      "unquoted",
		`"a \"b\" c"`:   `a "b" c`,
		`"back\\slash"`: `back\slash`,
		`""`:            "",
	}
	for in, want := range tests {
		if got := decodeNotifyValue(in); got != want {
			t.Errorf("decodeNotifyValue(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadNotifyPath(t *testing.T) {
	dir := t.TempDir()
	withPath := filepath.Join(dir, "with.cfg")
	if err := os.WriteFile(withPath, []byte("[display]\ndate=\"%c\"\n[notify]\npath=\"/mnt/custom/notes\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	noKey := filepath.Join(dir, "nokey.cfg")
	if err := os.WriteFile(noKey, []byte("[notify]\nentity=\"1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := map[string]string{
		withPath:                       "/mnt/custom/notes",
		noKey:                          notifyDefaultPath,
		filepath.Join(dir, "none.cfg"): notifyDefaultPath,
	}
	for path, want := range tests {
		if got := readNotifyPath(path); got != want {
			t.Errorf("readNotifyPath(%s) = %q, want %q", path, got, want)
		}
	}
}

func TestReadUnreadNotifications(t *testing.T) {
	dir := t.TempDir()
	writeNotify(t, dir, "old.notify", notifyContent("1700000000", "Old", "old", "normal"), 0o644)
	writeNotify(t, dir, "new.notify", notifyContent("1700000100", "New", "new", "alert"), 0o644)
	writeNotify(t, dir, "hidden.notify", notifyContent("1700000200", "Hidden", "hidden", "alert"), 0o400)
	writeNotify(t, dir, "other.txt", notifyContent("1700000300", "Other", "other", "alert"), 0o644)
	writeNotify(t, dir, "nostamp.notify", "event=\"NoStamp\"\nimportance=\"warning\"\n", 0o644)
	mtime := time.Unix(1700000050, 0)
	if err := os.Chtimes(filepath.Join(dir, "nostamp.notify"), mtime, mtime); err != nil {
		t.Fatal(err)
	}

	list, err := readUnreadNotifications(dir)
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	for _, item := range list {
		events = append(events, item.Event)
	}
	if want := []string{"New", "NoStamp", "Old"}; !reflect.DeepEqual(events, want) {
		t.Errorf("events = %v, want %v", events, want)
	}
}

func TestReadUnreadNotificationsMissingDir(t *testing.T) {
	if _, err := readUnreadNotifications(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("expected an error for a missing directory")
	}
}

func TestFormatAge(t *testing.T) {
	tests := []struct {
		age  time.Duration
		want string
	}{
		{-time.Minute, "0s"},
		{45 * time.Second, "45s"},
		{5 * time.Minute, "5m"},
		{3*time.Hour + 59*time.Minute, "3h"},
		{50 * time.Hour, "2d"},
	}
	for _, tt := range tests {
		if got := formatAge(testNotifyNow.Add(-tt.age), testNotifyNow); got != tt.want {
			t.Errorf("formatAge(%s) = %q, want %q", tt.age, got, tt.want)
		}
	}
}

func notif(event, subject, importance string, ago time.Duration) notification {
	return notification{Event: event, Subject: subject, Importance: importance, Time: testNotifyNow.Add(-ago)}
}

func renderNotifyTest(list []notification, ignore []string, maxShown int, warnOnly bool) string {
	width := 60
	border := false

	return renderNotifications(list, ignore, maxShown, warnOnly, testNotifyNow, ConfBase{FixedTableWidth: &width, Border: &border})
}

func TestRenderNotifications(t *testing.T) {
	useNoColors(t)

	list := []notification{
		notif("Disk", "Disk 1 is hot", "alert", time.Hour),
		notif(testNotifyEvent, "Parity check finished", "normal", 2*time.Hour),
		notif("Docker", "Update ready", "warning", 3*24*time.Hour),
	}

	tests := []struct {
		name     string
		list     []notification
		ignore   []string
		maxShown int
		warnOnly bool
		want     []string
		notWant  []string
	}{
		{"all rows", list, nil, 5, false, []string{"Notifications: Critical", "Disk 1 is hot", "1h", "Parity check finished", "Update ready", "3d"}, []string{"more"}},
		{"warnings only hides normal", list, nil, 5, true, []string{"Notifications: Critical", "Disk 1 is hot", "Update ready"}, []string{"Parity"}},
		{"max shown", list, nil, 1, false, []string{"Disk 1 is hot", "+2 more"}, []string{"Parity", "Update ready"}},
		{"max shown zero", list, nil, 0, false, []string{"Notifications: Critical", "+3 more"}, []string{"Disk 1"}},
		{"ignore", list, []string{"Disk"}, 5, false, []string{"Notifications: Warning", "Update ready"}, []string{"Disk 1"}},
		{"only normal", list[1:2], nil, 5, false, []string{"Notifications: OK", "Parity check finished"}, nil},
		{"only normal warnings only", list[1:2], nil, 5, true, []string{"Notifications: OK"}, []string{"Parity", "none"}},
		{"empty", nil, nil, 5, false, []string{"Notifications: OK", "Unread", "none"}, nil},
		{"empty warnings only", nil, nil, 5, true, []string{"Notifications: OK"}, []string{"none"}},
		{"negative max shown", list, nil, -1, false, []string{"+3 more"}, []string{"Disk 1"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			got := renderNotifyTest(testCase.list, testCase.ignore, testCase.maxShown, testCase.warnOnly)
			for _, want := range testCase.want {
				if !strings.Contains(got, want) {
					t.Errorf("output lacks %q:\n%s", want, got)
				}
			}
			for _, notWant := range testCase.notWant {
				if strings.Contains(got, notWant) {
					t.Errorf("output contains %q:\n%s", notWant, got)
				}
			}
		})
	}
}

func TestConfNotificationsInit(t *testing.T) {
	var c ConfNotifications
	c.Init()
	if c.MaxShown != notifyDefaultMaxShown || c.Ignore == nil || len(c.Ignore) != 0 {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestConfInitSetsNotifications(t *testing.T) {
	var c Conf
	c.Init()
	if c.Notifications.MaxShown != notifyDefaultMaxShown {
		t.Errorf("Conf.Init did not init notifications: %+v", c.Notifications)
	}
	if _, ok := modules["notifications"]; !ok {
		t.Error("notifications module is not registered")
	}
}

func TestParseNotifyFileEmpty(t *testing.T) {
	dir := t.TempDir()
	writeNotify(t, dir, "a.notify", "garbage without equals\nimportance=\"alert\"\n", 0o644)

	if _, err := parseNotifyFile(filepath.Join(dir, "a.notify")); err == nil {
		t.Error("expected an error for a file without event and subject")
	}
}

func TestParseNotifyFileStripsPrefix(t *testing.T) {
	dir := t.TempDir()
	tests := map[string]string{
		"Notice [TOWER] - array health report [PASS]": "array health report [PASS]",
		"Warning [TOWER] - Cache disk is hot":         "Cache disk is hot",
		"Alert [My Server] - Disk 1 failed":           "Disk 1 failed",
		"Notice without host":                         "Notice without host",
		"Update [TOWER] - stays":                      "Update [TOWER] - stays",
	}
	for subject, want := range tests {
		writeNotify(t, dir, "a.notify", notifyContent("1700000000", "E", subject, "normal"), 0o644)
		got, err := parseNotifyFile(filepath.Join(dir, "a.notify"))
		if err != nil {
			t.Fatal(err)
		}
		if got.Subject != want {
			t.Errorf("subject %q = %q, want %q", subject, got.Subject, want)
		}
	}
}

func TestRenderNotificationsWrapsSubject(t *testing.T) {
	useNoColors(t)

	long := "Parity check finished with 0 errors after a very long run of many hours"
	list := []notification{notif("Unraid Parity check", long, "warning", time.Hour)}
	for _, border := range []bool{true, false} {
		width := 60
		got := renderNotifications(list, nil, 5, false, testNotifyNow, ConfBase{FixedTableWidth: &width, Border: &border})
		if strings.Contains(got, "≈") {
			t.Errorf("border %v: subject was cut off:\n%s", border, got)
		}
		if !strings.Contains(got, "many hours") {
			t.Errorf("border %v: subject end missing:\n%s", border, got)
		}
		for _, line := range strings.Split(strings.TrimRight(got, "\n"), "\n") {
			if n := len([]rune(line)); n > width {
				t.Errorf("border %v: line is %d wide: %q", border, n, line)
			}
		}
	}
}
