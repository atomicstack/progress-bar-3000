package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"progress-bar-3000/internal/config"
)

// A document supplies display flags and worker definitions only. In particular
// it cannot change the socket, redirect output or install shell hooks.
type document struct {
	source   []byte
	initial  []string
	defaults string
	hasBars  bool
}

var sharedFlags = []string{"current", "ascii", "bg-char", "bg-style", "color-mode", "fps", "gradient-start", "gradient-end", "lerp", "style", "tint-animation", "max-rows", "stale-after", "hide-empty", "strict", "reduced-motion", "indeterminate", "linger"}

func loadDocument(cmd *cobra.Command, file string, specs *[]string) (document, error) {
	var doc document
	if file == "" {
		return doc, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return doc, fmt.Errorf("read config: %w", err)
	}
	doc.source = data
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(data, &fields); err != nil || fields == nil {
		return doc, fmt.Errorf("expected a JSON configuration object in %s", file)
	}
	if raw, ok := fields["bars"]; ok {
		delete(fields, "bars")
		if len(*specs) != 0 || cmd.Flags().Changed("phases") {
			return doc, fmt.Errorf("config bars conflict with --bar or --phases")
		}
		var bars []map[string]json.RawMessage
		if json.Unmarshal(raw, &bars) != nil || len(bars) == 0 {
			return doc, fmt.Errorf("bars must be a nonempty array of worker definitions")
		}
		doc.hasBars = true
		for i, b := range bars {
			var name string
			if json.Unmarshal(b["name"], &name) != nil || config.ValidateBarName(name) != nil {
				return doc, fmt.Errorf("bars[%d] requires a valid name", i)
			}
			delete(b, "name")
			*specs = append(*specs, name)
			if len(b) == 0 {
				continue
			}
			line, err := definition(name, b)
			if err != nil {
				return doc, fmt.Errorf("bars[%d]: %w", i, err)
			}
			doc.initial = append(doc.initial, line)
		}
	}
	if raw, ok := fields["defaults"]; ok {
		delete(fields, "defaults")
		var def map[string]json.RawMessage
		if json.Unmarshal(raw, &def) != nil || def == nil {
			return doc, fmt.Errorf("defaults must be a bar definition")
		}
		if len(def) > 0 {
			doc.defaults, err = definition("", def)
			if err != nil {
				return doc, err
			}
		}
	}
	for _, name := range append([]string{"total", "bar-sort", "pin-top", "pin-bottom", "complete-on", "format", "detail-format", "width"}, sharedFlags...) {
		key := strings.ReplaceAll(name, "-", "_")
		raw, ok := fields[key]
		if !ok {
			continue
		}
		delete(fields, key)
		flag := cmd.Flags().Lookup(name)
		if flag == nil {
			return doc, fmt.Errorf("unsupported config field %q", key)
		}
		if flag.Changed {
			continue
		}
		var values []string
		switch flag.Value.Type() {
		case "stringArray":
			if json.Unmarshal(raw, &values) != nil || values == nil {
				return doc, fmt.Errorf("%s must be a list of strings", key)
			}
			if len(values) == 0 && name == "detail-format" {
				values = []string{""}
			}
		case "string", "duration":
			var s string
			if name == "width" && len(raw) > 0 && raw[0] != '"' {
				s = string(raw)
			} else if string(raw) == "null" || json.Unmarshal(raw, &s) != nil {
				return doc, fmt.Errorf("%s must be a string", key)
			}
			values = []string{s}
		default:
			if flag.Value.Type() == "bool" && string(raw) != "true" && string(raw) != "false" {
				return doc, fmt.Errorf("%s must be a boolean", key)
			}
			values = []string{string(raw)}
		}
		for _, v := range values {
			if err := cmd.Flags().Set(name, v); err != nil {
				return doc, fmt.Errorf("config %s: %w", key, err)
			}
		}
	}
	for key := range fields {
		return doc, fmt.Errorf("unknown config field %q", key)
	}
	return doc, nil
}

func definition(name string, fields map[string]json.RawMessage) (string, error) {
	for _, key := range []string{"bar", "bar_index", "if_generation", "type"} {
		if _, ok := fields[key]; ok {
			return "", fmt.Errorf("bar definitions do not accept %q", key)
		}
	}
	fields["type"] = json.RawMessage(`"update"`)
	if name != "" {
		fields["bar"], _ = json.Marshal(name)
	}
	b, err := json.Marshal(fields)
	return string(b), err
}

// Keep the renderer and tmux presentation flags in sync, including explicit
// false and empty values. Only the options in this list can be forwarded.
func addSharedFlags(cmd *cobra.Command) {
	renderer := rendererCommand(nil)
	for _, key := range sharedFlags {
		cmd.Flags().AddFlag(renderer.Flags().Lookup(key))
	}
}

func forwardSharedFlags(cmd *cobra.Command) []string {
	var args []string
	for _, key := range sharedFlags {
		flag := cmd.Flags().Lookup(key)
		if flag.Changed {
			args = append(args, "--"+key+"="+flag.Value.String())
		}
	}
	if !cmd.Flags().Changed("tint-animation") {
		args = append(args, "--tint-animation=cycle")
	}
	return args
}

func (o tmuxStartOptions) rendererArgs(file string) []string {
	args := []string{"--total", strconv.Itoa(o.total), "--width", o.width, "--format", o.format, "--bar-sort", string(o.barSort)}
	for _, d := range o.details {
		args = append(args, "--detail-format", d)
	}
	if !o.doc.hasBars {
		for _, spec := range o.barSpecs {
			args = append(args, "--bar", spec)
		}
	}
	for _, name := range o.barPins.Top {
		args = append(args, "--pin-top", name)
	}
	for _, name := range o.barPins.Bottom {
		args = append(args, "--pin-bottom", name)
	}
	if o.completeOn != "" {
		args = append(args, "--complete-on", o.completeOn)
	}
	if file != "" {
		args = append(args, "--config", file)
	}
	if o.autoClose {
		args = append(args, "--tmux-auto-close")
	}
	return append(args, o.rendererFlags...)
}
