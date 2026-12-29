package datasources

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	yamlv3 "gopkg.in/yaml.v3"
)

// maxTypoDistance is the highest edit distance for a "did you mean" suggestion
const maxTypoDistance = 2

// CheckConfig returns a warning for every key and module name in the config text that motd does not know and
// therefore ignores, and for every known key that is repeated in the same section. The text must already be valid for motd, see NewConfFromFile. The keys come from the yaml tags
// of Conf, new options are known without changes here.
func CheckConfig(text string) []string {
	var doc yamlv3.Node
	if err := yamlv3.Unmarshal([]byte(text), &doc); err != nil {
		// The config itself is read by yaml.v2, do not report it as clean when only this parser rejects it
		return []string{fmt.Sprintf("could not check for unknown or repeated keys: %v", err)}
	}
	if len(doc.Content) == 0 {
		return nil
	}
	check := configCheck{}
	check.mapping(doc.Content[0], reflect.TypeOf(Conf{}), "")

	return check.result()
}

type configWarning struct {
	line int
	text string
}

type configCheck struct {
	warnings []configWarning
}

// result returns the warnings in file order. A mapping used by several aliases is only reported once.
func (c *configCheck) result() []string {
	slices.SortStableFunc(c.warnings, func(a, b configWarning) int { return a.line - b.line })
	var list []string
	for _, warning := range c.warnings {
		line := fmt.Sprintf("line %d: %s", warning.line, warning.text)
		if !slices.Contains(list, line) {
			list = append(list, line)
		}
	}

	return list
}

// unknown adds a warning. The name is quoted because it can contain anything, also terminal escape codes.
func (c *configCheck) unknown(node *yamlv3.Node, kind, section string, known []string) {
	text := fmt.Sprintf("unknown %s %q", kind, node.Value)
	if section != "" {
		text += " in " + section
	}
	if similar := suggest(node.Value, known); similar != "" {
		text += fmt.Sprintf(", did you mean %q?", similar)
	}
	c.warnings = append(c.warnings, configWarning{line: node.Line, text: text})
}

// repeated adds a warning for a key that motd reads again. A repeated section adds to the first one, but an empty one
// resets it, so the text only says what is true for both.
func (c *configCheck) repeated(name string, line int, section string, firstLine int) {
	text := fmt.Sprintf("%q", name)
	if section != "" {
		text += " in " + section
	}
	text += fmt.Sprintf(" is already set in line %d, later values override earlier ones", firstLine)
	c.warnings = append(c.warnings, configWarning{line: line, text: text})
}

// mapping checks the keys of a node that is read into the struct type target
func (c *configCheck) mapping(node *yamlv3.Node, target reflect.Type, section string) {
	node = resolveAlias(node)
	if node.Kind != yamlv3.MappingNode {
		return
	}
	fields := yamlFields(target)
	firstLines := make(map[string]int)
	for index := 0; index+1 < len(node.Content); index += 2 {
		key, value := resolveAlias(node.Content[index]), node.Content[index+1]
		if key.ShortTag() == "!!merge" {
			c.merge(value, target, section)

			continue
		}
		field, known := fields[key.Value]
		if firstLine, seen := firstLines[key.Value]; !seen {
			firstLines[key.Value] = node.Content[index].Line
		} else if known {
			c.repeated(key.Value, node.Content[index].Line, section, firstLine)
		}
		switch {
		case !known && value.Anchor != "":
			// Only holds values for aliases, they are checked where they are used
		case !known:
			c.unknown(key, "key", section, sortedKeys(fields))
		case section == "global" && key.Value == "display":
			c.display(value)
		case field.Kind() == reflect.Struct:
			c.mapping(value, field, key.Value)
		}
	}
}

// merge checks the value of a "<<" key: a mapping or a list of mappings
func (c *configCheck) merge(node *yamlv3.Node, target reflect.Type, section string) {
	node = resolveAlias(node)
	if node.Kind != yamlv3.SequenceNode {
		c.mapping(node, target, section)

		return
	}
	for _, item := range node.Content {
		c.mapping(item, target, section)
	}
}

// display checks the module names in the rows of global.display
func (c *configCheck) display(node *yamlv3.Node) {
	for _, row := range resolveAlias(node).Content {
		for _, item := range resolveAlias(row).Content {
			name := resolveAlias(item)
			if _, known := modules[name.Value]; !known {
				c.unknown(name, "module", "global.display", sortedKeys(modules))
			}
		}
	}
}

func resolveAlias(node *yamlv3.Node) *yamlv3.Node {
	for node.Kind == yamlv3.AliasNode {
		node = node.Alias
	}

	return node
}

// yamlFields returns the YAML keys of a struct type and the types of their values, including inlined structs
func yamlFields(target reflect.Type) map[string]reflect.Type {
	fields := make(map[string]reflect.Type)
	for index := range target.NumField() {
		field := target.Field(index)
		if !field.IsExported() {
			continue
		}
		name, options, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if slices.Contains(strings.Split(options, ","), "inline") {
			maps.Copy(fields, yamlFields(field.Type))

			continue
		}
		if name == "" {
			name = strings.ToLower(field.Name)
		}
		fields[name] = field.Type
	}

	return fields
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	return keys
}

// suggest returns the known name closest to a misspelled one, or "" if none is similar
func suggest(name string, known []string) string {
	best, bestDistance := "", maxTypoDistance+1
	for _, candidate := range known {
		if max(len(name), len(candidate))-min(len(name), len(candidate)) > maxTypoDistance {
			continue
		}
		distance := editDistance(strings.ToLower(name), candidate)
		if distance < bestDistance && 2*distance < len(name) {
			best, bestDistance = candidate, distance
		}
	}

	return best
}

// editDistance is the Levenshtein distance: the number of characters to insert, delete or replace
func editDistance(first, second string) int {
	row := make([]int, len(second)+1)
	for col := range row {
		row[col] = col
	}
	for i := range len(first) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(second) {
			cost := 1
			if first[i] == second[j] {
				cost = 0
			}
			diagonal, row[j+1] = row[j+1], min(row[j+1]+1, row[j]+1, diagonal+cost)
		}
	}

	return row[len(second)]
}
