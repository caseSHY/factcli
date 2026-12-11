# factcli

**Deterministic Fact Synchronization CLI** — keep duplicated facts (version numbers,
API endpoints, brand colors, …) byte-identical across a repository.

> 中文完整文档与用户手册：[README.md](README.md) / [docs/USER_GUIDE.md](docs/USER_GUIDE.md)

[![ci](https://github.com/caseSHY/factcli/actions/workflows/ci.yml/badge.svg)](https://github.com/caseSHY/factcli/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/caseSHY/factcli?label=release)](https://github.com/caseSHY/factcli/releases)
[![license](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

The authoritative value lives in a single facts file (default **`facts.json5`**, JSON5 with
comments). Each *Target* declares which file location is a copy of which fact. `check`
reports `ok` / `drift` / `blocked`; `sync` rewrites only the managed byte ranges, preserving
comments, indentation, key order, quote style, BOM and CRLF.

- **Zero format loss** — byte-range patching, never re-serializes target files.
- **Decidable verdicts** — `ok` / `drift` / `blocked` map to exit codes `0` / `1` / `2`.
- **Read-only by default** — only `sync` writes target files.
- **Zero dependencies** — Go 1.22+, standard library only, single static binary.

## Install

`go install github.com/caseSHY/factcli/cmd/facts@latest` (Go 1.22+), or download `facts-<os>-<arch>` / Windows `.exe`+zip from [Releases](https://github.com/caseSHY/factcli/releases)
(`SHA256SUMS` included), or build from source:

```sh
make build    # dist/facts
make cross    # darwin/linux/windows x arm64/amd64, CGO-free binaries
```

## Quick start

Create `facts.json5` at the repository root:

```json5
{
  version: 1,
  facts: {},
  targets: [],
}
```

```sh
facts set app.version=2.4.0
facts attach package.json --fact app.version --path version
facts attach README.md --fact app.version --append
facts check
facts sync
```

## Commands

`check`, `sync`, `get`, `list`, `set`, `unset`, `attach`, `detach`, `describe`.
Global flags: `--config <file>`, `--help`, `--version`.

```
facts check   [--json] [--paths <p>...] [--fact <k>...] [--hook]
facts sync    [--json] [--paths <p>...] [--fact <k>...] [--dry-run] [--require-clean]
facts get     <key> [--json]
facts list    [--files] [--json]
facts set     <key>=<value> [--type string|number|boolean] [--dry-run] [--json]
facts unset   <key> [--cascade] [--dry-run] [--json]
facts attach  <file> --fact <key> [--format ...] [--path ...] [--pattern ...]
              [--replace] [--append] [--sync] [--dry-run] [--json]
facts detach  <file> [--fact <key>] [--dry-run] [--json]
facts describe [--json]
```

Locators: JSON/JSON5 structural path (`app.versionName`, `string[api_base].value`),
inline tokens (`{facts.app.version:2.4.0}`) and a single-wildcard
pattern (`APP_VERSION=*`). Locations must be unique; missing/ambiguous locations are blocked.

Exit codes: `0` consistent, `1` drift, `2` blocked or configuration/argument/environment error.
`blocked.code` is one of `missing`, `ambiguous`, `tampered`, `protected`, `encoding`, `too_large`.
Protection list: lock files, generated files, dependency directories, VCS metadata, binaries, >2 MiB.

## Agent / hook integration

```sh
facts describe --json              # capabilities
facts check --paths <files> --json
facts check --hook                # empty stdout when consistent, else one JSON decision line
```

## Development

```sh
make vet test race fuzz cross verify
```

Golden cases live in `testdata/`; design docs in [`docs/`](docs/). Version format `0.0.x.a`
(only the `x` digit changes after release). Report security issues privately, see [SECURITY.md](SECURITY.md).

## License

MIT
