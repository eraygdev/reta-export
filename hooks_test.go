package retaexport

import (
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

	proj := t.TempDir()
	dryRes, err := Scaffold(proj, false, true)
	if err != nil || len(dryRes) != 1 || dryRes[0].Action != "would_create" {
		t.Fatalf("Scaffold dry-run = (%+v, %v), want would_create", dryRes, err)
	}
	if _, statErr := os.Stat(filepath.Join(proj, RetaExportFileName)); !os.IsNotExist(statErr) {
		t.Fatal("dry-run must not write files")
	}

	createRes, err := Scaffold(proj, false, false)
	if err != nil || len(createRes) != 1 || createRes[0].Action != "created" {
		t.Fatalf("Scaffold create = (%+v, %v), want created", createRes, err)
	}

	writeTestFile(t, filepath.Join(proj, ".exportignore"), "secret.txt\n")
	updRes, err := Scaffold(proj, true, false)
	if err != nil || len(updRes) != 2 || updRes[1].Action != "updated" {
		t.Fatalf("Scaffold update = (%+v, %v), want updated", updRes, err)
	}

	newPath, migrated, err := MigrateLegacyConfig(proj)
	if err != nil {
		t.Fatalf("MigrateLegacyConfig failed: %v", err)
	}
	if filepath.Base(newPath) != RetaExportFileName {
		t.Fatalf("newPath = %q, want %s", newPath, RetaExportFileName)
	}
	assertContains(t, migrated, "[default]")
	assertContains(t, migrated, "DETAILED secret.txt")
}

func TestExportsHandoffCompleteAndDiagnose(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, ".retaexport"), "[default]\nHIDDEN .env\n[frontend]\nextends = default\n")

	expDir := ExportsDir(proj, "exports")
	if expDir != filepath.Join(resolveAbs(proj), "exports") {
		t.Fatalf("ExportsDir() = %q", expDir)
	}
	defaultOut := LatestExportPath(proj, "exports")
	if filepath.Base(defaultOut) != "project_export.md" {
		t.Fatalf("LatestExportPath() = %q", defaultOut)
	}

	profileCompletions := Complete(CompletionRequest{
		Root:   proj,
		Args:   []string{"--profile"},
		Prefix: "front",
	})
	if strings.Join(profileCompletions, ",") != "frontend" {
		t.Fatalf("Complete(--profile front) = %v", profileCompletions)
	}

	formatCompletions := Complete(CompletionRequest{
		Root:   proj,
		Args:   []string{"--format"},
		Prefix: "t",
	})
	if strings.Join(formatCompletions, ",") != "tiered" {
		t.Fatalf("Complete(--format t) = %v", formatCompletions)
	}

	diags := Diagnose(DoctorContext{Root: proj, ExportDir: "exports"})
	for _, d := range diags {
		if d.Status == DiagnosticError {
			t.Fatalf("unexpected error diagnostic: %+v", d)
		}
	}

	writeTestFile(t, filepath.Join(proj, ".retaexport"), "[broken\n")
	badDiags := Diagnose(DoctorContext{Root: proj, ExportDir: "exports"})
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
