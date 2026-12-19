# `reta-export` Roadmap

## Phase 1 (Core Library & Host Contract)
- [x] Standalone `reta-export` Go module with shared integration contract
- [x] Core AI context export execution API consumed by `reta` (`reta export`)
- [x] Clean library handoff contract for clipboard pipeline integration (`reta c export|exports`)

## Phase 2 (Zero-Knowledge Protocol & `.retaexport` Engine)

### Opaque Execution & CLI Contract
- [x] Accept raw subcommand/argument slices forwarded opaquely by host (`export` / `export-*`) with subsystem-owned flag parsing and validation
- [x] Maintain strict `stdout`/`stderr` separation (export payload only on `stdout` or handoff struct; warnings/errors strictly on `stderr`)
- [x] Return typed exit codes / structured errors so host propagates status cleanly without duplicate error printing

### `.retaexport` Profile Engine & Clipboard Suffix
- [x] Support v3 `.retaexport` block syntax (`##NEW <name>` -> `export_<name>.md`, `##NEWTREE <name>` -> `tree_<name>.md`), rule sections (`##INCLUDE`, `##DETAILED`, `##HIDDEN`) with combinable mode flags (`ALL`, `CODE`, `DOCS`, `TESTS`; priority `HIDDEN > DETAILED > INCLUDE`), and `##TREE <name>` embedding with inline excluded-extension summaries
- [x] Enforce reserved built-in command names (`c`, `code`, `docs`, `test`, `tests`, `clean`, `clean-exports`, `map`, `repomap`, `default`) and `*-c` suffix collisions during `.retaexport` parsing
- [x] Support trailing `-c` auto-clipboard suffix on custom export and tree profiles (`export-<user-cmd>-c`): preserve built-in `export-c` behavior, strip `-c` before profile lookup, and route output directly through clipboard copy

### Host Protocol Hooks (Library Providers)
- [x] **Scaffolding & Migration Hook (`Scaffold` / `Migrate`):** Own starter templates (e.g. `.exportignore`, `.retaexport`) and versioned `--update` migrations, returning virtual file specs / patch ops (no direct disk writes) and declaring ignore patterns for secret/git hygiene
- [x] **Dynamic Completion Hook (`Complete(ctx, args, cursorIdx)`):** Fast, timeout-guarded provider returning flags, built-in modes, dynamic `.retaexport` profile names (including `-c` variants), and explicit "no matches" vs "fallback to file completion" signals without raw colons or ANSI escapes
- [x] **Diagnostic Hook (`Diagnose(ctx, opts)`):** Timeout-guarded, panic-safe health check provider returning standardized statuses (`OK`, `Warn`, `Error`, `Skipped`) for `.retaexport` / template validity without failing headless CI environments on optional dependencies

### Testing & Hardening
- [x] Add unit and simulation tests for `.retaexport` v3 rules/flags, `##NEWTREE` / `##TREE` inline summaries, reserved-profile errors, and `export-<cmd>-c` clipboard handoff
- [x] Add contract tests covering `Scaffold`/`Migrate`, `Complete`, and `Diagnose` hooks (including timeout, invalid syntax, and BOM/CRLF edge cases)
- [x] Fix `classifyFileRole` in `repomap.go` so nested `lib.rs` files classify as `core` instead of `entrypoint`
- [x] Ensure `go.mod` versioning and module contracts release cleanly without relying on local `replace` directives