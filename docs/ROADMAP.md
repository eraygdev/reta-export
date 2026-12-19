# reta-export Roadmap

## Core Engine & Exporter Baseline
- [x] Standalone Go module (`reta-export`) and library contract (`Run(args []string) error`)
- [x] Legacy `.exportignore` engine with `# DETAILED`, `# HIDDEN`, and `# INCLUDE` directives
- [x] Context Markdown generation pipeline with `--code` filtering and `--clean-exports` directory cleanup
- [x] Multi-provider token estimation engine for ChatGPT, Gemini, and Claude
- [x] Unit test suites and GitHub Actions CI workflow for cross-platform builds

## Phase 2: `.retaexport` Profile DSL & Presets
- [x] **`.retaexport` Profile DSL Parser** (replacing `.exportignore`)
  - Profile block parsing: `[default]`, `[docs]`, `[test]`, and arbitrary custom `[<profile>]` sections
  - Visibility directives: `INCLUDE`, `DETAILED`, `HIDDEN` (with glob, extension, and negation support)
  - Composable profile inheritance (e.g. `extends = base`, preset chaining for `client-only`, `server-only`)
  - Line-numbered DSL syntax validation and diagnostics
- [x] **Built-in Presets Engine**
  - Zero-config built-in presets for `docs` (`export-docs`) and `test`/`tests` (`export-test` / `export-tests`)
  - Profile resolver evaluating CLI arguments or dynamic prefix calls (`export-<profile>`)

## Phase 2: Multi-Language Repo Map & Token Optimization
- [x] **Multi-Language Symbol & Import Extractor**
  - Zero-CGO, cross-platform AST/syntax extraction (Go AST parser, TS/JS, Python, Rust, Shell)
  - Extraction of function/method signatures, interfaces, structs, and dependency import trees
  - Classification between internal workspace dependencies and external packages
- [x] **Token-Optimized Repo Map Formatter**
  - Heuristic file-role classifier (e.g., entrypoint, core domain, config, tests, utility)
  - High-density, token-efficient Markdown Repo Map renderer
  - Tiered export output: full text for included files, architectural Repo Map for overview context

## Host Integration Contract (Hooks for `reta`)
- [x] Output handoff API (`LatestExportPath()`, `ExportsDir()`) for seamless `reta c export|exports` integration
- [x] Dynamic CLI and profile completion hook (`Complete(req CompletionRequest) []string`) returning available flags, formats, and `.retaexport` profiles
- [x] Pluggable scaffolding hook (`StarterTemplates()`, `Scaffold()`) providing starter `.retaexport` and `.exportignore` templates for `reta init`
- [x] Migration helper (`MigrateLegacyConfig() (newPath, content string, err)`) converting legacy `.exportignore` to `.retaexport` for `reta init --update`
- [x] Diagnostic hook (`Diagnose(ctx DoctorContext) []Diagnostic`) reporting export directory access, syntax health, and token-estimator status