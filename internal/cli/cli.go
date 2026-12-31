// Package cli implements the `punk` command-line tool for operators and developers.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/api"
	"github.com/vss-island/punk-records/internal/config"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/version"
)

// App holds I/O streams, environment lookup, and an optional HTTP client for testing.
type App struct {
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	Getenv     func(string) string
	HTTPClient *http.Client
}

// Run executes the punk CLI with the given arguments and returns a process exit code.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	app := &App{
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: stderr,
		Getenv: getenv,
	}
	return app.Run(ctx, args)
}

// Run executes the CLI command described by args.
func (a *App) Run(ctx context.Context, args []string) int {
	if a.Getenv == nil {
		a.Getenv = os.Getenv
	}
	if a.Stdin == nil {
		a.Stdin = strings.NewReader("")
	}
	if a.Stdout == nil {
		a.Stdout = io.Discard
	}
	if a.Stderr == nil {
		a.Stderr = io.Discard
	}

	if len(args) == 0 {
		a.printRootUsage(a.Stdout)
		return 0
	}

	var err error
	switch args[0] {
	case "-h", "--help", "help":
		a.printRootUsage(a.Stdout)
		return 0
	case "-version", "--version", "version":
		_, _ = fmt.Fprintln(a.Stdout, version.Format("punk"))
		return 0
	case "doctor":
		err = a.runDoctor(ctx, args[1:])
	case "init":
		err = a.runInit(args[1:])
	case "org":
		err = a.runOrg(ctx, args[1:])
	case "keys":
		err = a.runKeys(ctx, args[1:])
	case "search":
		err = a.runSearch(ctx, args[1:])
	case "store":
		err = a.runStore(ctx, args[1:])
	case "list":
		err = a.runList(ctx, args[1:])
	case "get":
		err = a.runGet(ctx, args[1:])
	case "attention":
		err = a.runAttention(ctx, args[1:])
	case "archive":
		err = a.runArchive(ctx, args[1:])
	case "review":
		err = a.runReview(ctx, args[1:])
	case "verify":
		err = a.runVerify(ctx, args[1:])
	case "export":
		err = a.runExport(ctx, args[1:])
	case "pull":
		err = a.runPull(ctx, args[1:])
	case "import":
		err = a.runImport(ctx, args[1:])
	case "reembed":
		err = a.runReembed(ctx, args[1:])
	default:
		_, _ = fmt.Fprintf(a.Stderr, "unknown command %q\n\n", args[0])
		a.printRootUsage(a.Stderr)
		return 2
	}

	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		printText(a.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func (a *App) printRootUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `punk — CLI for Punk Records

Usage:
  punk <command> [flags]

Commands:
  doctor      Verify punkd connectivity, auth, org context, and embeddings
  init        Generate MCP client config for Claude Code, Cursor, VS Code, Codex, or HTTP
  org         Manage org hierarchy (apply, show)
  keys        Create, list, and revoke named API keys
  search      Search facts using weighted upward cascade
  store       Store a new fact
  list        List active facts in a scope
  get         Show one fact by UUID, with its status and sources
  attention   List facts to verify, replace, or archive
  archive     Archive a fact by UUID
  review      List, approve, and reject facts that wait for review
  verify      Compare a fact's sources with a local checkout, and record that it still holds
  pull        Keep a local copy of the facts, and see what changed since the last time
  export      Export active facts to JSONL
  import      Import facts from JSONL, JSON, or YAML
  reembed     Make facts searchable again after punkd's embedding model changed
  version     Print version information

Environment defaults (overridable by flags):
  PUNK_URL        punkd base URL (default http://localhost:8080)
  PUNK_API_KEY    Bearer API key (optional)
  PUNK_COMPANY    Default company slug
  PUNK_TEAM       Default team slug
  PUNK_UNIT       Default unit slug
  PUNK_FUNCTION   Default function slug
  PUNK_USER       Default user provenance
  PUNK_SESSION_ID Default session ID
  PUNK_AGENT      Default agent name

Run "punk <command> --help" for command-specific flags.
`)
}

type commonFlags struct {
	url     string
	apiKey  string
	company string
	team    string
	unit    string
	fn      string
	user    string
	session string
	agent   string
}

func (a *App) bindCommonFlags(fs *flag.FlagSet, cf *commonFlags) {
	fs.StringVar(&cf.url, "url", "", "punkd base URL (default: PUNK_URL or http://localhost:8080)")
	fs.StringVar(&cf.apiKey, "api-key", "", "Bearer API key (default: PUNK_API_KEY)")
	fs.StringVar(&cf.company, "company", "", "Company slug (default: PUNK_COMPANY)")
	fs.StringVar(&cf.team, "team", "", "Team slug (default: PUNK_TEAM)")
	fs.StringVar(&cf.unit, "unit", "", "Unit slug (default: PUNK_UNIT)")
	fs.StringVar(&cf.fn, "function", "", "Function slug (default: PUNK_FUNCTION)")
	fs.StringVar(&cf.user, "user", "", "User provenance (default: PUNK_USER)")
	fs.StringVar(&cf.session, "session-id", "", "Session ID provenance (default: PUNK_SESSION_ID)")
	fs.StringVar(&cf.agent, "agent", "", "Agent provenance (default: PUNK_AGENT)")
}

// parseFlagsInterspersed parses flags anywhere in args (including after positional
// arguments) while respecting `--` as an explicit end-of-flags delimiter.
func parseFlagsInterspersed(fs *flag.FlagSet, args []string) error {
	var flagArgs, posArgs []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if len(arg) > 1 && arg[0] == '-' {
			flagArgs = append(flagArgs, arg)
			name := strings.TrimLeft(arg, "-")
			if name == "" || strings.Contains(name, "=") {
				continue
			}
			f := fs.Lookup(name)
			if f == nil {
				// Let fs.Parse report the unknown flag cleanly.
				continue
			}
			if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
				continue
			}
			if i+1 == len(args) {
				// Its value is missing, which fs.Parse reports, unless the "--"
				// added below follows and passes for the value.
				return fs.Parse(flagArgs)
			}
			i++
			flagArgs = append(flagArgs, args[i])
			continue
		}
		posArgs = append(posArgs, arg)
	}
	if len(posArgs) > 0 {
		flagArgs = append(flagArgs, "--")
		flagArgs = append(flagArgs, posArgs...)
	}
	return fs.Parse(flagArgs)
}

func requireNoPositionalArgs(fs *flag.FlagSet) error {
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument(s): %s", strings.Join(fs.Args(), " "))
	}
	return nil
}

// factIDArg returns the fact ID that must be the only positional argument of fs.
func factIDArg(fs *flag.FlagSet) (uuid.UUID, error) {
	if fs.NArg() != 1 {
		return uuid.Nil, fmt.Errorf("fact UUID is required: %s [flags] <fact-id>", fs.Name())
	}
	id, err := uuid.Parse(strings.TrimSpace(fs.Arg(0)))
	if err != nil {
		return uuid.Nil, fmt.Errorf("invalid fact UUID: %w", err)
	}
	return id, nil
}

func visitedFlags(fs *flag.FlagSet) map[string]bool {
	seen := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		seen[f.Name] = true
	})
	return seen
}

func (a *App) resolveClientAndContext(cf commonFlags) (*api.Client, config.MCPClientConfig, error) {
	envFn := func(key string) string {
		switch key {
		case "PUNK_URL":
			if strings.TrimSpace(cf.url) != "" {
				return cf.url
			}
		case "PUNK_API_KEY":
			if strings.TrimSpace(cf.apiKey) != "" {
				return cf.apiKey
			}
		}
		return a.Getenv(key)
	}
	cfg, err := config.ParseMCPClientConfig(envFn)
	if err != nil {
		return nil, config.MCPClientConfig{}, err
	}

	override := domain.CallerContext{
		CompanySlug:  strings.TrimSpace(cf.company),
		TeamSlug:     strings.TrimSpace(cf.team),
		UnitSlug:     strings.TrimSpace(cf.unit),
		FunctionSlug: strings.TrimSpace(cf.fn),
		User:         strings.TrimSpace(cf.user),
		SessionID:    strings.TrimSpace(cf.session),
		Agent:        strings.TrimSpace(cf.agent),
	}

	base := cfg.DefaultContext
	// Switching company via flag invalidates inherited org slugs from the previous company.
	if override.CompanySlug != "" && override.CompanySlug != base.CompanySlug {
		base.TeamSlug = ""
		base.UnitSlug = ""
		base.FunctionSlug = ""
	}
	// Overriding --team without --unit clears inherited PUNK_UNIT (team implies unit).
	if override.TeamSlug != "" && override.UnitSlug == "" {
		base.UnitSlug = ""
	}
	// Overriding --unit without --team clears inherited PUNK_TEAM to avoid team/unit conflicts.
	if override.UnitSlug != "" && override.TeamSlug == "" {
		base.TeamSlug = ""
	}

	cfg.DefaultContext = base.Merge(override)
	client := api.NewClient(cfg.ServerURL, cfg.APIKey, a.HTTPClient)
	return client, cfg, nil
}

func (a *App) newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	return fs
}

func writeIndentedJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func readInputFile(path string, stdin io.Reader) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(stdin)
	}
	return os.ReadFile(path)
}
