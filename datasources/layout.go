package datasources

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v2"
	yamlv3 "gopkg.in/yaml.v3"
)

// ErrLayoutNotEditable is returned when global.display cannot be replaced without touching the rest of the file
var ErrLayoutNotEditable = errors.New("cannot change the layout of this file automatically, edit global.display in the YAML")

// LayoutModule is a module that can be used in global.display
type LayoutModule struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

// LayoutModules lists all modules sorted by title
func LayoutModules() []LayoutModule {
	list := make([]LayoutModule, 0, len(modules))
	for name, def := range modules {
		list = append(list, LayoutModule{Name: name, Title: def.title})
	}
	slices.SortFunc(list, func(a, b LayoutModule) int { return strings.Compare(a.Title, b.Title) })

	return list
}

// ParseLayout returns the layout that applies for the config text. It is never nil.
func ParseLayout(text string) ([][]string, error) {
	conf, err := parseConf(text)
	if err != nil {
		return nil, err
	}

	return cleanLayout(conf.ColDef), nil
}

// SetLayout replaces global.display in the config text and leaves all other lines as they are.
// commentsRemoved reports whether comments between the replaced rows were lost.
func SetLayout(text string, display [][]string) (result string, commentsRemoved bool, err error) {
	before, err := parseConf(text)
	if err != nil {
		return "", false, err
	}
	display = cleanLayout(display)
	if sameLayout(before.ColDef, display) {
		return text, false, nil
	}

	var doc yamlv3.Node
	if err := yamlv3.Unmarshal([]byte(text), &doc); err != nil {
		return "", false, fmt.Errorf("%w: %w", ErrLayoutNotEditable, err)
	}
	edit, err := findLayout(&doc, strings.Count(text, "\n")+1)
	if err != nil {
		return "", false, err
	}
	result, removed := edit.apply(text, display)

	// The line based edit is only trusted when the real parser sees the new layout and no other change
	after, err := parseConf(result)
	if err != nil || !sameLayout(after.ColDef, display) {
		return "", false, ErrLayoutNotEditable
	}
	before.ColDef, after.ColDef = nil, nil
	if !reflect.DeepEqual(before, after) {
		return "", false, ErrLayoutNotEditable
	}
	// Anything behind a document marker is invisible to the parser
	for _, line := range removed {
		if strings.HasPrefix(line, "---") || strings.HasPrefix(line, "...") {
			return "", false, ErrLayoutNotEditable
		}
		commentsRemoved = commentsRemoved || hasComment(line)
	}

	return result, commentsRemoved, nil
}

func parseConf(text string) (conf Conf, err error) {
	conf.Init()
	if err := yaml.Unmarshal([]byte(text), &conf); err != nil {
		return conf, ParseError(err.Error())
	}

	return conf, nil
}

// cleanLayout drops empty rows, the result is never nil
func cleanLayout(display [][]string) [][]string {
	rows := make([][]string, 0, len(display))
	for _, row := range display {
		if len(row) > 0 {
			rows = append(rows, row)
		}
	}

	return rows
}

func sameLayout(first, second [][]string) bool {
	return slices.EqualFunc(first, second, slices.Equal[[]string])
}

// layoutEdit describes which lines are replaced by the new layout. Lines count from 0, end is exclusive.
type layoutEdit struct {
	start, end int
	// indent of the display key and of its rows
	keyIndent, rowIndent int
	// addGlobal writes a new global section around display
	addGlobal bool
	// keepKeyLine is set when the rows start below the display key, whose line may have a comment
	keepKeyLine bool
}

// findLayout locates global.display, or the place to insert it
func findLayout(doc *yamlv3.Node, lineCount int) (layoutEdit, error) {
	atEnd := layoutEdit{start: lineCount, end: lineCount, keyIndent: 2, rowIndent: 4, addGlobal: true}
	// Nothing but comments
	if len(doc.Content) == 0 || isNull(doc.Content[0]) {
		return atEnd, nil
	}
	root := doc.Content[0]
	if !isBlockMapping(root) {
		return layoutEdit{}, ErrLayoutNotEditable
	}
	globalKey, global, globalEnd := findKey(root, "global", lineCount)
	if globalKey == nil {
		return atEnd, nil
	}
	// Also refuses an empty "global:": it turns the other global options to zero, adding a key would change them
	if !isBlockMapping(global) {
		return layoutEdit{}, ErrLayoutNotEditable
	}
	keyIndent := global.Content[0].Column - 1
	displayKey, display, displayEnd := findKey(global, "display", globalEnd)
	if displayKey == nil {
		return layoutEdit{start: globalKey.Line, end: globalKey.Line, keyIndent: keyIndent, rowIndent: keyIndent + 2}, nil
	}
	edit := layoutEdit{start: displayKey.Line - 1, end: displayEnd, keyIndent: keyIndent, rowIndent: keyIndent + 2}
	if display.Kind == yamlv3.SequenceNode && display.Line > displayKey.Line {
		edit.keepKeyLine = true
		if display.Style&yamlv3.FlowStyle == 0 {
			edit.rowIndent = display.Column - 1
		}
	}

	return edit, nil
}

// findKey returns a key of a mapping, its value and the line (from 0) of the next key, or end for the last one
func findKey(mapping *yamlv3.Node, name string, end int) (key, value *yamlv3.Node, next int) {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value != name {
			continue
		}
		if index+2 < len(mapping.Content) {
			end = mapping.Content[index+2].Line - 1
		}

		return mapping.Content[index], mapping.Content[index+1], end
	}

	return nil, nil, end
}

func isNull(node *yamlv3.Node) bool {
	return node.Kind == yamlv3.ScalarNode && node.Tag == "!!null"
}

func isBlockMapping(node *yamlv3.Node) bool {
	return node.Kind == yamlv3.MappingNode && node.Style&yamlv3.FlowStyle == 0 && len(node.Content) > 0
}

// apply returns the new text and the lines that were removed from the old one
func (e layoutEdit) apply(text string, display [][]string) (result string, removed []string) {
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	start, end := min(e.start, len(lines)), min(e.end, len(lines))
	// Blank lines and comments behind the last row belong to what follows
	for end > start+1 && isBlankOrComment(lines[end-1]) {
		end--
	}
	if e.keepKeyLine && len(display) > 0 {
		start++
	}

	var out strings.Builder
	for _, line := range lines[:start] {
		out.WriteString(line)
	}
	if start > 0 && !strings.HasSuffix(lines[start-1], "\n") {
		out.WriteString(eol)
	}
	for _, line := range e.render(display) {
		out.WriteString(line + eol)
	}
	for _, line := range lines[end:] {
		out.WriteString(line)
	}

	return out.String(), lines[start:end]
}

// render returns the lines of the new layout without line endings
func (e layoutEdit) render(display [][]string) []string {
	var lines []string
	if e.addGlobal {
		lines = append(lines, "global:")
	}
	key := strings.Repeat(" ", e.keyIndent) + "display:"
	if len(display) == 0 {
		return append(lines, key+" []")
	}
	if !e.keepKeyLine {
		lines = append(lines, key)
	}
	for _, row := range display {
		names := make([]string, 0, len(row))
		for _, name := range row {
			names = append(names, quoteModule(name))
		}
		lines = append(lines, strings.Repeat(" ", e.rowIndent)+"- ["+strings.Join(names, ", ")+"]")
	}

	return lines
}

// quoteModule quotes unknown names, they can contain anything. A JSON string is valid YAML.
func quoteModule(name string) string {
	if _, known := modules[name]; known {
		return name
	}
	quoted, err := json.Marshal(name)
	if err != nil {
		return `""`
	}

	return string(quoted)
}

func isBlankOrComment(line string) bool {
	trimmed := strings.TrimSpace(line)

	return trimmed == "" || strings.HasPrefix(trimmed, "#")
}

func hasComment(line string) bool {
	return strings.HasPrefix(line, "#") || strings.Contains(line, " #") || strings.Contains(line, "\t#")
}
