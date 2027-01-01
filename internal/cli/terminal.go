package cli

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"strings"

	"github.com/go-hypercube/cli/internal/tui"
	"golang.org/x/term"
)

// interactive reports whether both supplied streams are real terminal handles.
func interactive(in io.Reader, out io.Writer) bool {
	input, ok := in.(*os.File)
	if !ok {
		return false
	}
	output, ok := out.(*os.File)
	return ok && term.IsTerminal(int(input.Fd())) && term.IsTerminal(int(output.Fd())) && os.Getenv("TERM") != "dumb"
}

// terminalWorkspace validates terminal options before acquiring terminal state.
func terminalWorkspace(ctx context.Context, args []string, in io.Reader, out io.Writer, createArgs []string) error {
	f := flag.NewFlagSet("tui", flag.ContinueOnError)
	f.SetOutput(out)
	project := f.String("project", ".", "project directory")
	motion := f.Bool("no-motion", false, "disable animated indicators")
	endpoint := f.String("inspect-url", "", "authorized Inspect mount URL")
	headers := f.String("inspect-headers-env", "HYPERCUBE_INSPECT_HEADERS", "environment variable containing authentication headers as JSON")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 {
		return errors.New("tui accepts flags only")
	}
	if !interactive(in, out) {
		return errors.New("tui requires interactive input and output terminals; use hypercube --help for ordinary commands")
	}
	explicit := false
	f.Visit(func(v *flag.Flag) {
		if v.Name == "project" {
			explicit = true
		}
	})
	return tui.Run(ctx, tui.Options{ProjectExplicit: explicit, Input: in, Output: out, Project: *project, NoMotion: *motion, InspectURL: *endpoint, InspectHeadersEnv: *headers, CreateArgs: createArgs, Execute: func(task context.Context, argv []string, writer io.Writer) error {
		return Run(task, argv, nil, writer, writer)
	}})
}

// needsWizard reports whether generation omitted an explicit required selection.
func needsWizard(args []string) bool {
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			return false
		}
	}
	for _, name := range []string{"module", "database", "cache", "queue", "storage"} {
		found := false
		for _, arg := range args {
			key, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
			if strings.HasPrefix(arg, "-") && key == name {
				found = true
				break
			}
		}
		if !found {
			return true
		}
	}
	return false
}
