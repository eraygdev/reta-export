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
	CurrentConfigSchemaVersion = 3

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
	// CompletionDirectiveFallbackDirs indicates the shell should fall back to directory completion.
	CompletionDirectiveFallbackDirs CompletionDirective = "fallback_dirs"

	managedBlockStartMarker = "# ===RETA*==="
	managedBlockEndMarker   = "# ==========="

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

	defaultRetaExportTemplate = `# ===RETA*===
# DO NOT EDIT THIS BLOCK — managed by reta (update with: reta init --update).
# reta-export-schema: v3
# Run:    make export[-code|-docs|-test|-<name>][-c]  (-c copies output to clipboard)
# Blocks: ##NEW <name> (-> export_<name>.md) | ##NEWTREE <name> (-> tree_<name>.md)
# Rules:  ##ONLY [FLAGS] | ##INCLUDE [FLAGS] | ##DETAILED [FLAGS] | ##HIDDEN [FLAGS] | ##TREE <name>
# Flags:  ALL CODE DOCS TESTS (combinable, default: ALL; priority: HIDDEN > DETAILED > ONLY/INCLUDE)
# Paths:  files/dirs/globs below rules; ##INCLUDE & ##NEWTREE force-include listed paths
# Tree:   excluded exts summarize inline (e.g. 3 .png, 4 .svg, +6 · 1450 bytes)
# ===========

##HIDDEN
.env
.env.local
.DS_Store
Thumbs.db
# exports/

##DETAILED
# data/
# logs/

# ##INCLUDE
# *.godot

# ##NEWTREE assets
# assets/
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
		"--max-total-size",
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
	dir := filepath.Dir(defaultOut)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return defaultOut
	}
	isRootDir := strings.TrimSpace(exportDir) == "."
	var bestPath string
	var bestMod int64
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".md" && ext != ".txt" {
			continue
		}
		if isRootDir && !isExportArtifactFile(name) && !(ext == ".md" && (strings.HasPrefix(name, "export_") || strings.HasPrefix(name, "tree_"))) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		mod := info.ModTime().UnixNano()
		candidate := filepath.Join(dir, entry.Name())
		if bestPath == "" || mod > bestMod || (mod == bestMod && equalPath(candidate, defaultOut)) {
			bestMod = mod
			bestPath = candidate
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

func hasV3DSLDirective(line string) bool {
	for _, kw := range []string{
		newProfileDirective,
		newTreeDirective,
		onlyRuleDirective,
		includeRuleDirective,
		detailedRuleDirective,
		hiddenRuleDirective,
		treeRefDirective,
	} {
		if _, ok := matchHashDirective(line, kw); ok {
			return true
		}
	}
	return false
}

func detectRetaExportVersion(raw string) int {
	hasManagedMarker := false
	hasV3Directive := false
	for _, rawLine := range strings.Split(normalizeText(raw), "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, schemaVersionHeaderPrefix) {
			verStr := strings.TrimSpace(strings.TrimPrefix(line, schemaVersionHeaderPrefix))
			if v, err := strconv.Atoi(verStr); err == nil && v > 0 {
				return v
			}
		}
		if line == managedBlockStartMarker {
			hasManagedMarker = true
		}
		if hasV3DSLDirective(line) {
			hasV3Directive = true
		}
	}
	if hasV3Directive {
		return CurrentConfigSchemaVersion
	}
	if hasManagedMarker {
		return 2
	}
	return 1
}

func extractRetaExportManagedBlock() string {
	lines := strings.Split(normalizeText(defaultRetaExportTemplate), "\n")
	startIdx, endIdx := -1, -1
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == managedBlockStartMarker && startIdx == -1 {
			startIdx = i
		} else if trimmed == managedBlockEndMarker && startIdx != -1 {
			endIdx = i
			break
		}
	}
	if startIdx != -1 && endIdx != -1 {
		return strings.Join(lines[startIdx:endIdx+1], "\n") + "\n"
	}
	return ""
}

func findRetaExportMarkers(lines []string) (startIdx, endIdx int, err error) {
	startIdx, endIdx = -1, -1
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == managedBlockStartMarker && startIdx == -1 {
			startIdx = i
		} else if trimmed == managedBlockEndMarker && startIdx != -1 && endIdx == -1 {
			endIdx = i
		}
	}
	if startIdx == -1 && endIdx == -1 {
		for _, raw := range lines {
			if strings.TrimSpace(raw) == managedBlockEndMarker {
				return -1, -1, fmt.Errorf("found '%s' without matching '%s' in %s", managedBlockEndMarker, managedBlockStartMarker, RetaExportFileName)
			}
		}
		return -1, -1, nil
	}
	if startIdx != -1 && endIdx == -1 {
		return -1, -1, fmt.Errorf("found '%s' without matching '%s' in %s", managedBlockStartMarker, managedBlockEndMarker, RetaExportFileName)
	}
	return startIdx, endIdx, nil
}

func stripLegacySchemaPreamble(lines []string) []string {
	out := make([]string, 0, len(lines))
	skippedLeadingBlank := true
	for _, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, schemaVersionHeaderPrefix) {
			continue
		}
		if skippedLeadingBlank && trimmed == "" {
			continue
		}
		skippedLeadingBlank = false
		out = append(out, ln)
	}
	return out
}

func isBlockHeaderLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		return true
	}
	if _, ok := matchHashDirective(trimmed, newProfileDirective); ok {
		return true
	}
	_, ok := matchHashDirective(trimmed, newTreeDirective)
	return ok
}

func ensureEnvSecretsHiddenInUpgrade(updated string) string {
	if strings.Contains(updated, "[default]") {
		if !strings.Contains(updated, "HIDDEN .env\n") && !strings.HasSuffix(strings.TrimSpace(updated), "HIDDEN .env") {
			updated = strings.Replace(updated, "[default]\n", "[default]\nHIDDEN .env\n", 1)
		}
		if !strings.Contains(updated, "HIDDEN .env.local") {
			updated = strings.Replace(updated, "[default]\n", "[default]\nHIDDEN .env.local\n", 1)
		}
		return updated
	}

	lines := strings.Split(strings.TrimSuffix(updated, "\n"), "\n")
	firstBlockIdx := len(lines)
	topHiddenIdx := -1
	hasEnv := false
	hasEnvLocal := false
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if isBlockHeaderLine(trimmed) {
			firstBlockIdx = i
			break
		}
		if _, ok := matchHashDirective(trimmed, hiddenRuleDirective); ok && topHiddenIdx == -1 {
			topHiddenIdx = i
		}
		if trimmed == ".env" {
			hasEnv = true
		}
		if trimmed == ".env.local" {
			hasEnvLocal = true
		}
	}

	if topHiddenIdx != -1 {
		var add []string
		if !hasEnv {
			add = append(add, ".env")
		}
		if !hasEnvLocal {
			add = append(add, ".env.local")
		}
		if len(add) == 0 {
			return updated
		}
		out := make([]string, 0, len(lines)+len(add))
		out = append(out, lines[:topHiddenIdx+1]...)
		out = append(out, add...)
		out = append(out, lines[topHiddenIdx+1:]...)
		return strings.Join(out, "\n") + "\n"
	}

	insertBlock := []string{hiddenRuleDirective, ".env", ".env.local"}
	out := make([]string, 0, len(lines)+len(insertBlock)+1)
	out = append(out, lines[:firstBlockIdx]...)
	if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
		out = append(out, "")
	}
	out = append(out, insertBlock...)
	if firstBlockIdx < len(lines) {
		if strings.TrimSpace(lines[firstBlockIdx]) != "" {
			out = append(out, "")
		}
		out = append(out, lines[firstBlockIdx:]...)
	}
	return strings.Join(out, "\n") + "\n"
}

func upgradeRetaExportToVersion(raw string, targetVer int) (string, bool, error) {
	normalized := normalizeText(raw)
	curVer := detectRetaExportVersion(normalized)
	managedBlock := strings.TrimRight(extractRetaExportManagedBlock(), "\n")
	newBlockLines := strings.Split(managedBlock, "\n")

	lines := strings.Split(strings.TrimSuffix(normalized, "\n"), "\n")
	startIdx, endIdx, err := findRetaExportMarkers(lines)
	if err != nil {
		return "", false, err
	}

	var combined []string
	if startIdx != -1 {
		combined = make([]string, 0, len(lines)-(endIdx-startIdx+1)+len(newBlockLines))
		combined = append(combined, lines[:startIdx]...)
		combined = append(combined, newBlockLines...)
		combined = append(combined, lines[endIdx+1:]...)
	} else {
		body := stripLegacySchemaPreamble(lines)
		combined = make([]string, 0, len(newBlockLines)+1+len(body))
		combined = append(combined, newBlockLines...)
		if len(body) > 0 && strings.TrimSpace(body[0]) != "" {
			combined = append(combined, "")
		}
		combined = append(combined, body...)
	}

	updated := strings.TrimRight(strings.Join(combined, "\n"), "\n \t") + "\n"
	if curVer < 2 && targetVer >= 2 {
		updated = ensureEnvSecretsHiddenInUpgrade(updated)
	}
	return updated, updated != normalized, nil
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
		upgraded, changed, upgErr := upgradeRetaExportToVersion(string(dslRaw), targetVer)
		if upgErr != nil {
			return ScaffoldPlan{}, upgErr
		}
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
				Summary: fmt.Sprintf("update %s managed block and schema v%d", RetaExportFileName, targetVer),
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

func isDirPathFlag(flag string) bool {
	switch flag {
	case "-r", "--root", "-d", "--dir":
		return true
	}
	return false
}

func isFilePathFlag(flag string) bool {
	switch flag {
	case "-o", "--output", "--include":
		return true
	}
	return false
}

func extractCompletionContext(args []string, cursorIdx int) (prevArg, prefix string) {
	if len(args) == 0 || cursorIdx < 0 {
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
	if isDirPathFlag(prevArg) {
		return CompletionResult{Directive: CompletionDirectiveFallbackDirs}
	}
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
