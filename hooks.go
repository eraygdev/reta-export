package retaexport

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// DiagnosticOK indicates a passing diagnostic check.
	DiagnosticOK = "ok"
	// DiagnosticWarn indicates a non-fatal diagnostic warning.
	DiagnosticWarn = "warn"
	// DiagnosticError indicates a failing diagnostic check.
	DiagnosticError = "error"
	// DiagnosticSkipped indicates a skipped optional or timed-out check.
	DiagnosticSkipped = "skipped"

	// CurrentConfigSchemaVersion is the latest .retaexport template/migration version.
	CurrentConfigSchemaVersion = 2

	schemaVersionHeaderPrefix = "# reta-export-schema: v"

	patchCreate  = "create"
	patchUpdate  = "update"
	patchMigrate = "migrate"

	defaultCompletionTimeout = 250 * time.Millisecond
	defaultDiagnoseTimeout   = 2 * time.Second

	// CompletionDirectiveCandidates indicates matching completions were found.
	CompletionDirectiveCandidates CompletionDirective = "candidates"
	// CompletionDirectiveNoMatches indicates no completions match and file fallback should not run.
	CompletionDirectiveNoMatches CompletionDirective = "no_matches"
	// CompletionDirectiveFallbackFiles indicates the shell should fall back to file completion.
	CompletionDirectiveFallbackFiles CompletionDirective = "fallback_files"

	defaultExportIgnoreTemplate = `# .exportignore — rules for ` + "`make export`" + ` (` + "`reta export`" + `).
#
# Sections:
#   # DETAILED  -> omit content, keep filename & byte size in export (default)
#   # HIDDEN    -> completely omit from export (no filename, no byte size)
#   # INCLUDE   -> force-include unlisted extensions, dot-dirs, or summarized dirs
#
# Syntax (glob patterns; '!' negation and '**' recursion are not supported):
#   dir/        match directory (and files inside under # INCLUDE)
#   *.ext       match extension/glob ('*' crosses '/', '?' single char, '[abc]')
#   path/file   match specific file path

# DETAILED (omitted from content, listed with byte size)
# data/
# logs/

# HIDDEN (completely omitted — no filename, no byte size)
.env
.env.local
.DS_Store
Thumbs.db
# exports/

# INCLUDE (force-included, even if unlisted extension or dot-dir)
# *.godot
# assets/
`

	defaultRetaExportTemplate = `# .retaexport — profile-based export configuration for ` + "`reta export`" + `.
# reta-export-schema: v2
#
# Built-in presets (available even without sections below):
#   default, code, docs, test, tests, repomap
#
# Directives inside [profile]:
#   extends = base       inherit rules from another profile
#   format = full        full | repomap | tiered
#   INCLUDE <pattern>    force-include files or directories (supports ! and **)
#   DETAILED <pattern>   omit content, keep filename and byte size
#   HIDDEN <pattern>     completely omit from export

[default]
HIDDEN .env
HIDDEN .env.local
HIDDEN .DS_Store
HIDDEN Thumbs.db
# DETAILED data/
# DETAILED logs/
# INCLUDE *.godot

[docs]
extends = docs

[test]
extends = test
`
)

var (
	ansiEscapeRE = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

	cliCompletionFlags = []string{
		"-c", "--copy",
		"-d", "--dir",
		"-h", "--help",
		"-o", "--output",
		"-p", "--profile",
		"-r", "--root",
		"--clean",
		"--clean-exports",
		"--code",
		"--format",
		"--include",
		"--max-size",
		"--stdout",
		"--warn-mb",
	}

	cliCompletionFormats = []string{
		formatFull,
		formatRepoMap,
		formatTiered,
	}

	hygieneIgnorePatterns = []string{
		".env",
		".env.local",
		".env.*.local",
		".env.production",
		".env.staging",
		"exports/",
		"project_export.md",
		"project_export.txt",
	}
)

// CompletionDirective signals how the host shell handles completion results.
type CompletionDirective string

// VirtualFileSpec describes a generated or updated file without writing to disk.
type VirtualFileSpec struct {
	RelPath string
	Content []byte
	Mode    os.FileMode
	Action  string
}

// PatchOp describes a versioned virtual configuration patch.
type PatchOp struct {
	RelPath string
	Kind    string
	Version int
	Summary string
	Content []byte
}

// ScaffoldOptions configures pure virtual scaffolding and updates.
type ScaffoldOptions struct {
	Root          string
	Update        bool
	TargetVersion int
	ExistingFiles map[string][]byte
}

// ScaffoldPlan holds virtual file specs, patch ops, and hygiene ignore patterns.
type ScaffoldPlan struct {
	SchemaVersion     int
	Files             []VirtualFileSpec
	Patches           []PatchOp
	GitIgnorePatterns []string
}

// MigrateOptions configures pure virtual legacy-to-.retaexport migration.
type MigrateOptions struct {
	Root          string
	LegacyContent []byte
	TargetVersion int
}

// CompletionOptions configures timeout and project root for dynamic completion.
type CompletionOptions struct {
	Root    string
	Timeout time.Duration
}

// CompletionResult holds sanitized completion candidates and a shell directive.
type CompletionResult struct {
	Candidates []string
	Directive  CompletionDirective
}

// DoctorContext configures host diagnostics for reta-export.
type DoctorContext struct {
	Root           string
	ExportDir      string
	HomeDir        func() (string, error)
	Timeout        time.Duration
	ClipboardCheck func(context.Context) error
}

// Diagnostic reports a single health check outcome.
type Diagnostic struct {
	Name    string
	Status  string
	Message string
	Details []string
}

// ExportsDir resolves the export output directory path.
func ExportsDir(root, exportDir string) string {
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	output := resolveOutputFromDir(resolveAbs(root), exportDir, os.UserHomeDir)
	return filepath.Dir(output)
}

// LatestExportPath returns the most recent or default export file path.
func LatestExportPath(root, exportDir string) string {
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	defaultOut := resolveOutputFromDir(resolveAbs(root), exportDir, os.UserHomeDir)
	if info, err := os.Stat(defaultOut); err == nil && info.Mode().IsRegular() {
		return defaultOut
	}
	dir := filepath.Dir(defaultOut)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return defaultOut
	}
	var bestPath string
	var bestMod int64
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".md" && ext != ".txt" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		mod := info.ModTime().UnixNano()
		if bestPath == "" || mod > bestMod {
			bestMod = mod
			bestPath = filepath.Join(dir, entry.Name())
		}
	}
	if bestPath != "" {
		return bestPath
	}
	return defaultOut
}

// StarterTemplates returns built-in starter template contents keyed by relative path.
func StarterTemplates() map[string][]byte {
	return map[string][]byte{
		".exportignore": []byte(defaultExportIgnoreTemplate),
		".retaexport":   []byte(defaultRetaExportTemplate),
	}
}

// HygieneIgnorePatterns returns secret and export ignore rules for .gitignore.
func HygieneIgnorePatterns() []string {
	out := make([]string, len(hygieneIgnorePatterns))
	copy(out, hygieneIgnorePatterns)
	return out
}

func readVirtualOrDisk(opts ScaffoldOptions, relPath string) ([]byte, bool, error) {
	if opts.ExistingFiles != nil {
		if raw, ok := opts.ExistingFiles[relPath]; ok {
			cp := make([]byte, len(raw))
			copy(cp, raw)
			return cp, true, nil
		}
		if strings.TrimSpace(opts.Root) == "" {
			return nil, false, nil
		}
	}
	if strings.TrimSpace(opts.Root) == "" {
		return nil, false, nil
	}
	full := filepath.Join(resolveAbs(opts.Root), relPath)
	raw, err := os.ReadFile(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("reading %s: %w", full, err)
	}
	return raw, true, nil
}

func detectRetaExportVersion(raw string) int {
	for _, rawLine := range strings.Split(normalizeText(raw), "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, schemaVersionHeaderPrefix) {
			verStr := strings.TrimSpace(strings.TrimPrefix(line, schemaVersionHeaderPrefix))
			if v, err := strconv.Atoi(verStr); err == nil && v > 0 {
				return v
			}
		}
	}
	return 1
}

func upgradeRetaExportToVersion(raw string, targetVer int) (string, bool) {
	normalized := normalizeText(raw)
	curVer := detectRetaExportVersion(normalized)
	if curVer >= targetVer {
		return normalized, false
	}

	updated := normalized
	if curVer < 2 && targetVer >= 2 {
		headerLine := fmt.Sprintf("%s%d", schemaVersionHeaderPrefix, 2)
		if !strings.Contains(updated, schemaVersionHeaderPrefix) {
			trimmed := strings.TrimLeft(updated, "\n")
			if trimmed == "" {
				updated = headerLine + "\n"
			} else {
				updated = headerLine + "\n\n" + trimmed
			}
		}
		if !strings.Contains(updated, "[default]") {
			updated = strings.TrimRight(updated, "\n") + "\n\n[default]\nHIDDEN .env\nHIDDEN .env.local\n"
		} else {
			if !strings.Contains(updated, "HIDDEN .env\n") && !strings.HasSuffix(strings.TrimSpace(updated), "HIDDEN .env") {
				updated = strings.Replace(updated, "[default]\n", "[default]\nHIDDEN .env\n", 1)
			}
			if !strings.Contains(updated, "HIDDEN .env.local") {
				updated = strings.Replace(updated, "[default]\n", "[default]\nHIDDEN .env.local\n", 1)
			}
		}
	}
	return updated, updated != normalized
}

// Scaffold plans starter templates and versioned updates without writing to disk.
func Scaffold(opts ScaffoldOptions) (ScaffoldPlan, error) {
	targetVer := opts.TargetVersion
	if targetVer <= 0 {
		targetVer = CurrentConfigSchemaVersion
	}
	plan := ScaffoldPlan{
		SchemaVersion:     targetVer,
		GitIgnorePatterns: HygieneIgnorePatterns(),
	}

	dslRaw, hasDSL, err := readVirtualOrDisk(opts, RetaExportFileName)
	if err != nil {
		return ScaffoldPlan{}, err
	}
	legacyRaw, hasLegacy, err := readVirtualOrDisk(opts, ".exportignore")
	if err != nil {
		return ScaffoldPlan{}, err
	}

	if !hasDSL {
		if opts.Update && hasLegacy {
			migrated := []byte(ConvertExportIgnoreToRetaExport(string(legacyRaw)))
			plan.Files = append(plan.Files, VirtualFileSpec{
				RelPath: RetaExportFileName,
				Content: migrated,
				Mode:    defaultFilePerm,
				Action:  patchCreate,
			})
			plan.Patches = append(plan.Patches, PatchOp{
				RelPath: RetaExportFileName,
				Kind:    patchMigrate,
				Version: targetVer,
				Summary: "migrate .exportignore to .retaexport",
				Content: migrated,
			})
		} else {
			content := []byte(defaultRetaExportTemplate)
			plan.Files = append(plan.Files, VirtualFileSpec{
				RelPath: RetaExportFileName,
				Content: content,
				Mode:    defaultFilePerm,
				Action:  patchCreate,
			})
			plan.Patches = append(plan.Patches, PatchOp{
				RelPath: RetaExportFileName,
				Kind:    patchCreate,
				Version: targetVer,
				Summary: "create starter .retaexport template",
				Content: content,
			})
		}
	} else if opts.Update {
		upgraded, changed := upgradeRetaExportToVersion(string(dslRaw), targetVer)
		if changed {
			content := []byte(upgraded)
			plan.Files = append(plan.Files, VirtualFileSpec{
				RelPath: RetaExportFileName,
				Content: content,
				Mode:    defaultFilePerm,
				Action:  patchUpdate,
			})
			plan.Patches = append(plan.Patches, PatchOp{
				RelPath: RetaExportFileName,
				Kind:    patchUpdate,
				Version: targetVer,
				Summary: fmt.Sprintf("upgrade .retaexport to schema v%d", targetVer),
				Content: content,
			})
		} else {
			plan.Files = append(plan.Files, VirtualFileSpec{
				RelPath: RetaExportFileName,
				Content: dslRaw,
				Mode:    defaultFilePerm,
				Action:  "unchanged",
			})
		}
	} else {
		plan.Files = append(plan.Files, VirtualFileSpec{
			RelPath: RetaExportFileName,
			Content: dslRaw,
			Mode:    defaultFilePerm,
			Action:  "unchanged",
		})
	}

	if hasLegacy && opts.Update {
		updated, changed := EnsureExportIgnoreSections(string(legacyRaw))
		if changed {
			content := []byte(updated)
			plan.Files = append(plan.Files, VirtualFileSpec{
				RelPath: ".exportignore",
				Content: content,
				Mode:    defaultFilePerm,
				Action:  patchUpdate,
			})
			plan.Patches = append(plan.Patches, PatchOp{
				RelPath: ".exportignore",
				Kind:    patchUpdate,
				Version: targetVer,
				Summary: "ensure standard .exportignore sections",
				Content: content,
			})
		} else {
			plan.Files = append(plan.Files, VirtualFileSpec{
				RelPath: ".exportignore",
				Content: legacyRaw,
				Mode:    defaultFilePerm,
				Action:  "unchanged",
			})
		}
	}

	return plan, nil
}

// Migrate converts legacy .exportignore config into virtual .retaexport specs.
func Migrate(opts MigrateOptions) (ScaffoldPlan, error) {
	targetVer := opts.TargetVersion
	if targetVer <= 0 {
		targetVer = CurrentConfigSchemaVersion
	}
	raw := opts.LegacyContent
	if len(raw) == 0 {
		root := opts.Root
		if strings.TrimSpace(root) == "" {
			root = "."
		}
		legacyPath := filepath.Join(resolveAbs(root), ".exportignore")
		var readErr error
		raw, readErr = os.ReadFile(legacyPath)
		if readErr != nil {
			return ScaffoldPlan{}, fmt.Errorf("reading legacy config %s: %w", legacyPath, readErr)
		}
	}

	converted := []byte(ConvertExportIgnoreToRetaExport(string(raw)))
	return ScaffoldPlan{
		SchemaVersion: targetVer,
		Files: []VirtualFileSpec{
			{
				RelPath: RetaExportFileName,
				Content: converted,
				Mode:    defaultFilePerm,
				Action:  patchCreate,
			},
		},
		Patches: []PatchOp{
			{
				RelPath: RetaExportFileName,
				Kind:    patchMigrate,
				Version: targetVer,
				Summary: "migrate .exportignore to .retaexport",
				Content: converted,
			},
		},
		GitIgnorePatterns: HygieneIgnorePatterns(),
	}, nil
}

// MigrateLegacyConfig converts root/.exportignore into root/.retaexport content.
func MigrateLegacyConfig(root string) (newPath, content string, err error) {
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	absRoot := resolveAbs(root)
	plan, err := Migrate(MigrateOptions{Root: absRoot})
	if err != nil {
		return "", "", err
	}
	if len(plan.Files) == 0 {
		return "", "", fmt.Errorf("migration produced no output")
	}
	return filepath.Join(absRoot, plan.Files[0].RelPath), string(plan.Files[0].Content), nil
}

func sanitizeCompletionToken(raw string) string {
	cleaned := ansiEscapeRE.ReplaceAllString(raw, "")
	cleaned = strings.ReplaceAll(cleaned, "\x1b", "")
	cleaned = strings.ReplaceAll(cleaned, ":", "")
	return strings.TrimSpace(cleaned)
}

func filterCompletionCandidates(candidates []string, prefix string) CompletionResult {
	seen := make(map[string]bool, len(candidates))
	var out []string
	for _, raw := range candidates {
		c := sanitizeCompletionToken(raw)
		if c == "" {
			continue
		}
		if prefix != "" && !strings.HasPrefix(c, prefix) {
			continue
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	if len(out) == 0 {
		return CompletionResult{Directive: CompletionDirectiveNoMatches}
	}
	return CompletionResult{
		Candidates: out,
		Directive:  CompletionDirectiveCandidates,
	}
}

func isFilePathFlag(flag string) bool {
	switch flag {
	case "-r", "--root", "-d", "--dir", "-o", "--output", "--include":
		return true
	}
	return false
}

func extractCompletionContext(args []string, cursorIdx int) (prevArg, prefix string) {
	if len(args) == 0 {
		return "", ""
	}
	if cursorIdx < 0 {
		return "", ""
	}
	if cursorIdx < len(args) {
		prefix = args[cursorIdx]
		if cursorIdx > 0 {
			prevArg = args[cursorIdx-1]
		}
		return prevArg, prefix
	}
	return args[len(args)-1], ""
}

// Complete returns timeout-guarded completion candidates and shell directives.
func Complete(ctx context.Context, args []string, cursorIdx int, opts ...CompletionOptions) CompletionResult {
	if ctx == nil {
		ctx = context.Background()
	}
	cfgOpt := CompletionOptions{Root: ".", Timeout: defaultCompletionTimeout}
	if len(opts) > 0 {
		if strings.TrimSpace(opts[0].Root) != "" {
			cfgOpt.Root = opts[0].Root
		}
		if opts[0].Timeout > 0 {
			cfgOpt.Timeout = opts[0].Timeout
		}
	}

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfgOpt.Timeout)
		defer cancel()
	}
	if ctx.Err() != nil {
		return CompletionResult{Directive: CompletionDirectiveNoMatches}
	}

	prevArg, prefix := extractCompletionContext(args, cursorIdx)
	if isFilePathFlag(prevArg) {
		return CompletionResult{Directive: CompletionDirectiveFallbackFiles}
	}

	var cfg *RetaExportConfig
	if ctx.Err() == nil {
		cfg, _, _, _ = loadRetaExport(resolveAbs(cfgOpt.Root))
	}
	if ctx.Err() != nil {
		return CompletionResult{Directive: CompletionDirectiveNoMatches}
	}
	profiles := AvailableProfiles(cfg)

	switch prevArg {
	case "--format":
		return filterCompletionCandidates(cliCompletionFormats, prefix)
	case "-p", "--profile":
		return filterCompletionCandidates(profiles, prefix)
	}

	if strings.HasPrefix(prefix, "-") {
		return filterCompletionCandidates(cliCompletionFlags, prefix)
	}

	candidates := make([]string, 0, len(cliCompletionFlags)+len(profiles)*2+8)
	candidates = append(candidates, cliCompletionFlags...)
	candidates = append(candidates,
		"export",
		"export-c",
		"export-code",
		"export-code-c",
		"export-clean",
		"export-clean-exports",
		"export-map",
		"export-map-c",
	)
	for _, p := range profiles {
		if p == presetCode {
			continue
		}
		candidates = append(candidates, "export-"+p, "export-"+p+"-c")
	}
	return filterCompletionCandidates(candidates, prefix)
}

func runDiagnosticSafely(ctx context.Context, name string, checkFn func() Diagnostic) (diag Diagnostic) {
	if ctx.Err() != nil {
		return Diagnostic{
			Name:    name,
			Status:  DiagnosticSkipped,
			Message: "check skipped: context cancelled or timed out",
		}
	}
	defer func() {
		if r := recover(); r != nil {
			diag = Diagnostic{
				Name:    name,
				Status:  DiagnosticError,
				Message: fmt.Sprintf("check %s panicked: %v", name, r),
			}
		}
	}()
	return checkFn()
}

func safeHomeDir(homeFn func() (string, error)) func() (string, error) {
	return func() (string, error) {
		if homeFn == nil {
			return os.UserHomeDir()
		}
		return homeFn()
	}
}

// Diagnose runs timeout-guarded, panic-safe health checks for host doctors.
func Diagnose(ctx context.Context, opts DoctorContext) []Diagnostic {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultDiagnoseTimeout
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	root := opts.Root
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	homeFn := safeHomeDir(opts.HomeDir)
	absRoot := resolveAbs(root)

	diags := make([]Diagnostic, 0, 6)
	diags = append(diags, runDiagnosticSafely(ctx, "root", func() Diagnostic {
		if isDangerousPath(absRoot, homeFn) {
			return Diagnostic{
				Name:    "root",
				Status:  DiagnosticError,
				Message: fmt.Sprintf("refusing protected root path: %s", absRoot),
			}
		}
		info, err := os.Stat(absRoot)
		if err != nil || !info.IsDir() {
			return Diagnostic{
				Name:    "root",
				Status:  DiagnosticError,
				Message: fmt.Sprintf("project root is not accessible: %s", absRoot),
			}
		}
		return Diagnostic{
			Name:    "root",
			Status:  DiagnosticOK,
			Message: fmt.Sprintf("project root accessible: %s", absRoot),
		}
	}))

	diags = append(diags, runDiagnosticSafely(ctx, "exports_dir", func() Diagnostic {
		exportsDir := filepath.Dir(resolveOutputFromDir(absRoot, opts.ExportDir, homeFn))
		info, err := os.Stat(exportsDir)
		if err == nil {
			if info.IsDir() {
				return Diagnostic{
					Name:    "exports_dir",
					Status:  DiagnosticOK,
					Message: fmt.Sprintf("exports directory ready: %s", exportsDir),
				}
			}
			return Diagnostic{
				Name:    "exports_dir",
				Status:  DiagnosticError,
				Message: fmt.Sprintf("exports path is not a directory: %s", exportsDir),
			}
		}
		return Diagnostic{
			Name:    "exports_dir",
			Status:  DiagnosticOK,
			Message: fmt.Sprintf("exports directory will be created on export: %s", exportsDir),
		}
	}))

	diags = append(diags, runDiagnosticSafely(ctx, "config", func() Diagnostic {
		return diagnoseConfigHealth(absRoot)
	}))

	diags = append(diags, runDiagnosticSafely(ctx, "templates", diagnoseStarterTemplates))

	diags = append(diags, runDiagnosticSafely(ctx, "clipboard", func() Diagnostic {
		if opts.ClipboardCheck == nil {
			return Diagnostic{
				Name:    "clipboard",
				Status:  DiagnosticSkipped,
				Message: "optional clipboard probe not configured",
			}
		}
		if err := opts.ClipboardCheck(ctx); err != nil {
			return Diagnostic{
				Name:    "clipboard",
				Status:  DiagnosticSkipped,
				Message: fmt.Sprintf("optional clipboard unavailable: %v", err),
			}
		}
		return Diagnostic{
			Name:    "clipboard",
			Status:  DiagnosticOK,
			Message: "clipboard integration operational",
		}
	}))

	diags = append(diags, runDiagnosticSafely(ctx, "token_estimator", func() Diagnostic {
		probe := estimateTokens("package main\nfunc main() { println(\"ok\") }\n")
		if probe.ChatGPT > 0 && probe.Gemini > 0 && probe.Claude > 0 {
			return Diagnostic{
				Name:    "token_estimator",
				Status:  DiagnosticOK,
				Message: "token estimator operational (ChatGPT, Gemini, Claude)",
			}
		}
		return Diagnostic{
			Name:    "token_estimator",
			Status:  DiagnosticError,
			Message: "token estimator failed self-check",
		}
	}))

	return diags
}

func diagnoseStarterTemplates() Diagnostic {
	cfg, issues := ParseRetaExport(defaultRetaExportTemplate)
	issues = append(issues, ValidateRetaExport(cfg)...)
	if errs := filterDSLErrors(issues); len(errs) > 0 {
		return Diagnostic{
			Name:    "templates",
			Status:  DiagnosticError,
			Message: "built-in .retaexport template is invalid",
			Details: strings.Split(formatDSLIssues(errs), "; "),
		}
	}
	return Diagnostic{
		Name:    "templates",
		Status:  DiagnosticOK,
		Message: "built-in starter templates valid",
	}
}

func diagnoseConfigHealth(absRoot string) Diagnostic {
	cfg, parseIssues, exists, err := loadRetaExport(absRoot)
	if err != nil {
		return Diagnostic{
			Name:    "config",
			Status:  DiagnosticError,
			Message: fmt.Sprintf("failed reading %s: %v", RetaExportFileName, err),
		}
	}
	if exists {
		allIssues := append(parseIssues, ValidateRetaExport(cfg)...)
		var details []string
		hasErr := false
		for _, issue := range allIssues {
			details = append(details, issue.String())
			if issue.Severity == severityError {
				hasErr = true
			}
		}
		if hasErr {
			return Diagnostic{
				Name:    "config",
				Status:  DiagnosticError,
				Message: fmt.Sprintf("%s contains syntax or inheritance errors", RetaExportFileName),
				Details: details,
			}
		}
		if len(details) > 0 {
			return Diagnostic{
				Name:    "config",
				Status:  DiagnosticWarn,
				Message: fmt.Sprintf("%s parsed with warnings (%d profiles)", RetaExportFileName, len(cfg.Profiles)),
				Details: details,
			}
		}
		return Diagnostic{
			Name:    "config",
			Status:  DiagnosticOK,
			Message: fmt.Sprintf("%s valid (%d profiles)", RetaExportFileName, len(cfg.Profiles)),
		}
	}

	legacyPath := filepath.Join(absRoot, ".exportignore")
	raw, legErr := os.ReadFile(legacyPath)
	if legErr != nil {
		if os.IsNotExist(legErr) {
			return Diagnostic{
				Name:    "config",
				Status:  DiagnosticWarn,
				Message: "no .retaexport or .exportignore found (using built-in defaults)",
			}
		}
		return Diagnostic{
			Name:    "config",
			Status:  DiagnosticError,
			Message: fmt.Sprintf("failed reading .exportignore: %v", legErr),
		}
	}
	if _, needsSections := EnsureExportIgnoreSections(string(raw)); needsSections {
		return Diagnostic{
			Name:    "config",
			Status:  DiagnosticWarn,
			Message: ".exportignore is missing standard section headings (# DETAILED, # HIDDEN, # INCLUDE)",
		}
	}
	return Diagnostic{
		Name:    "config",
		Status:  DiagnosticOK,
		Message: "legacy .exportignore valid (run migration to upgrade to .retaexport)",
	}
}