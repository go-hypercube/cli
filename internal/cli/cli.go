// Package cli implements generation and project process ownership.
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-hypercube/cli/internal/starter"
)

// Run handles tool commands or forwards project commands to a fresh binary.
func Run(ctx context.Context, args []string, in io.Reader, out, diagnostics io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		_, err := fmt.Fprintln(out, "hypercube new <directory> --module <module> --database <driver> --cache <driver> --queue <driver> --storage <driver> [--outbox]\nhypercube [--project <directory>] [--shutdown-timeout 2m] [--build-timeout 5m] <serve|migrate|seed|worker|outbox|routes|command|schedule> [arguments]\nProject commands accept --help. new uses a wizard when input is a terminal.")
		return err
	}
	if args[0] == "new" {
		return create(ctx, args[1:], in, out)
	}
	f := flag.NewFlagSet("hypercube", flag.ContinueOnError)
	f.SetOutput(diagnostics)
	project := f.String("project", ".", "project directory")
	grace := f.Duration("shutdown-timeout", 2*time.Minute, "child shutdown grace")
	buildTimeout := f.Duration("build-timeout", 5*time.Minute, "build deadline")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	args = f.Args()
	if len(args) == 0 {
		return errors.New("project command required")
	}
	if *grace <= 0 || *buildTimeout <= 0 {
		return errors.New("timeouts must be positive")
	}
	switch args[0] {
	case "outbox", "make", "serve", "migrate", "seed", "worker", "routes", "command", "schedule":
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
	directory, manifest, err := discover(*project)
	if err != nil {
		return err
	}
	if args[0] == "make" {
		if len(args) != 3 {
			return errors.New("usage: hypercube make <migration|seeder|handler|job|command> <name>")
		}
		path, e := starter.Scaffold(directory, manifest, args[1], args[2])
		if e != nil {
			return e
		}
		_, e = fmt.Fprintln(out, "Created", path)
		if e != nil {
			return e
		}
		if args[1] == "handler" {
			_, e = fmt.Fprintf(out, "Mount in routes/web.go or routes/api.go: r.Get(\"<path>\", handlers.%s) (choose method and path)\n", args[2])
		}
		return e
	}
	temp, err := os.MkdirTemp("", "hypercube-build-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(temp) }()
	binary := filepath.Join(temp, "app.exe")
	buildCtx, cancel := context.WithTimeout(ctx, *buildTimeout)
	command := exec.CommandContext(buildCtx, "go", "build", "-mod=readonly", "-o", binary, manifest.Entry)
	command.Dir = directory
	command.Stdout = diagnostics
	command.Stderr = diagnostics
	err = command.Run()
	cancel()
	if err != nil {
		return fmt.Errorf("build project: %w", err)
	}
	command = exec.Command(binary, args...)
	command.Dir = directory
	command.Stdin = in
	command.Stdout = out
	command.Stderr = diagnostics
	return launch(ctx, command, *grace)
}

// discover finds the closest project manifest, stopping at the filesystem root.
func discover(path string) (string, starter.Manifest, error) {
	directory, err := filepath.Abs(path)
	if err != nil {
		return "", starter.Manifest{}, err
	}
	for {
		file := filepath.Join(directory, ".hypercube.json")
		data, e := os.ReadFile(file)
		if e == nil {
			var m starter.Manifest
			if e = json.Unmarshal(data, &m); e != nil {
				return "", m, e
			}
			if m.Version != 2 || m.Skeleton != 2 || !strings.HasPrefix(m.Entry, "./") || strings.Contains(m.Entry, "..") || strings.ContainsAny(m.Entry, "\\\x00") {
				return "", m, errors.New("unsupported or invalid project manifest; regenerate with hypercube new")
			}
			return directory, m, nil
		}
		if !errors.Is(e, os.ErrNotExist) {
			return "", starter.Manifest{}, e
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", starter.Manifest{}, errors.New("no .hypercube.json found; run hypercube new first")
		}
		directory = parent
	}
}

// create collects explicit selections before touching the destination.
func create(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if input, ok := in.(*os.File); ok {
		stop := context.AfterFunc(ctx, func() { _ = input.Close() })
		defer stop()
	}
	f := flag.NewFlagSet("new", flag.ContinueOnError)
	f.SetOutput(out)
	var options starter.Options
	f.BoolVar(&options.Outbox, "outbox", false, "enable encrypted transactional outbox (requires SQL and queue)")
	f.StringVar(&options.Module, "module", "", "Go module path")
	f.StringVar(&options.Database, "database", "", "none, sqlite, postgres, mysql")
	f.StringVar(&options.Cache, "cache", "", "memory, sql, redis, valkey")
	f.StringVar(&options.Queue, "queue", "", "none, memory, sql, redis, valkey, rabbitmq, sqs")
	f.StringVar(&options.Storage, "storage", "", "none, local, s3")
	f.StringVar(&options.FrameworkVersion, "framework-version", starter.FrameworkVersion, "published framework revision with console support")
	installTimeout := f.Duration("install-timeout", 5*time.Minute, "dependency and verification deadline")
	// Accept the destination either before flags or after them.
	destination := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		destination = args[0]
		args = args[1:]
	}
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if destination == "" && f.NArg() == 1 {
		destination = f.Arg(0)
	} else if f.NArg() != 0 {
		return errors.New("exactly one destination required")
	}
	if destination == "" {
		return errors.New("destination required")
	}
	if *installTimeout <= 0 {
		return errors.New("install timeout must be positive")
	}
	terminal := false
	if file, ok := in.(*os.File); ok {
		if info, e := file.Stat(); e == nil {
			terminal = info.Mode()&os.ModeCharDevice != 0
		}
	}
	reader := bufio.NewReader(in)
	fields := []struct {
		name    string
		value   *string
		choices []string
	}{{"module", &options.Module, nil}, {"database", &options.Database, starter.Databases}, {"cache", &options.Cache, starter.Caches}, {"queue", &options.Queue, starter.Queues}, {"storage", &options.Storage, starter.Storages}}
	for _, field := range fields {
		if *field.value != "" {
			continue
		}
		if !terminal {
			return fmt.Errorf("--%s is required without a terminal", field.name)
		}
		if _, err := fmt.Fprintf(out, "%s %v: ", field.name, field.choices); err != nil {
			return err
		}
		line, e := reader.ReadString('\n')
		if e != nil {
			return fmt.Errorf("read %s: %w", field.name, e)
		}
		*field.value = strings.TrimSpace(line)
	}
	explicitOutbox := false
	f.Visit(func(flag *flag.Flag) {
		if flag.Name == "outbox" {
			explicitOutbox = true
		}
	})
	if terminal && !explicitOutbox && options.Database != "none" && options.Queue != "none" {
		if _, err := fmt.Fprint(out, "Enable transactional outbox? [y/N]: "); err != nil {
			return err
		}
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			options.Outbox = true
		case "", "n", "no":
		default:
			return errors.New("outbox choice must be yes or no")
		}
	}
	if err := starter.Generate(destination, options); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, "Generated project. Memory queues are process-local; local disks allow one process owner. Provision external services before use."); err != nil {
		return err
	}
	install, cancel := context.WithTimeout(ctx, *installTimeout)
	defer cancel()
	for _, args := range [][]string{{"mod", "tidy"}, {"build", "-o", filepath.Join(os.TempDir(), "unused"), "./cmd/app"}} {
		// Build into an invocation-owned temporary directory, never a shared path.
		temp, e := os.MkdirTemp("", "hypercube-verify-")
		if e != nil {
			return e
		}
		if args[0] == "build" {
			args[2] = filepath.Join(temp, "app")
		}
		command := exec.CommandContext(install, "go", args...)
		command.Dir = destination
		command.Stdout = out
		command.Stderr = out
		e = command.Run()
		_ = os.RemoveAll(temp)
		if e != nil {
			return fmt.Errorf("project preserved at %s; run go mod tidy and go build ./cmd/app there: %w", destination, e)
		}
	}
	_, err := fmt.Fprintf(out, "Ready: cd %s, then hypercube serve\n", strconv.Quote(destination))
	return err
}
