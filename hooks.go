package retaexport

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// DiagnosticOK indicates a passing diagnostic check.
	DiagnosticOK = "ok"
	// DiagnosticWarn indicates a non-fatal diagnostic warning.
	DiagnosticWarn = "warn"
	// DiagnosticError indicates a failing diagnostic check.
	DiagnosticError = "error"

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
Thumbs.db
# DETAILED data/
# DETAILED logs/
# INCLUDE *.godot

[docs]
extends = docs

[test]
extends = test
`
)

var cliCompletionFlags = []string{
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
	"--warn-mb",
}

var cliCompletionFormats = []string{
	formatFull,
	formatRepoMap,
	formatTiered,
}

// ScaffoldResult reports the outcome for a single scaffolded template file.
type ScaffoldResult struct {
	Path   string
	Action string
}

// CompletionRequest describes the context for dynamic shell/CLI completion.
type CompletionRequest struct {
	Root    string
	CmdName string
	Args    []string
	Prefix  string
}

// DoctorContext configures host diagnostics for reta-export.
type DoctorContext struct {
	Root      string
	ExportDir string
	HomeDir   func() (string, error)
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

// StarterTemplates returns built-in starter template contents keyed by relative filename.
func StarterTemplates() map[string][]byte {
	return map[string][]byte{
		".exportignore": []byte(defaultExportIgnoreTemplate),
		".retaexport":   []byte(defaultRetaExportTemplate),
	}
}

// Scaffold initializes or updates starter export config templates in dir.
func Scaffold(dir string, isUpdate, isDryRun bool) ([]ScaffoldResult, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("scaffold target directory cannot be empty")
	}
	absDir := resolveAbs(dir)
	var results []ScaffoldResult

	retaExportPath := filepath.Join(absDir, RetaExportFileName)
	if _, err := os.Stat(retaExportPath); os.IsNotExist(err) {
		action := "created"
		if isDryRun {
			action = "would_create"
		} else {
			if mkErr := os.MkdirAll(absDir, defaultDirPerm); mkErr != nil {
				return nil, fmt.Errorf("creating directory %s: %w", absDir, mkErr)
			}
			if wrErr := os.WriteFile(retaExportPath, []byte(defaultRetaExportTemplate), defaultFilePerm); wrErr != nil {
				return nil, fmt.Errorf("writing %s: %w", retaExportPath, wrErr)
			}
		}
		results = append(results, ScaffoldResult{Path: retaExportPath, Action: action})
	} else if err == nil {
		results = append(results, ScaffoldResult{Path: retaExportPath, Action: "unchanged"})
	} else {
		return nil, fmt.Errorf("checking %s: %w", retaExportPath, err)
	}

	legacyPath := filepath.Join(absDir, ".exportignore")
	if raw, err := os.ReadFile(legacyPath); err == nil && isUpdate {
		updated, changed := EnsureExportIgnoreSections(string(raw))
		if changed {
			action := "updated"
			if isDryRun {
				action = "would_update"
			} else if wrErr := os.WriteFile(legacyPath, []byte(updated), defaultFilePerm); wrErr != nil {
				return nil, fmt.Errorf("updating %s: %w", legacyPath, wrErr)
			}
			results = append(results, ScaffoldResult{Path: legacyPath, Action: action})
		} else {
			results = append(results, ScaffoldResult{Path: legacyPath, Action: "unchanged"})
		}
	}

	return results, nil
}

// MigrateLegacyConfig converts root/.exportignore into root/.retaexport content.
func MigrateLegacyConfig(root string) (newPath, content string, err error) {
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	absRoot := resolveAbs(root)
	legacyPath := filepath.Join(absRoot, ".exportignore")
	raw, readErr := os.ReadFile(legacyPath)
	if readErr != nil {
		return "", "", fmt.Errorf("reading legacy config %s: %w", legacyPath, readErr)
	}
	return filepath.Join(absRoot, RetaExportFileName), ConvertExportIgnoreToRetaExport(string(raw)), nil
}

func filterByPrefix(candidates []string, prefix string) []string {
	seen := make(map[string]bool, len(candidates))
	var out []string
	for _, c := range candidates {
		if prefix != "" && !strings.HasPrefix(c, prefix) {
			continue
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// Complete returns sorted completion candidates for CLI flags, formats, and profiles.
func Complete(req CompletionRequest) []string {
	root := req.Root
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	cfg, _, _, _ := loadRetaExport(resolveAbs(root))
	profiles := AvailableProfiles(cfg)

	if len(req.Args) > 0 {
		prev := req.Args[len(req.Args)-1]
		switch prev {
		case "--format":
			return filterByPrefix(cliCompletionFormats, req.Prefix)
		case "-p", "--profile":
			return filterByPrefix(profiles, req.Prefix)
		}
	}

	if strings.HasPrefix(req.Prefix, "-") {
		return filterByPrefix(cliCompletionFlags, req.Prefix)
	}

	var candidates []string
	candidates = append(candidates, cliCompletionFlags...)
	candidates = append(candidates, "export", "export-clean", "export-clean-exports", "export-c")
	for _, p := range profiles {
		candidates = append(candidates, "export-"+p, "export-"+p+"-c")
	}
	if strings.HasPrefix(req.Prefix, "export-") || req.CmdName == "" {
		return filterByPrefix(candidates, req.Prefix)
	}
	return filterByPrefix(append(candidates, profiles...), req.Prefix)
}

// Diagnose runs health checks for export directories, config syntax, and token estimator.
func Diagnose(ctx DoctorContext) []Diagnostic {
	root := ctx.Root
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	homeFn := ctx.HomeDir
	if homeFn == nil {
		homeFn = os.UserHomeDir
	}
	absRoot := resolveAbs(root)
	var diags []Diagnostic

	if isDangerousPath(absRoot, homeFn) {
		diags = append(diags, Diagnostic{
			Name:    "root",
			Status:  DiagnosticError,
			Message: fmt.Sprintf("refusing protected root path: %s", absRoot),
		})
	} else if info, err := os.Stat(absRoot); err != nil || !info.IsDir() {
		diags = append(diags, Diagnostic{
			Name:    "root",
			Status:  DiagnosticError,
			Message: fmt.Sprintf("project root is not accessible: %s", absRoot),
		})
	} else {
		diags = append(diags, Diagnostic{
			Name:    "root",
			Status:  DiagnosticOK,
			Message: fmt.Sprintf("project root accessible: %s", absRoot),
		})
	}

	exportsDir := filepath.Dir(resolveOutputFromDir(absRoot, ctx.ExportDir, homeFn))
	if info, err := os.Stat(exportsDir); err == nil {
		if info.IsDir() {
			diags = append(diags, Diagnostic{
				Name:    "exports_dir",
				Status:  DiagnosticOK,
				Message: fmt.Sprintf("exports directory ready: %s", exportsDir),
			})
		} else {
			diags = append(diags, Diagnostic{
				Name:    "exports_dir",
				Status:  DiagnosticError,
				Message: fmt.Sprintf("exports path is not a directory: %s", exportsDir),
			})
		}
	} else {
		diags = append(diags, Diagnostic{
			Name:    "exports_dir",
			Status:  DiagnosticOK,
			Message: fmt.Sprintf("exports directory will be created on export: %s", exportsDir),
		})
	}

	diags = append(diags, diagnoseConfigHealth(absRoot))

	probe := estimateTokens("package main\nfunc main() { println(\"ok\") }\n")
	if probe.ChatGPT > 0 && probe.Gemini > 0 && probe.Claude > 0 {
		diags = append(diags, Diagnostic{
			Name:    "token_estimator",
			Status:  DiagnosticOK,
			Message: "token estimator operational (ChatGPT, Gemini, Claude)",
		})
	} else {
		diags = append(diags, Diagnostic{
			Name:    "token_estimator",
			Status:  DiagnosticError,
			Message: "token estimator failed self-check",
		})
	}

	return diags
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
