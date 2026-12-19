package retaexport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStarterTemplatesScaffoldAndMigrate(t *testing.T) {
	templates := StarterTemplates()
	if len(templates[".exportignore"]) == 0 || len(templates[".retaexport"]) == 0 {
		t.Fatalf("StarterTemplates missing expected templates")
	}
	if len(HygieneIgnorePatterns()) == 0 {
		t.Fatalf("HygieneIgnorePatterns must not be empty")
	}

	proj := t.TempDir()
	plan, err := Scaffold(ScaffoldOptions{Root: proj})
	if err != nil {
		t.Fatalf("Scaffold failed: %v", err)
	}
	if len(plan.Files) != 1 || plan.Files[0].Action != "create" || plan.Files[0].RelPath != RetaExportFileName {
		t.Fatalf("unexpected initial Scaffold plan: %+v", plan)
	}
	if _, statErr := os.Stat(filepath.Join(proj, RetaExportFileName)); !os.IsNotExist(statErr) {
		t.Fatal("Scaffold must not write directly to disk")
	}

	v1Content := "[default]\nHIDDEN *.log\n"
	updPlan, err := Scaffold(ScaffoldOptions{
		Update:        true,
		TargetVersion: CurrentConfigSchemaVersion,
		ExistingFiles: map[string][]byte{
			RetaExportFileName: []byte(v1Content),
			".exportignore":    []byte("secret.txt\n"),
		},
	})
	if err != nil {
		t.Fatalf("Scaffold update failed: %v", err)
	}
	if len(updPlan.Patches) != 2 {
		t.Fatalf("expected 2 patch ops, got %+v", updPlan.Patches)
	}
	assertContains(t, string(updPlan.Files[0].Content), managedBlockStartMarker)
	assertContains(t, string(updPlan.Files[0].Content), managedBlockEndMarker)
	assertContains(t, string(updPlan.Files[0].Content), schemaVersionHeaderPrefix+"3")
	assertContains(t, string(updPlan.Files[0].Content), "HIDDEN .env")
	assertContains(t, string(updPlan.Files[1].Content), DetailedHeading)

	staleBlock := strings.Join([]string{
		managedBlockStartMarker,
		"# old managed comment",
		managedBlockEndMarker,
		"",
		"##NEW custom",
		"##HIDDEN",
		"secrets/",
	}, "\n") + "\n"
	refreshPlan, err := Scaffold(ScaffoldOptions{
		Update:        true,
		TargetVersion: CurrentConfigSchemaVersion,
		ExistingFiles: map[string][]byte{
			RetaExportFileName: []byte(staleBlock),
		},
	})
	if err != nil {
		t.Fatalf("Scaffold managed block refresh failed: %v", err)
	}
	if len(refreshPlan.Patches) != 1 || refreshPlan.Files[0].Action != patchUpdate {
		t.Fatalf("expected managed block update, got %+v", refreshPlan)
	}
	refreshedText := string(refreshPlan.Files[0].Content)
	assertContains(t, refreshedText, "DO NOT EDIT THIS BLOCK")
	assertContains(t, refreshedText, "##NEW custom\n##HIDDEN\nsecrets/")
	if strings.Contains(refreshedText, "# old managed comment") {
		t.Fatalf("stale managed comment must be replaced:\n%s", refreshedText)
	}

	noopPlan, err := Scaffold(ScaffoldOptions{
		Update:        true,
		TargetVersion: CurrentConfigSchemaVersion,
		ExistingFiles: map[string][]byte{
			RetaExportFileName: []byte(defaultRetaExportTemplate),
		},
	})
	if err != nil || len(noopPlan.Patches) != 0 || noopPlan.Files[0].Action != "unchanged" {
		t.Fatalf("expected unchanged plan for up-to-date .retaexport, got %+v err=%v", noopPlan, err)
	}

	if _, badErr := Scaffold(ScaffoldOptions{
		Update:        true,
		TargetVersion: CurrentConfigSchemaVersion,
		ExistingFiles: map[string][]byte{
			RetaExportFileName: []byte(managedBlockStartMarker + "\n##HIDDEN\n.env\n"),
		},
	}); badErr == nil {
		t.Fatal("expected error for unclosed managed block marker")
	}

	writeTestFile(t, filepath.Join(proj, ".exportignore"), "secret.txt\n")
	migPlan, err := Migrate(MigrateOptions{Root: proj})
	if err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	if len(migPlan.Files) != 1 || migPlan.Files[0].RelPath != RetaExportFileName {
		t.Fatalf("unexpected Migrate plan: %+v", migPlan)
	}
	if _, statErr := os.Stat(filepath.Join(proj, RetaExportFileName)); !os.IsNotExist(statErr) {
		t.Fatal("Migrate must not write directly to disk")
	}

	newPath, migrated, err := MigrateLegacyConfig(proj)
	if err != nil {
		t.Fatalf("MigrateLegacyConfig failed: %v", err)
	}
	if filepath.Base(newPath) != RetaExportFileName {
		t.Fatalf("newPath = %q, want %s", newPath, RetaExportFileName)
	}
	assertContains(t, migrated, "##DETAILED\nsecret.txt")
}

func TestCompleteSignalsSanitizationAndTimeout(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, ".retaexport"), "##HIDDEN\n.env\n##NEW frontend\n##HIDDEN\nserver/\n##NEWTREE assets\nassets/\n")

	ctx := context.Background()
	opt := CompletionOptions{Root: proj}

	cases := []struct {
		name      string
		args      []string
		cursor    int
		wantDir   CompletionDirective
		wantMatch string
	}{
		{"profile_flag", []string{"--profile", "front"}, 1, CompletionDirectiveCandidates, "frontend"},
		{"format_flag", []string{"--format", "t"}, 1, CompletionDirectiveCandidates, "tiered"},
		{"subcommand_with_c_variant", []string{"export-front"}, 0, CompletionDirectiveCandidates, "export-frontend-c"},
		{"tree_subcommand_with_c_variant", []string{"export-asset"}, 0, CompletionDirectiveCandidates, "export-assets-c"},
		{"dir_flag_fallback", []string{"-r", "src/"}, 1, CompletionDirectiveFallbackDirs, ""},
		{"output_flag_fallback", []string{"-o", "out.md"}, 1, CompletionDirectiveFallbackFiles, ""},
		{"no_matches_signal", []string{"--profile", "zzz-missing"}, 1, CompletionDirectiveNoMatches, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Complete(ctx, tc.args, tc.cursor, opt)
			if res.Directive != tc.wantDir {
				t.Fatalf("Directive = %q, want %q (candidates=%v)", res.Directive, tc.wantDir, res.Candidates)
			}
			if tc.wantMatch != "" {
				assertContains(t, strings.Join(res.Candidates, ","), tc.wantMatch)
			}
			for _, cand := range res.Candidates {
				if strings.Contains(cand, ":") || strings.Contains(cand, "\x1b") {
					t.Fatalf("candidate %q contains raw colon or ANSI escape", cand)
				}
			}
		})
	}

	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()
	cancelledRes := Complete(cancelledCtx, []string{"export-"}, 0, opt)
	if cancelledRes.Directive != CompletionDirectiveNoMatches {
		t.Fatalf("cancelled Complete() directive = %q, want %q", cancelledRes.Directive, CompletionDirectiveNoMatches)
	}
}

func TestExportsHandoffAndDiagnoseSafety(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, ".retaexport"), "##HIDDEN\n.env\n##NEW frontend\n##HIDDEN\nserver/\n")

	expDir := ExportsDir(proj, "exports")
	if expDir != filepath.Join(resolveAbs(proj), "exports") {
		t.Fatalf("ExportsDir() = %q", expDir)
	}
	defaultOut := LatestExportPath(proj, "exports")
	if filepath.Base(defaultOut) != "project_export.md" {
		t.Fatalf("LatestExportPath() = %q", defaultOut)
	}

	diags := Diagnose(context.Background(), DoctorContext{
		Root:      proj,
		ExportDir: "exports",
		ClipboardCheck: func(context.Context) error {
			return errors.New("headless CI: xclip unavailable")
		},
	})
	foundSkippedClip := false
	for _, d := range diags {
		if d.Status == DiagnosticError {
			t.Fatalf("unexpected error diagnostic: %+v", d)
		}
		if d.Name == "clipboard" && d.Status == DiagnosticSkipped {
			foundSkippedClip = true
		}
	}
	if !foundSkippedClip {
		t.Fatalf("expected optional clipboard failure to report DiagnosticSkipped: %+v", diags)
	}

	panicDiags := Diagnose(context.Background(), DoctorContext{
		Root:    proj,
		HomeDir: func() (string, error) { panic("boom") },
	})
	foundPanicErr := false
	for _, d := range panicDiags {
		if d.Name == "root" && d.Status == DiagnosticError {
			foundPanicErr = true
		}
	}
	if !foundPanicErr {
		t.Fatalf("expected panic to be recovered as DiagnosticError: %+v", panicDiags)
	}

	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	skipDiags := Diagnose(cancelledCtx, DoctorContext{Root: proj})
	for _, d := range skipDiags {
		if d.Status != DiagnosticSkipped {
			t.Fatalf("expected DiagnosticSkipped on cancelled ctx, got %+v", d)
		}
	}

	writeTestFile(t, filepath.Join(proj, ".retaexport"), "[broken\n")
	badDiags := Diagnose(context.Background(), DoctorContext{Root: proj, ExportDir: "exports"})
	foundErr := false
	for _, d := range badDiags {
		if d.Name == "config" && d.Status == DiagnosticError {
			foundErr = true
		}
	}
	if !foundErr {
		t.Fatalf("expected config error diagnostic for malformed .retaexport: %+v", badDiags)
	}
}
