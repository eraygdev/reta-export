package retaexport

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestNewTreeBlockAndInlineExcludedSummary(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "src", "app.go"), "package main\n")
	writeTestFile(t, filepath.Join(proj, "assets", "manifest.json"), "{}\n")
	writeTestFile(t, filepath.Join(proj, "assets", "icons", "index.ts"), "export {};\n")
	for _, name := range []string{"a.svg", "b.svg", "c.svg", "d.svg"} {
		writeTestFile(t, filepath.Join(proj, "assets", "icons", name), strings.Repeat("s", 100))
	}
	for _, name := range []string{"1.png", "2.png", "3.png"} {
		writeTestFile(t, filepath.Join(proj, "assets", "icons", name), strings.Repeat("p", 150))
	}
	for _, name := range []string{"f1.woff2", "f2.woff2", "a.ico", "b.ico", "c.webp", "d.dat"} {
		writeTestFile(t, filepath.Join(proj, "assets", "icons", name), strings.Repeat("x", 100))
	}
	writeTestFile(t, filepath.Join(proj, "assets", "secret.png"), "hidden-png")
	writeTestFile(t, filepath.Join(proj, ".env"), "SECRET=1\n")

	writeTestFile(t, filepath.Join(proj, ".retaexport"), strings.Join([]string{
		"##HIDDEN",
		".env",
		"",
		"##NEWTREE assets",
		"assets/",
		"##HIDDEN",
		"assets/secret.png",
	}, "\n")+"\n")

	deps, _ := testDeps(t)
	var copiedPath string
	deps.CopyFile = func(path string) error {
		copiedPath = path
		return nil
	}

	assertExitCode(t, RunInvocationWithDeps("export-assets-c", []string{"-r", proj}, deps), 0)
	treePath := resolveAbs(filepath.Join(proj, "exports", "tree_assets.md"))
	if copiedPath != treePath {
		t.Fatalf("CopyFile called with %q, want %q", copiedPath, treePath)
	}

	out := readTestFile(t, treePath)
	assertContains(t, out, "# Project Tree — ")
	assertContains(t, out, "assets/")
	assertContains(t, out, "manifest.json")
	assertContains(t, out, "index.ts")
	assertContains(t, out, "[4 .svg, 3 .png, +6 · 1450 bytes]")
	assertNotContains(t, out, "src/")
	assertNotContains(t, out, "secret.png")
	assertNotContains(t, out, ".env")
}

func TestNewTreeExplicitIncludeAndDetailed(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "main.go"), "package main\n")
	writeTestFile(t, filepath.Join(proj, "logs", "app.log"), "line1\n")
	writeTestFile(t, filepath.Join(proj, "media", "logo.svg"), "<svg/>")
	writeTestFile(t, filepath.Join(proj, "media", "photo.png"), "png")

	writeTestFile(t, filepath.Join(proj, ".retaexport"), strings.Join([]string{
		"##NEWTREE overview",
		"##INCLUDE",
		"*.svg",
		"##DETAILED",
		"logs/",
	}, "\n")+"\n")

	deps, _ := testDeps(t)
	assertExitCode(t, RunInvocationWithDeps("export-overview", []string{"-r", proj}, deps), 0)
	out := readTestFile(t, filepath.Join(proj, "exports", "tree_overview.md"))
	assertContains(t, out, "main.go")
	assertContains(t, out, "logs/ (6.0 B, omitted)")
	assertContains(t, out, "logo.svg")
	assertContains(t, out, "[1 .png · 3 bytes]")
}

func TestNewTreeDirTargetWithoutTrailingSlashAndSiblingExports(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "exports", "old.md"), "root-export")
	writeTestFile(t, filepath.Join(proj, "reta-apply", "web", "app.ts"), "export {};\n")
	writeTestFile(t, filepath.Join(proj, "reta-apply", "exports", "old.md"), "apply-export")
	writeTestFile(t, filepath.Join(proj, "reta-system", "main.go"), "package main\nfunc main() {}\n")
	writeTestFile(t, filepath.Join(proj, "reta-system", "internal", "svc.go"), "package internal\n")
	writeTestFile(t, filepath.Join(proj, "reta-system", "exports", "prev.md"), "system-export")

	writeTestFile(t, filepath.Join(proj, ".retaexport"), strings.Join([]string{
		"##NEW noweb",
		"##TREE hi",
		"##DETAILED",
		"reta-apply/web",
		"",
		"##NEWTREE hi",
		"reta-system",
	}, "\n")+"\n")

	deps, _ := testDeps(t)
	assertExitCode(t, RunInvocationWithDeps("export-noweb", []string{"-r", proj}, deps), 0)
	out := readTestFile(t, filepath.Join(proj, "exports", "export_noweb.md"))

	treeSection, _, _ := strings.Cut(out, "## Contents")
	assertContains(t, treeSection, "## Tree: `hi`")
	assertContains(t, treeSection, "reta-system/")
	assertContains(t, treeSection, "main.go")
	assertContains(t, treeSection, "svc.go")
	assertContains(t, treeSection, "exports/ (13.0 B, omitted)")
	assertNotContains(t, treeSection, "reta-apply/")
	assertNotContains(t, out, "root-export")
	assertContains(t, out, "## `reta-apply/web/`")
}
