# Install the tools

`punk` is the command-line tool, and `punk-mcp` connects agents to `punkd`. Install both with one command. You don't need the repository or Go.

With [Homebrew](https://brew.sh), on macOS or Linux:

```bash
brew tap vss-island/punk-records https://github.com/vss-island/punk-records
brew install vss-island/punk-records/punk
```

Or with `curl`, on macOS or Linux:

```bash
curl -fsSL https://vss-island.github.io/punk-records/install.sh | sh
```

[The script](../scripts/install.sh) downloads the latest release, checks it against the release's checksums, and puts both programs in `~/.local/bin`. It says so if that isn't on your `PATH`. To choose the directory or the release:

```bash
curl -fsSL https://vss-island.github.io/punk-records/install.sh | PUNK_INSTALL_DIR="$HOME/bin" PUNK_VERSION=v0.5.0 sh
```

On Windows, download the `.zip` from [Releases](https://github.com/vss-island/punk-records/releases/latest).

With Go:

```bash
go install github.com/vss-island/punk-records/cmd/punk@latest
go install github.com/vss-island/punk-records/cmd/punk-mcp@latest
```

Go puts them in `$(go env GOPATH)/bin`, or in `GOBIN` if you set it. If your shell can't find `punk` afterwards, add that directory to your `PATH`.

Then check it with `punk version`.

## Upgrade

Upgrade [`punkd` first](run-punkd.md#upgrade). Then run `brew update && brew upgrade vss-island/punk-records/punk`, or the `curl` command again.

## Do I need them?

Only for some things:

- **Agents** that can connect over HTTP don't need `punk-mcp`. They [connect to `punkd` directly](connect-agents.md#remote-agents-over-http).
- **Setting up** companies, teams, and keys is easiest with `punk`, but the [REST API](api.md) does the same.

Next, [start a `punkd`](getting-started.md), or point the tools at one that runs already with [`PUNK_URL` and `PUNK_API_KEY`](cli.md#connection-and-context).
