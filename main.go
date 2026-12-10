package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"text/tabwriter"

	"envdesk/internal/env"
)

var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		printUsage(os.Stdout)
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "envdesk:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out, errOut io.Writer) error {
	if len(args) == 0 {
		return serveLocal(ctx, ".", defaultPort, true, out, errOut)
	}
	command, args := args[0], args[1:]
	switch command {
	case "audit", "diff":
		dir, asJSON, err := directoryArgs(command, args, true)
		if err != nil {
			return err
		}
		if command == "diff" {
			matrix, err := env.Diff(dir)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(out, matrix)
			}
			printMatrix(out, matrix)
			return nil
		}
		report, err := env.Audit(dir, false)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(out, report)
		}
		printMatrix(out, report.Matrix)
		fmt.Fprintln(out, "\nExposure findings")
		if len(report.Findings) == 0 {
			fmt.Fprintln(out, "  None")
		}
		for _, finding := range report.Findings {
			fmt.Fprintln(out, " ", finding)
		}
		fmt.Fprintln(out, "\n.gitignore coverage")
		for _, status := range report.Ignore {
			if status.Exists || status.File == ".env" {
				result := "unignored"
				if status.Ignored {
					result = "ignored"
				}
				fmt.Fprintf(out, "  %s  %s\n", status.File, result)
			}
		}
		return nil
	case "sync", "ui":
		dir, _, err := directoryArgs(command, args, false)
		if err != nil {
			return err
		}
		if command == "ui" {
			return serveLocal(ctx, dir, defaultPort, true, out, errOut)
		}
		path, err := env.Sync(dir)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, path)
		return nil
	case "hook":
		flags := commandFlags(command)
		port := flags.Int("port", defaultPort, "loopback port")
		if err := flags.Parse(args); err != nil {
			return err
		}
		if flags.NArg() != 0 || *port < 0 || *port > 65535 {
			return fmt.Errorf("usage: envdesk hook [--port 0–65535]")
		}
		return serveLocal(ctx, "", *port, false, out, errOut)
	case "version":
		if len(args) > 0 {
			if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
				return flag.ErrHelp
			}
			return fmt.Errorf("usage: envdesk version")
		}
		fmt.Fprintf(out, "envdesk %s (%s) %s/%s | MIT\n", version, buildCommit(), runtime.GOOS, runtime.GOARCH)
		return nil
	case "help", "-h", "--help":
		return flag.ErrHelp
	default:
		return fmt.Errorf("unknown command %q (see envdesk --help)", command)
	}
}

func commandFlags(command string) *flag.FlagSet {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags
}

func directoryArgs(command string, args []string, supportsJSON bool) (string, bool, error) {
	flags := commandFlags(command)
	asJSON := new(bool)
	if supportsJSON {
		flags.BoolVar(asJSON, "json", false, "emit JSON")
	}
	dir := ""
	hasDir := len(args) > 0 && !strings.HasPrefix(args[0], "-")
	if hasDir {
		dir, args = args[0], args[1:]
	}
	if err := flags.Parse(args); err != nil {
		return "", false, err
	}
	if flags.NArg() > 1 || (hasDir && flags.NArg() > 0) {
		return "", false, fmt.Errorf("%s accepts one directory", command)
	}
	if flags.NArg() == 1 {
		dir = flags.Arg(0)
	}
	if dir == "" {
		dir = "."
	}
	return dir, *asJSON, nil
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func printMatrix(out io.Writer, matrix env.Matrix) {
	fmt.Fprintln(out, "Directory:", matrix.Directory)
	if len(matrix.Files) == 0 {
		fmt.Fprintln(out, "No .env files found.")
		return
	}
	fmt.Fprintln(out, "Reference:", matrix.Reference)
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "KEY\t"+strings.Join(matrix.Files, "\t"))
	for _, row := range matrix.Rows {
		fmt.Fprint(table, row.Key)
		for _, cell := range row.Cells {
			fmt.Fprint(table, "\t", cell.Status)
		}
		fmt.Fprintln(table)
	}
	table.Flush()
	fmt.Fprintf(out, "\nDrift (%d)\n", len(matrix.Drift))
	for _, change := range matrix.Drift {
		fmt.Fprintf(out, "  %s  %s  %s\n", change.Status, change.File, change.Key)
	}
}

func buildCommit() string {
	if commit == "unknown" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" {
					return setting.Value
				}
			}
		}
	}
	return commit
}

func printUsage(out io.Writer) {
	fmt.Fprintln(out, `EnvDesk / local environment workbench

  envdesk                         Open the web workbench in your browser
  envdesk audit [dir] [--json]     Inspect keys, secret signals, and .gitignore coverage
  envdesk diff [dir] [--json]      Compare keys across dotenv files
  envdesk sync [dir]              Generate a blank-valued .env.example
  envdesk hook [--port 4950]       Receive local webhooks and log each capture
  envdesk ui [dir]                Open the workbench for a specific directory
  envdesk version                 Print build information`)
}
