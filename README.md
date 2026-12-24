# Quark

[![CI](https://github.com/crazy-vedic/Quark/actions/workflows/ci.yml/badge.svg)](https://github.com/crazy-vedic/Quark/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/badge/go-1.26-blue)](https://golang.org)
[![License: MIT](https://img.shields.io/badge/license-MIT-green)](LICENSE)

**A local-first, keyboard-driven HTTP client for your terminal.** No cloud, no accounts. Your data stays in a SQLite database on your machine.

Use the TUI to build and send requests, and the CLI to run them in scripts and CI.

## Install

**macOS, Linux, Git Bash**
```bash
curl -sL https://github.com/crazy-vedic/Quark/releases/latest/download/install.sh | bash
```

**Windows PowerShell**
```powershell
irm https://github.com/crazy-vedic/Quark/releases/latest/download/install.ps1 | iex
```

**Package managers**
```bash
brew install crazy-vedic/quark/quark
npm install -g @quark-client/quark
winget install Quark.Quark
```

<details>
<summary><b>apt (Debian, Ubuntu)</b></summary>

```bash
curl -fsSL https://crazy-vedic.github.io/Quark/apt/KEY.pub | sudo tee /usr/share/keyrings/quark-archive-keyring.gpg > /dev/null
echo "deb [signed-by=/usr/share/keyrings/quark-archive-keyring.gpg] https://crazy-vedic.github.io/Quark/apt stable main" | sudo tee /etc/apt/sources.list.d/quark.list
sudo apt update
sudo apt install quark
```
</details>

<details>
<summary><b>From source (Go 1.26+)</b></summary>

```bash
git clone https://github.com/crazy-vedic/Quark.git && cd Quark
make build && make install
```
</details>

`quark update --check` tells you when a new version is out and how to get it.

## Quick start

```bash
quark                                  # open the TUI
quark collection create "API"
quark request create "API/Ping" --url https://example.com
quark run "API/Ping"                   # send it from a script
quark test "API"                       # run a whole collection
```

Keys to know in the TUI:

| Key | Action |
| --- | --- |
| `/` | Search requests; type `>` for the command palette |
| `g` | Jump to any pane or row |
| `Ctrl+T` | Open a request in a new tab; `[` and `]` switch tabs |
| `i` / `I` / `O` | Import from cURL / Postman / OpenAPI |
| `?` | Show all keys |
| `q` | Quit |

## Features

- **Requests:** REST, GraphQL, WebSocket, server-sent events, forms and file uploads
- **Auth:** Bearer, Basic, Digest, API key, OAuth 2.0 and client certificates
- **Variables:** environments per collection, `.env` files, and values extracted from responses
- **Testing:** assertions, JavaScript hooks, and JUnit or TAP reports for CI
- **Import:** cURL, Postman, Bruno, Insomnia, OpenAPI and Swagger
- **Export:** cURL, Postman, HAR, and YAML files you can keep in git
- **History:** past runs with diffs and timing
- **Themes and keys:** built-in or custom themes, and remappable keys

Coming from Postman? Run `quark import-postman <file-or-export-folder>`. From Bruno, run `quark import-bruno <collection-folder>`. From Insomnia, run `quark import-insomnia <export-file>`.

> Quark stores credentials unencrypted in `~/.quark`, readable only by your user. Exports can include them too, so review a file before you share it.

## Documentation

- [User guide](.agents/user-guide.md): every feature in detail
- [CLI reference](.agents/cli-commands.md): all commands and flags
- [Configuration](.agents/config-and-data.md): settings, files and environment variables

## Contributing

```bash
make build    # build
make test     # all tests
make lint     # lint and format
```

Start with the [developer docs](.agents/INDEX.md). Releases are covered in [CI and release](.agents/ci-and-release.md).

## License

[MIT](LICENSE)
