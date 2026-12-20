package retaexport

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAndValidateRetaExport(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantErr   bool
		errSubstr string
	}{
		{
			name: "valid_v3_rules_flags_and_blocks",
			raw: strings.Join([]string{
				"##HIDDEN",
				".env",
				"##DETAILED CODE DOCS",
				"logs/",
				"##INCLUDE TESTS",
				"fixtures/*.dat",
				"",
				"##NEWTREE assets",
				"assets/",
				"",
				"##NEW client-only",
				"##TREE assets",
				"##HIDDEN",
				"server/",
			}, "\n"),
			wantErr: false,
		},
		{
			name: "valid_legacy_multi_profile_with_inheritance",
			raw: strings.Join([]string{
				"[default]",
				"HIDDEN .env",
				"DETAILED logs/",
				"INCLUDE **/*.proto",
				"",
				"[client-only]",
				"extends = default",
				"format = tiered",
				"HIDDEN server/",
				"HIDDEN !server/shared.go",
			}, "\n"),
			wantErr: false,
		},
		{
			name:      "directive_outside_profile",
			raw:       "HIDDEN .env\n",
			wantErr:   true,
			errSubstr: "line 1 [error]: directive outside any [profile] section",
		},
		{
			name:      "bare_path_outside_rule",
			raw:       "src/main.go\n",
			wantErr:   true,
			errSubstr: "path outside rule section",
		},
		{
			name:      "unknown_rule_flag",
			raw:       "##INCLUDE BOGUS\n*.txt\n",
			wantErr:   true,
			errSubstr: `unknown rule flag "BOGUS"`,
		},
		{
			name:      "missing_tree_reference",
			raw:       "##NEW api\n##TREE missing\n",
			wantErr:   true,
			errSubstr: "unknown tree [missing] referenced by ##TREE",
		},
		{
			name:      "block_name_collision_new_and_newtree",
			raw:       "##NEWTREE assets\nassets/\n##NEW assets\n##HIDDEN\ntmp/\n",
			wantErr:   true,
			errSubstr: "conflicts with earlier definition",
		},
		{
			name:      "unclosed_header",
			raw:       "[docs\nINCLUDE *.md\n",
			wantErr:   true,
			errSubstr: "line 1 [error]: unclosed profile header",
		},
		{
			name:      "unknown_directive",
			raw:       "[default]\nEXCLUDE *.log\n",
			wantErr:   true,
			errSubstr: "line 2 [error]: unknown directive",
		},
		{
			name:      "empty_negation",
			raw:       "[default]\nINCLUDE !\n",
			wantErr:   true,
			errSubstr: "line 2 [error]: empty pattern after negation",
		},
		{
			name:      "cyclic_extends",
			raw:       "[a]\nextends = b\n[b]\nextends = a\n",
			wantErr:   true,
			errSubstr: "cyclic profile inheritance",
		},
		{
			name:      "unknown_extends_target",
			raw:       "[custom]\nextends = missing_base\n",
			wantErr:   true,
			errSubstr: "unknown profile [missing_base]",
		},
		{
			name:      "reserved_c_via_new_directive",
			raw:       "##NEW c\n##HIDDEN\n.env\n",
			wantErr:   true,
			errSubstr: `profile name "c" is reserved`,
		},
		{
			name:      "reserved_code_via_new_directive",
			raw:       "##NEW code\n##HIDDEN\ndocs/\n",
			wantErr:   true,
			errSubstr: `profile name "code" is reserved`,
		},
		{
			name:      "reserved_docs_via_newtree_directive",
			raw:       "##NEWTREE docs\ndocs/\n",
			wantErr:   true,
			errSubstr: `profile name "docs" is reserved`,
		},
		{
			name:      "reserved_code_via_section_header",
			raw:       "[code]\nHIDDEN docs/\n",
			wantErr:   true,
			errSubstr: `profile name "code" is reserved`,
		},
		{
			name:      "suffix_dash_c_via_new_directive",
			raw:       "##NEW frontend-c\n##HIDDEN\nbackend/\n",
			wantErr:   true,
			errSubstr: "cannot end with '-c'",
		},
		{
			name:      "suffix_dash_c_via_section_header",
			raw:       "[frontend-c]\nHIDDEN backend/\n",
			wantErr:   true,
			errSubstr: "cannot end with '-c'",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, issues := ParseRetaExport(tc.raw)
			issues = append(issues, ValidateRetaExport(cfg)...)
			errs := filterDSLErrors(issues)
			if tc.wantErr {
				if len(errs) == 0 {
					t.Fatalf("expected validation error, got none")
				}
				assertContains(t, formatDSLIssues(errs), tc.errSubstr)
				return
			}
			if len(errs) > 0 {
				t.Fatalf("unexpected validation errors: %v", errs)
			}
		})
	}
}

func TestV3FlagsPriorityAndNewBlocks(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "src", "main.go"), "package main\nfunc main() {}\n")
	writeTestFile(t, filepath.Join(proj, "src", "secret.go"), "package main\nfunc hiddenFn() {}\n")
	writeTestFile(t, filepath.Join(proj, "src", "detail.go"), "package main\nfunc detailFn() {}\n")
	writeTestFile(t, filepath.Join(proj, "src", "extra.custom"), "custom-data\n")
	writeTestFile(t, filepath.Join(proj, "docs", "guide.md"), "# Public Guide\n")
	writeTestFile(t, filepath.Join(proj, "docs", "internal.md"), "# Internal\n")
	writeTestFile(t, filepath.Join(proj, "tests", "app_test.go"), "package main\nfunc TestX() {}\n")
	writeTestFile(t, filepath.Join(proj, "tests", "fixture.dat"), "test-fixture\n")
	writeTestFile(t, filepath.Join(proj, "assets", "icon.png"), "png")

	writeTestFile(t, filepath.Join(proj, ".retaexport"), strings.Join([]string{
		"##HIDDEN",
		"src/secret.go",
		"",
		"##HIDDEN DOCS",
		"docs/internal.md",
		"",
		"##DETAILED",
		"src/detail.go",
		"",
		"##INCLUDE",
		"src/secret.go", // must lose to HIDDEN
		"src/detail.go", // must lose to DETAILED
		"",
		"##INCLUDE CODE",
		"src/extra.custom",
		"",
		"##INCLUDE TESTS",
		"tests/fixture.dat",
		"",
		"##NEWTREE assets",
		"assets/",
		"",
		"##NEW backend",
		"##TREE assets",
		"##HIDDEN",
		"docs/",
		"tests/",
	}, "\n")+"\n")

	deps, _ := testDeps(t)
	var copiedPath string
	deps.CopyFile = func(path string) error {
		copiedPath = path
		return nil
	}

	// Default export: priority HIDDEN > DETAILED > INCLUDE, CODE-only rule ignored here.
	assertExitCode(t, RunInvocationWithDeps("export", []string{"-r", proj}, deps), 0)
	defOut := readTestFile(t, filepath.Join(proj, "exports", "project_export.md"))
	assertContains(t, defOut, "src/main.go")
	assertContains(t, defOut, "docs/internal.md") // only hidden in DOCS
	assertContains(t, defOut, "## `src/detail.go`\n\nSize:")
	assertContains(t, defOut, "_(Content was not included by reta export)_")
	assertNotContains(t, defOut, "hiddenFn")
	assertNotContains(t, defOut, "detailFn")
	assertNotContains(t, defOut, "- `src/secret.go`")
	assertNotContains(t, defOut, "## `src/secret.go`")
	assertNotContains(t, defOut, "custom-data")

	// Code export: CODE rules apply.
	assertExitCode(t, RunInvocationWithDeps("export-code", []string{"-r", proj}, deps), 0)
	codeOut := readTestFile(t, filepath.Join(proj, "exports", "project_export.md"))
	assertContains(t, codeOut, "custom-data")
	assertNotContains(t, codeOut, "docs/guide.md")

	// Docs export: DOCS rules apply.
	assertExitCode(t, RunInvocationWithDeps("export-docs", []string{"-r", proj}, deps), 0)
	docsOut := readTestFile(t, filepath.Join(proj, "exports", "project_export.md"))
	assertContains(t, docsOut, "docs/guide.md")
	assertNotContains(t, docsOut, "docs/internal.md")

	// Tests export: TESTS rules apply.
	assertExitCode(t, RunInvocationWithDeps("export-tests", []string{"-r", proj}, deps), 0)
	testsOut := readTestFile(t, filepath.Join(proj, "exports", "project_export.md"))
	assertContains(t, testsOut, "tests/app_test.go")
	assertContains(t, testsOut, "test-fixture")

	// ##NEW backend -> export_backend.md with embedded ##TREE assets + clipboard copy.
	assertExitCode(t, RunInvocationWithDeps("export-backend-c", []string{"-r", proj}, deps), 0)
	backendPath := resolveAbs(filepath.Join(proj, "exports", "export_backend.md"))
	if copiedPath != backendPath {
		t.Fatalf("CopyFile called with %q, want %q", copiedPath, backendPath)
	}
	backendOut := readTestFile(t, backendPath)
	assertContains(t, backendOut, "## Tree: `assets`")
	assertContains(t, backendOut, "1 .png")
	assertContains(t, backendOut, "src/main.go")
	assertNotContains(t, backendOut, "docs/guide.md")
}

func TestDSLNegationInheritanceAndPresets(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "README.md"), "# Docs\n")
	writeTestFile(t, filepath.Join(proj, "docs", "guide.md"), "# Guide\n")
	writeTestFile(t, filepath.Join(proj, "docs", "internal.md"), "# Secret\n")
	writeTestFile(t, filepath.Join(proj, "src", "app.go"), "package main\nfunc main() {}\n")
	writeTestFile(t, filepath.Join(proj, "src", "app_test.go"), "package main\nfunc TestApp() {}\n")
	writeTestFile(t, filepath.Join(proj, "server", "api.go"), "package server\n")
	writeTestFile(t, filepath.Join(proj, "server", "shared.go"), "package server\n")
	writeTestFile(t, filepath.Join(proj, "client", "ui.ts"), "export function render() {}\n")
	writeTestFile(t, filepath.Join(proj, ".retaexport"), strings.Join([]string{
		"[default]",
		"HIDDEN .env",
		"",
		"[client-only]",
		"extends = default",
		"HIDDEN server/",
		"HIDDEN !server/shared.go",
		"",
		"[docs]",
		"extends = docs",
		"HIDDEN docs/internal.md",
	}, "\n")+"\n")

	deps, _ := testDeps(t)
	var copiedPath string
	deps.CopyFile = func(path string) error {
		copiedPath = path
		return nil
	}

	assertExitCode(t, RunInvocationWithDeps("export-client-only-c", []string{"-r", proj}, deps), 0)
	outPath := resolveAbs(filepath.Join(proj, "exports", "project_export.md"))
	if copiedPath != outPath {
		t.Fatalf("CopyFile called with %q, want %q", copiedPath, outPath)
	}
	clientOut := readTestFile(t, outPath)
	assertContains(t, clientOut, "client/ui.ts")
	assertContains(t, clientOut, "## `server/shared.go`")
	assertNotContains(t, clientOut, "server/api.go")

	assertExitCode(t, RunInvocationWithDeps("export-docs", []string{"-r", proj}, deps), 0)
	docsOut := readTestFile(t, outPath)
	assertContains(t, docsOut, "docs/guide.md")
	assertContains(t, docsOut, "README.md")
	assertNotContains(t, docsOut, "docs/internal.md")
	assertNotContains(t, docsOut, "client/ui.ts")

	assertExitCode(t, RunInvocationWithDeps("export-tests", []string{"-r", proj}, deps), 0)
	testsOut := readTestFile(t, outPath)
	assertContains(t, testsOut, "src/app_test.go")
	assertNotContains(t, testsOut, "src/app.go")

	writeTestFile(t, filepath.Join(proj, "reta-apply", "web", "app.ts"), "export const webSecret = 1;\n")
	writeTestFile(t, filepath.Join(proj, "reta-apply", "web", "types.ts"), "export type SharedType = string;\n")
	writeTestFile(t, filepath.Join(proj, ".retaexport"), strings.Join([]string{
		"##DETAILED",
		"reta-apply/web",
		"!reta-apply/web/types.ts",
	}, "\n")+"\n")
	assertExitCode(t, RunInvocationWithDeps("export", []string{"-r", proj}, deps), 0)
	negDirOut := readTestFile(t, outPath)
	assertContains(t, negDirOut, "SharedType")
	assertContains(t, negDirOut, "## `reta-apply/web/app.ts`")
	assertNotContains(t, negDirOut, "webSecret")
}

func TestSubcommandInvocationAndLegacyFallback(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "main.go"), "package main\nfunc main() {}\n")
	writeTestFile(t, filepath.Join(proj, "main_test.go"), "package main\n")
	writeTestFile(t, filepath.Join(proj, "docs", "note.md"), "# Note\n")

	deps, _ := testDeps(t)
	assertExitCode(t, RunWithDeps([]string{"export-code", "-r", proj}, deps), 0)
	codeOut := readTestFile(t, filepath.Join(proj, "exports", "project_export.md"))
	assertContains(t, codeOut, "main.go")
	assertNotContains(t, codeOut, "main_test.go")
	assertNotContains(t, codeOut, "docs/note.md")

	assertExitCode(t, RunInvocationWithDeps("export-c", []string{"-r", proj}, deps), 1)

	var copiedPath string
	deps.CopyFile = func(path string) error {
		copiedPath = path
		return nil
	}
	assertExitCode(t, RunInvocationWithDeps("export-c", []string{"-r", proj}, deps), 0)
	wantExportPath := resolveAbs(filepath.Join(proj, "exports", "project_export.md"))
	if copiedPath != wantExportPath {
		t.Fatalf("export-c CopyFile called with %q, want %q", copiedPath, wantExportPath)
	}

	writeTestFile(t, filepath.Join(proj, ".retaexport"), "##NEW c\n##HIDDEN\n.env\n")
	err := RunWithDeps([]string{"-r", proj}, deps)
	assertExitCode(t, err, 1)
	assertContains(t, err.Error(), "reserved")

	writeTestFile(t, filepath.Join(proj, ".retaexport"), "##NEW backend-c\n##HIDDEN\nclient/\n")
	err = RunWithDeps([]string{"-r", proj}, deps)
	assertExitCode(t, err, 1)
	assertContains(t, err.Error(), "-c")
}
