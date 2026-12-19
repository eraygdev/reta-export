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
			name: "valid_multi_profile_with_inheritance",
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
			raw:       "##NEW c\nHIDDEN .env\n",
			wantErr:   true,
			errSubstr: `profile name "c" is reserved`,
		},
		{
			name:      "reserved_code_via_new_directive",
			raw:       "##NEW code\nHIDDEN docs/\n",
			wantErr:   true,
			errSubstr: `profile name "code" is reserved`,
		},
		{
			name:      "reserved_code_via_section_header",
			raw:       "[code]\nHIDDEN docs/\n",
			wantErr:   true,
			errSubstr: `profile name "code" is reserved`,
		},
		{
			name:      "suffix_dash_c_via_new_directive",
			raw:       "##NEW frontend-c\nHIDDEN backend/\n",
			wantErr:   true,
			errSubstr: "cannot end with '-c'",
		},
		{
			name:      "suffix_dash_c_via_section_header",
			raw:       "[frontend-c]\nHIDDEN backend/\n",
			wantErr:   true,
			errSubstr: "cannot end with '-c'",
		},
		{
			name: "valid_new_directive_syntax",
			raw: strings.Join([]string{
				"##NEW client-only",
				"extends = default",
				"HIDDEN server/",
			}, "\n"),
			wantErr: false,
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
		"INCLUDE server/shared.go",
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
	outPath := filepath.Join(proj, "exports", "project_export.md")
	if copiedPath != outPath {
		t.Fatalf("CopyFile called with %q, want %q", copiedPath, outPath)
	}
	clientOut := readTestFile(t, outPath)
	assertContains(t, clientOut, "client/ui.ts")
	assertContains(t, clientOut, "server/shared.go")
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
	if copiedPath != filepath.Join(proj, "exports", "project_export.md") {
		t.Fatalf("export-c CopyFile called with %q", copiedPath)
	}

	writeTestFile(t, filepath.Join(proj, ".retaexport"), "##NEW c\nHIDDEN .env\n")
	err := RunWithDeps([]string{"-r", proj}, deps)
	assertExitCode(t, err, 1)
	assertContains(t, err.Error(), "reserved")

	writeTestFile(t, filepath.Join(proj, ".retaexport"), "##NEW backend-c\nHIDDEN client/\n")
	err = RunWithDeps([]string{"-r", proj}, deps)
	assertExitCode(t, err, 1)
	assertContains(t, err.Error(), "-c")
}
