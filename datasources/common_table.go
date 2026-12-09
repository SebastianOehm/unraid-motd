package datasources

import (
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
)

type TableConfig interface {
	GetBorder() bool
	GetTableWidth() int
}

func GetTableWriter(tableConf TableConfig) table.Writer {
	// Records the cells for JSON output, see RenderTable
	outputTable := &recordingWriter{Writer: table.NewWriter()}
	outputTable.SetStyle(table.StyleLight)
	outputTable.SetColumnConfigs([]table.ColumnConfig{
		{Number: 1, Align: text.AlignRight},
	})

	if tableConf.GetTableWidth() > 0 {
		outputTable.Style().Size = table.SizeOptions{
			WidthMin: tableConf.GetTableWidth(),
			WidthMax: tableConf.GetTableWidth(),
		}
	}

	outputTable.Style().Options.SeparateColumns = tableConf.GetBorder()
	outputTable.Style().Options.DrawBorder = tableConf.GetBorder()

	return outputTable
}

// RenderTable renders the table with its title, or returns its JSON in JSONMode
func RenderTable(outputTable table.Writer, title string) string {
	if JSONMode {
		return renderJSON(outputTable, title, 0)
	}
	if outputTable.Length() == 0 {
		outputTable.AppendRow([]interface{}{title})
		outputTable.SetColumnConfigs([]table.ColumnConfig{
			{Number: 1, Align: text.AlignLeft},
		})
	} else {
		outputTable.SetTitle(title)
	}

	return outputTable.Render()
}

// RenderTableOK is RenderTable for modules that check thresholds but leave healthy values uncolored (sysinfo):
// in JSONMode the module status is ok instead of null when no row is colored. The terminal output is the same.
func RenderTableOK(outputTable table.Writer, title string) string {
	if JSONMode {
		return renderJSON(outputTable, title, 1)
	}

	return RenderTable(outputTable, title)
}
