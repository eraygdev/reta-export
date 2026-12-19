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
- [x] Enforce a reserved built-in command registry (`c`, `code`, etc.) during `.retaexport` parsing: fail fast with a clear terminal error if `##NEW <reserved>` is defined, explicitly stating the name is reserved and cannot be used in `.retaexport` (blocking overrides on `export-c`, `export-code`, etc.)
- [x] Support trailing `-c` auto-clipboard suffix on custom export profiles (`export-<user-cmd>-c`): preserve built-in `export-c` behavior, strip `-c` before profile lookup, and route output directly through clipboard copy
- [x] Reject `##NEW *-c` definitions during `.retaexport` parsing with an explicit validation error to prevent ambiguous collisions between user profile names and the `-c` suffix

### Host Protocol Hooks (Library Providers)
- [x] **Scaffolding & Migration Hook (`Scaffold` / `Migrate`):** Own starter templates (e.g. `.exportignore`, `.retaexport`) and versioned `--update` migrations, returning virtual file specs / patch ops (no direct disk writes) and declaring ignore patterns for secret/git hygiene
- [x] **Dynamic Completion Hook (`Complete(ctx, args, cursorIdx)`):** Fast, timeout-guarded provider returning flags, built-in modes, dynamic `.retaexport` profile names (including `-c` variants), and explicit "no matches" vs "fallback to file completion" signals without raw colons or ANSI escapes
- [x] **Diagnostic Hook (`Diagnose(ctx, opts)`):** Timeout-guarded, panic-safe health check provider returning standardized statuses (`OK`, `Warn`, `Error`, `Skipped`) for `.retaexport` / template validity without failing headless CI environments on optional dependencies

### Testing & Hardening
- [x] Add unit and simulation tests for `.retaexport` reserved-profile errors (`##NEW c`, `##NEW code`, `##NEW *-c`) and `export-<cmd>-c` clipboard handoff
- [x] Add contract tests covering `Scaffold`/`Migrate`, `Complete`, and `Diagnose` hooks (including timeout, invalid syntax, and BOM/CRLF edge cases)
- [x] Ensure `go.mod` versioning and module contracts release cleanly without relying on local `replace` directives