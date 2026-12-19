# reta-export

> Zero-CGO Go CLI and embeddable library for exporting repositories into token-optimized AI context and Repo Maps.

![Language](https://img.shields.io/badge/Go-1.26.0-informational)
[![CI](https://github.com/eraygdev/reta-export/actions/workflows/test.yml/badge.svg)](https://github.com/eraygdev/reta-export/actions/workflows/test.yml)

---

## Overview

`reta-export` scans software repositories, filters secrets, binaries, and build artifacts, and renders deterministic Markdown context files with multi-provider token estimates (ChatGPT `o200k`, Gemini, Claude 4.7+). It runs as a standalone CLI (`cmd/reta-export`) or as an embeddable Go package with dependency-injected host callbacks (`Deps`) for `reta`.

## Features

- **Profile DSL (`.retaexport` v3) & Legacy `.exportignore`** — Supports `##NEW <name>` (`export_<name>.md`), `##NEWTREE <name>` (`tree_<name>.md` with inline excluded extension summaries), `##INCLUDE`/`##DETAILED`/`##HIDDEN` blocks with combinable `ALL CODE DOCS TESTS` flags (`HIDDEN > DETAILED > INCLUDE`), `##TREE <name>` embedding, `**` globs, `!` negation, reserved command enforcement, and line-numbered diagnostics.
- **Built-in Presets & Subcommands** — Zero-config `default`, `code`, `docs`, `test`/`tests`, and `repomap` presets via `--profile`, `--stdout`, or `export-<profile>[-c]` invocations.
- **Zero-CGO Multi-Language Repo Map** — Extracts imports (classified as internal vs external) and symbols for Go, TS/JS, Python, Rust, and Shell, supporting `--format repomap` and `--format tiered`.
- **Host Integration Contract** — Exposes `Execute`, `RunInvocationWithDeps`, `CLIError`, `StarterTemplates`, `HygieneIgnorePatterns`, `Scaffold`, `Migrate`, `Complete`, `Diagnose`, `ExportsDir`, and `LatestExportPath`.

## Quick Start

### Prerequisites

- Go 1.26.0+

### Installation

```bash
git clone https://github.com/eraygdev/reta-export.git
cd reta-export
go build -o reta-export ./cmd/reta-export
```

## Usage

### CLI

```bash
# Export current project to exports/project_export.md
./reta-export -r .

# Write rendered payload only to stdout (logs/warnings stay on stderr)
./reta-export -r . --stdout

# Export code only, or use built-in presets / Repo Map formats
./reta-export export-code -r .
./reta-export -r . --profile docs
./reta-export -r . --format repomap
./reta-export -r . --format tiered
```

### Library

```go
err := retaexport.RunInvocationWithDeps("export-code-c", []string{"-r", "."}, retaexport.Deps{
	CopyFile: func(path string) error { return copyToClipboard(path) },
})
```

## Project Structure

```text
reta-export/
├── cmd/reta-export/        # Standalone CLI entrypoint
├── docs/ROADMAP.md         # Feature roadmap
├── cli.go                  # Flag parser and exit-code error wrapper
├── dsl.go                  # .retaexport DSL parser, inheritance, and presets
├── export.go               # Scanner, token estimator, and CLI runner
├── fsmeta.go               # Language detection, file classification, and path helpers
├── hooks.go                # Host hooks (Scaffold, Migrate, Complete, Diagnose)
├── repomap.go              # Zero-CGO AST/syntax extractor and Repo Map renderer
├── tree.go                 # ##NEWTREE / ##TREE scanner and inline extension summarizer
└── *_test.go               # Table-driven unit tests
```

## Testing

```bash
gofmt -l .
go vet ./...
go test -v -count=1 ./...
```

## Roadmap

- [x] Standalone Go module, `.exportignore` engine, and multi-provider token estimator
- [x] `.retaexport` Profile DSL, inheritance, and built-in presets (`docs`, `test`, `code`, `repomap`)
- [x] Zero-CGO multi-language Repo Map extractor and `--format repomap|tiered` renderer
- [x] Host integration hooks (`StarterTemplates`, `Scaffold`, `MigrateLegacyConfig`, `Complete`, `Diagnose`)