// Package cli implements the wrep command line interface.
package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"wrep/internal/backend"
	"wrep/internal/launcher"
	"wrep/internal/window"
)

const version = "0.2.0"

// openBackend is a variable so tests can substitute a fake compositor.
var openBackend = func(name string) (backend.Backend, error) {
	return backend.Open(name, os.Getenv)
}

// backendFlag registers --backend, defaulting to $WREP_BACKEND or "auto".
func backendFlag(fs *flag.FlagSet) *string {
	def := os.Getenv("WREP_BACKEND")
	if def == "" {
		def = backend.Auto
	}
	return fs.String("backend", def, "compositor backend: "+strings.Join(backend.Names(), ", ")+" (env WREP_BACKEND)")
}

// Main runs the CLI with os.Args[1:].
func Main(args []string) int {
	return Run(os.Stdout, os.Stderr, args)
}

// Run executes the CLI, writing normal output to stdout and errors to stderr.
func Run(stdout, stderr io.Writer, args []string) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "list":
		return cmdList(stdout, stderr, args[1:])
	case "switch":
		return cmdSwitch(stdout, stderr, args[1:])
	case "focus":
		return cmdFocus(stderr, args[1:])
	case "-h", "--help", "help":
		usage(stdout)
		return 0
	case "--version":
		fmt.Fprintf(stdout, "wrep %s\n", version)
		return 0
	default:
		fmt.Fprintf(stderr, "wrep: unknown command: %s\n", args[0])
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage: wrep <command> [options]

List and switch Wayland windows via a dmenu-compatible launcher.

commands:
  list     list open windows
  switch   pick a window in a launcher and focus it
  focus    focus a window by id

run "wrep <command> -h" for command options.
`)
}

func parseFormat(s string) (window.Format, error) {
	switch f := window.Format(s); f {
	case window.FormatShort, window.FormatFull:
		return f, nil
	default:
		return "", fmt.Errorf("invalid format %q (want short|full)", s)
	}
}

func cmdList(stdout, stderr io.Writer, args []string) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "output windows as JSON")
	includeAll := fs.Bool("all", false, "include hidden and empty-title windows")
	formatFlag := fs.String("format", string(window.FormatShort), "display format: short|full")
	backendName := backendFlag(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	format, err := parseFormat(*formatFlag)
	if err != nil {
		fmt.Fprintf(stderr, "wrep: %v\n", err)
		return 2
	}
	b, err := openBackend(*backendName)
	if err != nil {
		return fail(stderr, err)
	}
	windows, err := b.Windows()
	if err != nil {
		return fail(stderr, err)
	}
	windows = window.FilterListable(windows, *includeAll)
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(windows); err != nil {
			return fail(stderr, err)
		}
		return 0
	}
	for _, w := range windows {
		fmt.Fprintln(stdout, window.FormatLine(w, format, ""))
	}
	return 0
}

func cmdSwitch(stdout, stderr io.Writer, args []string) int {
	fs := flag.NewFlagSet("switch", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	launcherName := fs.String("launcher", launcher.DefaultLauncher, "launcher to use: "+strings.Join(launcher.Names(), ", "))
	prompt := fs.String("prompt", "Window> ", "launcher prompt")
	includeAll := fs.Bool("all", false, "include hidden and empty-title windows")
	formatFlag := fs.String("format", string(window.FormatShort), "display format: short|full")
	backendName := backendFlag(fs)
	icon := fs.Bool("icon", true, "show app icons (launchers that support them)")
	iconMapPath := fs.String("icon-map", "", "enable class-to-icon mapping via this 'class=icon' file plus built-in defaults (default: off, launcher icon theme lookup only)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	format, err := parseFormat(*formatFlag)
	if err != nil {
		fmt.Fprintf(stderr, "wrep: %v\n", err)
		return 2
	}
	var iconMap map[string]string
	if *iconMapPath != "" {
		iconMap, err = window.LoadIconMap(*iconMapPath)
		if err != nil {
			return fail(stderr, err)
		}
	}
	b, err := openBackend(*backendName)
	if err != nil {
		return fail(stderr, err)
	}
	windows, err := b.Windows()
	if err != nil {
		return fail(stderr, err)
	}
	withIcon := *icon && launcher.Launchers[*launcherName].SupportsIcon
	lines := make([]string, 0, len(windows))
	for _, w := range window.FilterListable(windows, *includeAll) {
		iconName := ""
		if withIcon {
			if iconMap != nil {
				// With a map configured, resolve through it (user map, then
				// built-in defaults).
				iconName = window.ResolveIcon(w.AppID, iconMap)
			} else {
				// Without a map, resolve via the app's .desktop Icon and
				// the XDG icon theme lookup; fall back to the class-derived
				// name and let the launcher's own lookup try.
				iconName = window.ResolveIconAuto(w.AppID)
			}
		}
		lines = append(lines, window.FormatLine(w, format, iconName))
	}
	selected, err := launcher.Select(*launcherName, lines, *prompt)
	if err != nil {
		return fail(stderr, err)
	}
	if selected == "" {
		return 0
	}
	if err := b.Focus(window.IDFromLine(selected)); err != nil {
		return fail(stderr, err)
	}
	return 0
}

func cmdFocus(stderr io.Writer, args []string) int {
	fs := flag.NewFlagSet("focus", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	backendName := backendFlag(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: wrep focus [--backend name] <id>")
		return 2
	}
	b, err := openBackend(*backendName)
	if err != nil {
		return fail(stderr, err)
	}
	if err := b.Focus(fs.Arg(0)); err != nil {
		return fail(stderr, err)
	}
	return 0
}

func fail(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "wrep: %v\n", err)
	return 1
}
