package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"charm.land/huh/v2"

	"github.com/go-hypercube/cli/internal/starter"
	"golang.org/x/mod/module"
)

// field describes one typed, editable argument.
type field struct {
	// Description explains this input without repeating shortcuts.
	Description string
	// ChoiceDescriptions explains each highlighted choice by its stable value.
	ChoiceDescriptions map[string]string
	// Label is the user-facing argument name.
	Label string
	// Flag is the CLI flag name; empty denotes a positional value.
	Flag string
	// Value contains the current explicit selection.
	Value string
	// Choices is a closed set selected with left/right keys.
	Choices []string
	// Required rejects an empty value.
	Required bool
	// Kind selects duration, positive integer, or JSON argument validation.
	Kind string
}

// operation defines one supported CLI action.
type operation struct {
	// Description explains the effects of selecting this operation.
	Description string
	// Name is the palette and form label.
	Name string
	// Args is the immutable command prefix.
	Args []string
	// Fields contains typed operation arguments.
	Fields []field
	// Destructive requires a second explicit confirmation.
	Destructive bool
	// LongRunning identifies work that normally remains active until stopped.
	LongRunning bool
}

// form retains edit position and the review-stage invocation.
type form struct {
	// History contains only previous visible steps, bounded by the field catalog.
	History []int
	// Defaults retains initial or explicitly prefilled advanced settings.
	Defaults map[int]string
	// CommandDetails selects the separate literal argv review.
	CommandDetails bool
	// ReviewOffset scrolls long review settings on small terminals.
	ReviewOffset int
	// Drafts retains unfinished inputs across Back navigation.
	Drafts map[int]string
	// Width and Height retain the parent layout when moving between questions.
	Width, Height int
	// Editor owns the current standard form control.
	Editor *huh.Form
	// Draft previews the current input without accepting it into argv.
	Draft string
	// Advanced exposes execution controls after an explicit customization choice.
	Advanced bool
	// AdvancedDecided records whether the defaults/customization decision was accepted.
	AdvancedDecided bool
	// Operation is the selected action and its editable arguments.
	Operation operation
	// Focus identifies the currently edited field.
	Focus int
	// Review freezes editing until the user confirms or returns to edit.
	Review bool
	// Args contains validated explicit argv at review time.
	Args []string
	// Error is a safe validation diagnostic.
	Error string
}

// textField constructs an optional textual CLI flag.
func textField(name, value string) field { return field{Label: name, Flag: name, Value: value} }

// durationField constructs an optional duration with a default.
func durationField(name, value string) field {
	f := textField(name, value)
	f.Kind = "duration"
	return f
}

// integerField constructs a positive integer CLI flag.
func integerField(name, value string) field {
	f := textField(name, value)
	f.Kind = "positive"
	return f
}

// choiceField constructs an explicit enum selection without an implicit default.
func choiceField(name string, choices ...string) field {
	return field{Label: name, Flag: name, Choices: choices, Required: true}
}

// operations returns every existing launcher and console action, without execution.
func operations() []operation {
	ns := func() field { return textField("namespace", "") }
	timeout := func() field { return durationField("timeout", "0s") }
	output := func() field {
		return field{Label: "json", Flag: "json", Value: "false", Choices: []string{"false", "true"}}
	}
	catalog := []operation{
		{Name: "Serve", Args: []string{"serve"}, Fields: []field{textField("addr", ""), timeout()}, LongRunning: true},
		{Name: "Routes", Args: []string{"routes"}, Fields: []field{output(), timeout()}},
		{Name: "Migrate status", Args: []string{"migrate", "status"}, Fields: []field{ns(), output(), timeout()}},
		{Name: "Migrate up", Args: []string{"migrate", "up"}, Fields: []field{ns(), timeout()}},
		{Name: "Migrate rollback", Args: []string{"migrate", "rollback"}, Fields: []field{ns(), integerField("steps", "1"), timeout()}, Destructive: true},
		{Name: "Migrate down", Args: []string{"migrate", "down"}, Fields: []field{ns(), timeout()}, Destructive: true},
		{Name: "Seed status", Args: []string{"seed", "status"}, Fields: []field{ns(), output(), timeout()}},
		{Name: "Seed run", Args: []string{"seed", "run"}, Fields: []field{ns(), textField("name", ""), {Label: "force", Flag: "force", Value: "false", Choices: []string{"false", "true"}}, timeout()}, Destructive: true},
		{Name: "Worker", Args: []string{"worker"}, Fields: []field{{Label: "queue", Flag: "queue", Required: true}, integerField("concurrency", "1"), durationField("job-timeout", "1m"), durationField("settlement-timeout", "5s"), timeout()}, LongRunning: true},
		{Name: "Command list", Args: []string{"command", "list"}, Fields: []field{ns(), output(), timeout()}},
		{Name: "Command run", Args: []string{"command", "run"}, Fields: []field{{Label: "name", Required: true}, ns(), timeout(), {Label: "arguments (JSON array)", Kind: "arguments", Value: "[]"}}},
		{Name: "Schedule list", Args: []string{"schedule", "list"}, Fields: []field{output(), timeout()}},
		{Name: "Schedule run", Args: []string{"schedule", "run"}, Fields: []field{timeout()}, LongRunning: true},
		{Name: "Outbox status", Args: []string{"outbox", "status"}, Fields: []field{textField("id", ""), output(), timeout()}},
		{Name: "Outbox relay", Args: []string{"outbox", "relay"}, Fields: []field{integerField("concurrency", "1"), durationField("publish-timeout", "10s"), durationField("storage-timeout", "5s"), durationField("lease-duration", "30s"), timeout()}, LongRunning: true},
		{Name: "Outbox retry", Args: []string{"outbox", "retry"}, Fields: []field{{Label: "record ID", Required: true}, timeout()}},
		{Name: "Outbox prune", Args: []string{"outbox", "prune"}, Fields: []field{durationField("older-than", "168h"), integerField("limit", "256"), timeout()}, Destructive: true},
		{Name: "Scaffold", Args: []string{"make"}, Fields: []field{{Label: "kind", Choices: []string{"migration", "seeder", "handler", "job", "command"}, Required: true}, {Label: "name", Required: true}}},
		{Name: "Create project", Args: []string{"new"}, Fields: []field{{Label: "directory", Required: true}, {Label: "module", Flag: "module", Required: true}, choiceField("database", "none", "sqlite", "postgres", "mysql"), choiceField("cache", "memory", "sql", "redis", "valkey"), choiceField("queue", "none", "memory", "sql", "redis", "valkey", "rabbitmq", "sqs"), choiceField("storage", "none", "local", "s3"), choiceField("outbox", "false", "true"), choiceField("inspect", "false", "true"), choiceField("inspect-store", "memory", "sql"), textField("framework-version", starter.FrameworkVersion), durationField("install-timeout", "5m")}},
	}
	for i := range catalog {
		describe(&catalog[i])
	}
	return catalog
}

// prepareForm clones an operation and appends launcher timeout controls.
func prepareForm(op operation) *form {
	op.Fields = append([]field(nil), op.Fields...)
	if len(op.Args) > 0 && op.Args[0] != "new" {
		op.Fields = append(op.Fields, durationField("build-timeout", "5m"), durationField("shutdown-timeout", "2m"))
	}
	describe(&op)
	f := &form{Operation: op}
	f.captureDefaults()
	fields := f.visibleFields()
	if len(fields) == 0 {
		f.Focus = len(op.Fields)
	} else {
		f.Focus = fields[0]
	}
	return f
}

// validateField validates a typed value before any process or file write.
func validateField(f field) error {
	if len(f.Value) > 64<<10 {
		return fmt.Errorf("%s exceeds 64 KiB", f.Label)
	}
	if f.Required && strings.TrimSpace(f.Value) == "" {
		return fmt.Errorf("%s requires an explicit value", f.Label)
	}
	if strings.ContainsRune(f.Value, 0) {
		return fmt.Errorf("%s contains a NUL character", f.Label)
	}
	if f.Value == "" {
		return nil
	}
	if len(f.Choices) > 0 {
		for _, c := range f.Choices {
			if f.Value == c {
				return nil
			}
		}
		return fmt.Errorf("choose a valid %s", f.Label)
	}
	switch f.Kind {
	case "duration":
		d, err := time.ParseDuration(f.Value)
		if err != nil || d < 0 || (d == 0 && f.Flag != "timeout") {
			return fmt.Errorf("%s requires a positive duration (timeout may be zero)", f.Label)
		}
	case "positive":
		n, err := strconv.Atoi(f.Value)
		if err != nil || n < 1 {
			return fmt.Errorf("%s requires a positive integer", f.Label)
		}
	case "arguments":
		var args []string
		if err := json.Unmarshal([]byte(f.Value), &args); err != nil || args == nil {
			return errors.New("arguments must be a JSON array of strings")
		}
		for _, arg := range args {
			if strings.ContainsRune(arg, 0) {
				return errors.New("arguments contain a NUL character")
			}
		}
	}
	return nil
}

// invocation produces explicit argv in the order expected by flag.FlagSet.
func (f *form) invocation(project string) ([]string, error) {
	values := map[string]string{}
	for _, field := range f.Operation.Fields {
		values[field.Label] = field.Value
	}
	for _, field := range f.Operation.Fields {
		if field.Flag == "inspect-store" && values["inspect"] != "true" {
			continue
		}
		if err := validateField(field); err != nil {
			return nil, err
		}
		values[field.Label] = field.Value
	}
	if f.Operation.Args[0] == "new" {
		if err := module.CheckPath(values["module"]); err != nil {
			return nil, errors.New("module must be a valid Go module path")
		}
		if values["outbox"] == "true" && (values["database"] == "none" || values["queue"] == "none") {
			return nil, errors.New("outbox requires a database and queue")
		}
		if values["cache"] == "sql" || values["queue"] == "sql" || values["inspect"] == "true" && values["inspect-store"] == "sql" {
			if values["database"] == "none" {
				return nil, errors.New("SQL selections require a database")
			}
		}
		if _, err := os.Stat(values["directory"]); err == nil {
			return nil, errors.New("destination already exists; choose a new directory")
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("inspect destination: %w", err)
		}
	}
	if f.Operation.Args[0] == "outbox" && f.Operation.Args[1] == "relay" {
		p, _ := time.ParseDuration(values["publish-timeout"])
		s, _ := time.ParseDuration(values["storage-timeout"])
		l, _ := time.ParseDuration(values["lease-duration"])
		if l <= p || (l-p)/2 <= s {
			return nil, errors.New("lease duration must exceed publish timeout plus twice the storage timeout")
		}
	}
	args := append([]string(nil), f.Operation.Args...)
	var flags, positional, extra, global []string
	for _, field := range f.Operation.Fields {
		if field.Flag == "inspect-store" && values["inspect"] != "true" {
			continue
		}
		if field.Kind == "arguments" {
			_ = json.Unmarshal([]byte(field.Value), &extra)
			continue
		}
		if field.Value == "" {
			continue
		}
		if field.Flag == "build-timeout" || field.Flag == "shutdown-timeout" {
			global = append(global, "--"+field.Flag, field.Value)
			continue
		}
		if field.Flag == "" {
			positional = append(positional, field.Value)
		} else {
			flags = append(flags, "--"+field.Flag+"="+field.Value)
		}
	}
	// command run and new consume a leading positional before their flags.
	if f.Operation.Args[0] == "command" && len(f.Operation.Args) > 1 && f.Operation.Args[1] == "run" || f.Operation.Args[0] == "new" || f.Operation.Args[0] == "make" {
		args = append(args, positional...)
		args = append(args, flags...)
	} else {
		args = append(args, flags...)
		args = append(args, positional...)
	}
	if f.Operation.Destructive && f.Operation.Args[0] == "outbox" {
		args = append(args, "--force")
	}
	if extra != nil {
		args = append(args, "--")
		args = append(args, extra...)
	}
	if f.Operation.Args[0] != "new" {
		global = append([]string{"--project", project}, global...)
		args = append(global, args...)
	}
	return args, nil
}

// prefillCreate copies launcher new arguments into wizard fields without writes.
func prefillCreate(f *form, args []string) {
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if !strings.HasPrefix(arg, "-") {
			f.Operation.Fields[0].Value = arg
			continue
		}
		name, value, has := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if !has {
			if name == "outbox" || name == "inspect" {
				value = "true"
			} else if len(args) > 0 {
				value = args[0]
				args = args[1:]
			}
		}
		for i := range f.Operation.Fields {
			if f.Operation.Fields[i].Flag == name {
				f.Operation.Fields[i].Value = value
			}
		}
	}
	f.captureDefaults()
}

// ErrProjectNotFound identifies ordinary startup outside a generated project.
var ErrProjectNotFound = errors.New("no generated project found")

// projectPath resolves an existing generated project without invoking bootstrap.
func projectPath(path string) (string, error) {
	directory, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(directory)
	if err != nil || !info.IsDir() {
		return "", errors.New("choose an existing project directory")
	}
	for {
		data, e := os.ReadFile(filepath.Join(directory, ".hypercube.json"))
		if e == nil {
			var manifest starter.Manifest
			if json.Unmarshal(data, &manifest) != nil || manifest.Version != 2 || manifest.Skeleton != 2 || !strings.HasPrefix(manifest.Entry, "./") || strings.Contains(manifest.Entry, "..") || strings.ContainsAny(manifest.Entry, "\\\x00") {
				return "", errors.New("unsupported or invalid project manifest")
			}
			return directory, nil
		}
		if !errors.Is(e, os.ErrNotExist) {
			return "", fmt.Errorf("read project manifest: %w", e)
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", ErrProjectNotFound
		}
		directory = parent
	}
}
