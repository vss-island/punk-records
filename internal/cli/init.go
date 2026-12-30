package cli

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/vss-island/punk-records/internal/config"
)

// clientConfig is what `punk init` writes into an MCP client's configuration.
type clientConfig struct {
	serverName    string // the client's name for the MCP server
	command       string // the punk-mcp binary
	mcp           config.MCPClientConfig
	includeAPIKey bool // write the key itself, not a placeholder
}

func (a *App) runInit(args []string) error {
	fs := a.newFlagSet("punk init")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	clientKind := fs.String("client", "cursor", "Target MCP client: claude, cursor, vscode, codex, http, or json")
	command := fs.String("command", "punk-mcp", "Path or name of the punk-mcp binary")
	name := fs.String("name", "punk-records", "MCP server name in client config")
	includeAPIKey := fs.Bool("include-api-key", false, "Embed the literal PUNK_API_KEY value in generated output (avoid committing secrets)")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	if err := requireNoPositionalArgs(fs); err != nil {
		return err
	}

	cc := clientConfig{
		serverName:    strings.TrimSpace(*name),
		command:       strings.TrimSpace(*command),
		includeAPIKey: *includeAPIKey,
	}
	if cc.serverName == "" {
		return errors.New("--name must not be empty")
	}
	if cc.command == "" {
		return errors.New("--command must not be empty")
	}
	_, cfg, err := a.resolveClientAndContext(cf)
	if err != nil {
		return err
	}
	cc.mcp = cfg
	if cc.includeAPIKey && cfg.APIKey != "" {
		_, _ = fmt.Fprintln(a.Stderr, "warning: output includes literal PUNK_API_KEY; do not commit this file to version control")
	}

	switch strings.ToLower(strings.TrimSpace(*clientKind)) {
	case "cursor", "antigravity", "json":
		return cc.writeJSON(a.Stdout)
	case "vscode":
		return cc.writeVSCode(a.Stdout)
	case "claude":
		return cc.writeClaudeCommand(a.Stdout)
	case "codex":
		return cc.writeCodexTOML(a.Stdout)
	case "http":
		return cc.writeHTTP(a.Stdout)
	default:
		return fmt.Errorf("unknown --client %q (supported: claude, cursor, vscode, codex, http, json)", *clientKind)
	}
}

const apiKeyPlaceholder = "<set PUNK_API_KEY or pass --include-api-key>"

// apiKey returns the key to write: empty if none is set, the key itself if the
// user asked for that, or else placeholder.
func (c clientConfig) apiKey(placeholder string) string {
	if c.mcp.APIKey == "" || c.includeAPIKey {
		return c.mcp.APIKey
	}
	return placeholder
}

// envVar is one environment variable for punk-mcp.
type envVar struct{ name, value string }

// env lists the variables punk-mcp needs, without those that are not set.
func (c clientConfig) env(apiKeyPlaceholder string) []envVar {
	caller := c.mcp.DefaultContext
	all := []envVar{
		{"PUNK_URL", c.mcp.ServerURL},
		{"PUNK_API_KEY", c.apiKey(apiKeyPlaceholder)},
		{"PUNK_COMPANY", caller.CompanySlug},
		{"PUNK_TEAM", caller.TeamSlug},
		{"PUNK_UNIT", caller.UnitSlug},
		{"PUNK_FUNCTION", caller.FunctionSlug},
		{"PUNK_USER", caller.User},
		{"PUNK_SESSION_ID", caller.SessionID},
		{"PUNK_AGENT", caller.Agent},
	}
	return slices.DeleteFunc(all, func(v envVar) bool { return v.value == "" })
}

func (c clientConfig) envMap(apiKeyPlaceholder string) map[string]string {
	m := make(map[string]string)
	for _, v := range c.env(apiKeyPlaceholder) {
		m[v.name] = v.value
	}
	return m
}

// writeJSON writes the mcpServers document that Cursor and most clients read.
func (c clientConfig) writeJSON(w io.Writer) error {
	return writeIndentedJSON(w, map[string]any{
		"mcpServers": map[string]any{
			c.serverName: map[string]any{
				"command": c.command,
				"env":     c.envMap(apiKeyPlaceholder),
			},
		},
	})
}

// writeVSCode writes VS Code's mcp.json, which prompts for the key.
func (c clientConfig) writeVSCode(w io.Writer) error {
	doc := map[string]any{
		"servers": map[string]any{
			c.serverName: map[string]any{
				"type":    "stdio",
				"command": c.command,
				"env":     c.envMap("${input:punkApiKey}"),
			},
		},
	}
	if c.mcp.APIKey != "" && !c.includeAPIKey {
		doc["inputs"] = []map[string]any{
			{
				"id":          "punkApiKey",
				"type":        "promptString",
				"description": "Punk Records API key",
				"password":    true,
			},
		}
	}
	return writeIndentedJSON(w, doc)
}

// writeClaudeCommand writes a `claude mcp add` shell command.
func (c clientConfig) writeClaudeCommand(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "claude mcp add %s", shellQuote(c.serverName))
	for _, v := range c.env("$PUNK_API_KEY") {
		if v.name == "PUNK_API_KEY" && !c.includeAPIKey {
			// In double quotes, so the shell fills the key in.
			b.WriteString(" \\\n  -e \"PUNK_API_KEY=$PUNK_API_KEY\"")
			continue
		}
		fmt.Fprintf(&b, " \\\n  -e %s", shellQuote(v.name+"="+v.value))
	}
	fmt.Fprintf(&b, " \\\n  -- %s\n", shellQuote(c.command))
	_, err := io.WriteString(w, b.String())
	return err
}

// writeCodexTOML writes a section of Codex's config.toml.
func (c clientConfig) writeCodexTOML(w io.Writer) error {
	key := formatTOMLKey(c.serverName)
	var b strings.Builder
	fmt.Fprintf(&b, "[mcp_servers.%s]\n", key)
	fmt.Fprintf(&b, "command = %q\n", c.command)
	// Codex gives up on a call after 60 seconds, before punk-mcp does.
	b.WriteString("tool_timeout_sec = 120\n\n")
	fmt.Fprintf(&b, "[mcp_servers.%s.env]\n", key)
	for _, v := range c.env(apiKeyPlaceholder) {
		fmt.Fprintf(&b, "%s = %q\n", v.name, v.value)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// writeHTTP writes an mcpServers document for a client that connects to punkd
// over HTTP, with the caller context in headers.
func (c clientConfig) writeHTTP(w io.Writer) error {
	caller := c.mcp.DefaultContext
	headers := map[string]string{
		"X-Punk-Company":    caller.CompanySlug,
		"X-Punk-Team":       caller.TeamSlug,
		"X-Punk-Unit":       caller.UnitSlug,
		"X-Punk-Function":   caller.FunctionSlug,
		"X-Punk-User":       caller.User,
		"X-Punk-Session-ID": caller.SessionID,
		"X-Punk-Agent":      caller.Agent,
	}
	if key := c.apiKey(apiKeyPlaceholder); key != "" {
		headers["Authorization"] = "Bearer " + key
	}
	maps.DeleteFunc(headers, func(_, v string) bool { return v == "" })
	entry := map[string]any{
		"type": "http",
		"url":  c.mcp.ServerURL + "/mcp",
	}
	if len(headers) > 0 {
		entry["headers"] = headers
	}
	return writeIndentedJSON(w, map[string]any{
		"mcpServers": map[string]any{
			c.serverName: entry,
		},
	})
}

func formatTOMLKey(k string) string {
	for i := range len(k) {
		c := k[i]
		bare := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
		if !bare {
			return strconv.Quote(k)
		}
	}
	return k
}

func isShellSafe(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
		c == '_' || c == '-' || c == '.' || c == '/' || c == ':' || c == '='
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	for i := range len(s) {
		if !isShellSafe(s[i]) {
			return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
	}
	return s
}
