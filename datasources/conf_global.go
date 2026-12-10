package datasources

// ConfGlobal is the config struct for global settings
type ConfGlobal struct {
	// Hide fields which are deemed to be OK
	WarnOnly bool `yaml:"warnings_only"`
	// Define how data sources are displayed
	ColDef [][]string `yaml:"display,flow,omitempty"`
	// Padding between columns when using col_def
	ColPad int `yaml:"padding"`
	// Seconds a module may take before it is reported as timed out, 0 or less for no limit
	Timeout int `yaml:"timeout"`
	// Internal variables
	debug bool
	// maxWidth caps every table width when > 0, see SetMaxWidth
	maxWidth int

	FixedTableWidth int  `yaml:"table_width"`
	Border          bool `yaml:"border"`
}

// SetMaxWidth caps the global and every per-module table_width to the output width.
// It is not called for --dump-config, which shows the configured values.
func (c *ConfGlobal) SetMaxWidth(width int) {
	c.maxWidth = width
	if width > 0 && c.FixedTableWidth > width {
		c.FixedTableWidth = width
	}
}
