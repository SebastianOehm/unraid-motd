package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/alexflint/go-arg"
	"github.com/olekukonko/tablewriter"
	log "github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/writer"
	"gopkg.in/yaml.v2"

	"github.com/SebastianOehm/unraid-motd/datasources"
	"github.com/SebastianOehm/unraid-motd/utils"

	"github.com/arsham/figurine/figurine"
	"golang.org/x/term"
)

var defaultCfgPath = "/boot/config/plugins/motd/config.yaml"

var (
	errNegativePadding = errors.New("global.padding must not be negative")
	errLayoutNull      = errors.New("--set-layout: expected a list of rows, got null")
)

func makeTable(buf *strings.Builder, padding int) (table *tablewriter.Table) {
	table = tablewriter.NewWriter(buf)
	table.SetAutoWrapText(false)
	table.SetAutoFormatHeaders(false)
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.SetCenterSeparator("")
	table.SetColumnSeparator("")
	table.SetRowSeparator("")
	table.SetHeaderLine(false)
	table.SetBorder(false)
	table.SetTablePadding(strings.Repeat(" ", max(padding, 0)))
	table.SetNoWhiteSpace(true)

	return
}

func mapToTable(buf *strings.Builder, inStr map[string]string, colDef [][]string, padding int) {
	table := makeTable(buf, padding)
	var tmp []string
	// Render a new table every row for compact output
	for _, row := range colDef {
		// Just write block to buffer if it is alone
		if len(row) == 1 {
			a, ok := inStr[row[0]]
			// Skip invalid modules
			if !ok {
				continue
			}
			_, _ = fmt.Fprintln(buf, a)

			continue
		}
		tmp = nil
		for _, k := range row {
			a, ok := inStr[k]
			if !ok {
				continue
			}
			tmp = append(tmp, a)
		}
		table.Append(tmp)
		table.Render()
		// Remake table to avoid imbalanced output
		table = makeTable(buf, padding)
	}
}

// makePrintOrder flattens colDef (if present). If showOrder is defined as well, it is ignored.
func makePrintOrder(c *datasources.Conf) (printOrder []string) {
	// Flatten 2-dim input
	for _, row := range c.ColDef {
		printOrder = append(printOrder, row...)
	}

	return
}

var args struct {
	ConfigFile      string `arg:"-c,--config,env:CONFIG_FILE"             help:"Path to config yaml"`
	Debug           bool   `arg:"--debug,env:DEBUG"                       help:"Debug mode"`
	DumpConfig      bool   `arg:"--dump-config"                           help:"Dump config and exit"`
	HideUnavailable bool   `arg:"--hide-unavailable,env:HIDE_UNAVAILABLE" help:"Hide unavailable modules"`
	LogLevel        string `arg:"--log-level,env:LOG_LEVEL"               help:"Set log level"`
	NoColor         bool   `arg:"--no-color"                              help:"Print without colors; also renders when not in a terminal (width from --width)"`
	Preview         bool   `arg:"--preview"                               help:"Render output even without a terminal (for the settings page preview)"`
	Width           int    `arg:"--width"                                 help:"Width when not using the terminal size (--preview, or --no-color without a terminal; default 80)"`
	CheckConfig     bool   `arg:"--check-config"                          help:"Validate the config file and exit (exit code 1 on error)"`
	JSON            bool   `arg:"--json"                                  help:"Print the module results as JSON, also without a terminal"`
	Layout          bool   `arg:"--layout"                                help:"Print the modules and the layout of the config file as JSON (for the settings page)"`
	SetLayout       string `arg:"--set-layout"                            help:"Print the config file with a new layout, given as JSON list of rows, without writing it (for the settings page)"`
}

const defaultWidth = 80

// renderWidth decides the output width and whether to render at all.
//
// forceFlagWidth (--preview, --dump-config) always uses flagWidth, even in a terminal.
// allowNoTTY (--no-color) uses the terminal width when there is one, else flagWidth.
// Otherwise output needs a terminal; without one nothing is rendered.
// A flagWidth <= 0 means the default width.
func renderWidth(forceFlagWidth, allowNoTTY bool, termWidth int, termOK bool, flagWidth int) (width int, ok bool) {
	if !forceFlagWidth && termOK {
		return termWidth, true
	}
	if !forceFlagWidth && !allowNoTTY {
		return 0, false
	}
	if flagWidth <= 0 {
		return defaultWidth, true
	}

	return flagWidth, true
}

// terminalWidth returns the width of stdin's terminal; ok is false without a terminal or when the size is unknown.
func terminalWidth() (width int, ok bool) {
	if !term.IsTerminal(0) {
		return 0, false
	}
	width, _, err := term.GetSize(0)

	return width, err == nil
}

// writeBanner prints the figurine header, without colors if requested.
func writeBanner(text, font string) {
	if !utils.NoColors {
		if err := figurine.Write(os.Stdout, text, font); err != nil {
			log.Debug(err.Error())
		}

		return
	}
	var buf bytes.Buffer
	if err := figurine.Write(&buf, text, font); err != nil {
		log.Debug(err.Error())
	}
	fmt.Print(utils.StripANSI(buf.String()))
}

// printHeader prints the banner if the header is enabled
func printHeader(conf *datasources.Conf) {
	if !conf.Header.Show {
		return
	}
	text := conf.Header.CustomText
	if conf.Header.UseHostname {
		text, _ = os.Hostname()
	}

	writeBanner(text, conf.Header.Font)

	fmt.Println("")
}

// logSettings returns the log level and whether logs are printed (to stderr).
// --log-level sets the level and turns the output on, --debug turns it on with
// the debug level unless --log-level says otherwise. An unknown level falls back
// to the default and is reported in warning.
func logSettings(debug bool, level string) (logLevel log.Level, show bool, warning string) {
	logLevel = log.WarnLevel
	if debug {
		logLevel = log.DebugLevel
	}
	if level != "" {
		parsed, err := log.ParseLevel(level)
		if err != nil {
			warning = fmt.Sprintf("Unknown log level %s, using %s", level, logLevel.String())
		} else {
			logLevel = parsed
		}
	}

	return logLevel, debug || level != "", warning
}

func setupLogging() {
	logLevel, show, warning := logSettings(args.Debug, args.LogLevel)

	log.SetFormatter(&log.TextFormatter{DisableTimestamp: true, DisableColors: utils.NoColors})
	log.SetOutput(io.Discard)
	log.SetLevel(logLevel)
	if show {
		levels := make([]log.Level, 0)
		for _, lvl := range log.AllLevels {
			if logLevel >= lvl {
				levels = append(levels, lvl)
			}
		}
		log.AddHook(&writer.Hook{
			Writer:    os.Stderr,
			LogLevels: levels,
		})
	}
	if warning != "" {
		log.Warn(warning)
	}
}

func runModules(conf *datasources.Conf) {
	outOrder, outData := datasources.RunSources(makePrintOrder(conf), conf)
	outStr := make(map[string]string)
	// Wait and save results
	for _, source := range outOrder {
		sourceData, ok := outData[source]
		if !ok {
			continue
		}
		// Check if we should skip due to unavailable error
		if _, unOK := sourceData.Error.(datasources.UnavailableError); unOK && args.HideUnavailable {
			continue
		}
		if sourceData.Error != nil {
			log.Warnf("%s error: %v", source, sourceData.Error)
		}

		if sourceData.Content != "" {
			outStr[source] = sourceData.Content
		}
	}
	outBuf := &strings.Builder{}

	mapToTable(outBuf, outStr, conf.ColDef, conf.ColPad)

	fmt.Print(outBuf.String())

	// Show timing results
	if args.Debug {
		for _, k := range outOrder {
			log.Debugf("%s ran in: %s", k, outData[k].Time.String())
		}
	}
}

// jsonOutput is the document printed by --json
type jsonOutput struct {
	Hostname string                              `json:"hostname"`
	Time     string                              `json:"time"`
	Status   *string                             `json:"status"`
	Modules  map[string]datasources.ModuleResult `json:"modules"`
}

// buildJSON collects the module results. Modules render their JSON in JSONMode, see datasources.RenderTable.
func buildJSON(outOrder []string, outData map[string]datasources.SourceReturn, hideUnavailable bool) jsonOutput {
	out := jsonOutput{Modules: map[string]datasources.ModuleResult{}}
	worst := 0
	for _, source := range outOrder {
		sourceData, ok := outData[source]
		if !ok || sourceData.Content == "" {
			continue
		}
		if _, unOK := sourceData.Error.(datasources.UnavailableError); unOK && hideUnavailable {
			continue
		}
		var result datasources.ModuleResult
		if err := json.Unmarshal([]byte(sourceData.Content), &result); err != nil {
			log.Warnf("%s: no JSON result: %v", source, err)

			continue
		}
		if sourceData.Error != nil {
			log.Warnf("%s error: %v", source, sourceData.Error)
			result.Error = sourceData.Error.Error()
		}
		worst = max(worst, datasources.StatusSeverity(result.Status))
		out.Modules[source] = result
	}
	out.Status = datasources.StatusName(max(worst, 1))

	return out
}

// printJSON runs the modules and prints their results as JSON
func printJSON(conf *datasources.Conf) {
	outOrder, outData := datasources.RunSources(makePrintOrder(conf), conf)
	out := buildJSON(outOrder, outData, args.HideUnavailable)
	out.Hostname, _ = os.Hostname()
	out.Time = time.Now().Format(time.RFC3339)

	encoded, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		log.Errorf("JSON error: %v", err)

		return
	}
	fmt.Println(string(encoded))

	if args.Debug {
		for _, k := range outOrder {
			log.Debugf("%s ran in: %s", k, outData[k].Time.String())
		}
	}
}

// setOutputMode sets colors and JSON mode from the flags and NO_COLOR
func setOutputMode() {
	utils.NoColors = args.NoColor || os.Getenv("NO_COLOR") != ""
	if args.JSON {
		// Statuses are read from the colors, the JSON itself has none
		utils.NoColors = false
		datasources.JSONMode = true
	}
}

// checkConfig validates the config file, exiting with code 1 on error. Warnings do not change the exit code.
func checkConfig() {
	warnings, err := validateConfigFile(args.ConfigFile)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, warning := range warnings {
		_, _ = fmt.Fprintln(os.Stderr, "Warning: "+warning)
	}
	fmt.Println("OK")
}

// validateConfigFile reports a missing or unparsable config file and values motd cannot use. The warnings list
// unknown keys and module names, which motd ignores, and repeated keys.
func validateConfigFile(path string) (warnings []string, err error) {
	// A missing file is fine for a normal run (defaults apply), but not when asked to check it
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config file: %w", err)
	}
	conf, err := datasources.NewConfFromFile(path, false)
	if err != nil {
		return nil, err //nolint:wrapcheck // the error already names the file
	}
	if conf.ColPad < 0 {
		return nil, fmt.Errorf("%w, got %d", errNegativePadding, conf.ColPad)
	}

	return datasources.CheckConfig(string(raw)), nil
}

// layoutOutput is the document printed by --layout and --set-layout
type layoutOutput struct {
	Modules []datasources.LayoutModule `json:"modules"`
	Display [][]string                 `json:"display"`
	// Warnings lists unknown and repeated keys and unknown module names, see datasources.CheckConfig
	Warnings []string `json:"warnings,omitempty"`
	// Config is the new file content, only for --set-layout
	Config          *string `json:"config,omitempty"`
	CommentsRemoved bool    `json:"comments_removed,omitempty"`
}

// buildLayout reads the layout of a config file. With newLayout (JSON) it also returns the config text using
// that layout. The file itself is never written, a missing one counts as empty.
func buildLayout(path, newLayout string) (out layoutOutput, err error) {
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return out, fmt.Errorf("config file: %w", err)
	}
	text := string(raw)
	if newLayout != "" {
		var display [][]string
		if err := json.Unmarshal([]byte(newLayout), &display); err != nil {
			return out, fmt.Errorf("--set-layout: %w", err)
		}
		if display == nil {
			return out, errLayoutNull
		}
		text, out.CommentsRemoved, err = datasources.SetLayout(text, display)
		if err != nil {
			return out, err //nolint:wrapcheck // the message is shown on the settings page as it is
		}
		out.Config = &text
	}
	out.Modules = datasources.LayoutModules()
	out.Display, err = datasources.ParseLayout(text)
	if err != nil {
		return out, err //nolint:wrapcheck // the message is shown on the settings page as it is
	}
	out.Warnings = datasources.CheckConfig(text)

	return out, nil
}

// printLayout prints the result of buildLayout as JSON, exiting with code 1 on error
func printLayout() {
	out, err := buildLayout(args.ConfigFile, args.SetLayout)
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(out)
	}
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func main() {
	args.ConfigFile = defaultCfgPath
	arg.MustParse(&args)
	setOutputMode()
	setupLogging()

	// Validate the config only (used by the settings page)
	if args.CheckConfig {
		checkConfig()

		return
	}
	if args.Layout || args.SetLayout != "" {
		printLayout()

		return
	}

	termWidth, termOK := terminalWidth()
	width, ok := renderWidth(args.Preview || args.DumpConfig || args.JSON, args.NoColor, termWidth, termOK, args.Width)
	if !ok {
		return
	}

	var mainStart time.Time
	if args.Debug {
		mainStart = time.Now()
	}
	// Read config file
	conf, err := datasources.NewConfFromFile(args.ConfigFile, args.Debug)
	if err != nil {
		log.Warn(err)
	}

	if args.DumpConfig {
		log.Info("Dumping config")
		dumpConfig(&conf)

		return
	}

	// Dumping must show the configured values, so only clamp when rendering
	conf.SetMaxWidth(width)

	if args.JSON {
		printJSON(&conf)

		return
	}

	printHeader(&conf)
	runModules(&conf)

	// Show timing results
	if args.Debug {
		log.Debugf("main ran in: %s", time.Since(mainStart).String())
	}
}

func dumpConfig(c *datasources.Conf) {
	configDump, err := yaml.Marshal(c)
	if err != nil {
		log.Errorf("Config parse error: %v", err)

		return
	}
	fmt.Printf("%s\n", string(configDump))
}
