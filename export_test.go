package retaexport

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func setTempHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	return home
}

func writeTestFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(b)
}

func assertExitCode(t *testing.T, err error, want int) {
	t.Helper()
	if want == 0 {
		if err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
		return
	}
	var ec ExitCoder
	if !errors.As(err, &ec) || ec.ExitCode() != want {
		t.Fatalf("expected exit code %d, got %v", want, err)
	}
}

func assertContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Fatalf("expected output to contain %q:\n%s", needle, haystack)
	}
}

func assertNotContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if strings.Contains(haystack, needle) {
		t.Fatalf("expected output not to contain %q:\n%s", needle, haystack)
	}
}

func feedStdin(t *testing.T, input string) {
	t.Helper()
	orig := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Stdin = orig
		_ = r.Close()
	})
	os.Stdin = r
	go func() {
		_, _ = w.Write([]byte(input))
		_ = w.Close()
	}()
}

func testDeps(t *testing.T) (Deps, *bytes.Buffer) {
	t.Helper()
	deps, out, _ := testDepsStreams(t)
	return deps, out
}

func testDepsStreams(t *testing.T) (Deps, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	var errOut bytes.Buffer
	return Deps{
		Stdout:  &out,
		Stderr:  &errOut,
		HomeDir: os.UserHomeDir,
	}, &out, &errOut
}

func requireMarkerSignature(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, ".retasign")); err != nil {
		return fmt.Errorf("this project is not initialized with reta. Run 'reta init' first")
	}
	return nil
}

func matchGlobTest(t *testing.T, pattern, text string) bool {
	t.Helper()
	re, err := compileGlob(pattern)
	if err != nil {
		t.Fatalf("compileGlob(%q) failed: %v", pattern, err)
	}
	return re.MatchString(text)
}

func TestParseSizeAndCompileGlob(t *testing.T) {
	sizeCases := []struct {
		in   string
		want int64
	}{
		{"100", 100},
		{"2K", 2048},
		{"1.5M", 1572864},
		{"1G", 1073741824},
	}
	for _, tc := range sizeCases {
		t.Run("parseSize/"+tc.in, func(t *testing.T) {
			got, err := parseSize(tc.in)
			if err != nil || got != tc.want {
				t.Fatalf("parseSize(%q) = (%d, %v), want %d", tc.in, got, err, tc.want)
			}
		})
	}

	fnCases := []struct {
		name    string
		pattern string
		text    string
		want    bool
	}{
		{"exact_dir_glob", "src/*.go", "src/main.go", true},
		{"cross_slash", "*.md", "docs/readme.md", true},
		{"char_class_match", "file[0-9].txt", "file3.txt", true},
		{"char_class_miss", "file[0-9].txt", "filea.txt", false},
		{"neg_class_match", "file[!0-9].txt", "filea.txt", true},
		{"neg_class_miss", "file[!0-9].txt", "file3.txt", false},
	}
	for _, tc := range fnCases {
		t.Run("compileGlob/"+tc.name, func(t *testing.T) {
			if got := matchGlobTest(t, tc.pattern, tc.text); got != tc.want {
				t.Fatalf("compileGlob(%q).MatchString(%q) = %v, want %v", tc.pattern, tc.text, got, tc.want)
			}
		})
	}
}

func TestResolveOutputAndDangerousPaths(t *testing.T) {
	home := setTempHome(t)

	if !isDangerousPath(home, os.UserHomeDir) {
		t.Fatal("home directory must be treated as dangerous")
	}
	if runtime.GOOS == "windows" {
		if !isDangerousPath(strings.ToLower(home), os.UserHomeDir) {
			t.Fatal("Windows dangerous path check must be case-insensitive")
		}
		if !isDangerousPath(`C:\`, os.UserHomeDir) {
			t.Fatal(`C:\ must be dangerous on Windows`)
		}
	} else {
		if !isDangerousPath("/", os.UserHomeDir) {
			t.Fatal("/ must be dangerous")
		}
		if runtime.GOOS == "darwin" && !isDangerousPath("/Users", os.UserHomeDir) {
			t.Fatal("/Users must be dangerous on macOS")
		}
	}

	proj := filepath.Join(home, "proj")
	tildeOut := resolveOutputFromDir(proj, "~/out", os.UserHomeDir)
	want := resolveAbs(filepath.Join(home, "out", "project_export.md"))
	if tildeOut != want {
		t.Fatalf("resolveOutputFromDir(~/out) = %q, want %q", tildeOut, want)
	}
}

func TestDecodeTextLatin1Fallback(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want string
	}{
		{"valid_utf8", []byte("hello \xc3\xa7"), "hello ç"},
		{"latin1_fallback", []byte{0x63, 0xe7, 0x61}, "cça"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := decodeText(tc.in); got != tc.want {
				t.Fatalf("decodeText() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRunExportFilteringAndExportignore(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".exportignore"), "# ignore\r\nsrc/ignored.py\r\n")
	writeTestFile(t, filepath.Join(root, "src", "main.py"), "print('ok')\n")
	writeTestFile(t, filepath.Join(root, "src", "ignored.py"), "print('no')\n")
	writeTestFile(t, filepath.Join(root, "data", "big.csv"), "a,b\n1,2\n")
	writeTestFile(t, filepath.Join(root, "node_modules", "pkg", "index.js"), "x\n")
	writeTestFile(t, filepath.Join(root, ".env"), "SECRET=123\n")

	deps, _ := testDeps(t)
	deps.RequireSignature = requireMarkerSignature
	assertExitCode(t, RunWithDeps([]string{"-r", root}, deps), 1)

	writeTestFile(t, filepath.Join(root, ".retasign"), "RETA*rid111111111111r\n")
	outPath := filepath.Join(root, "exports", "project_export.md")
	assertExitCode(t, RunWithDeps([]string{"-r", root, "--include", `src\*.py`}, deps), 0)

	content := readTestFile(t, outPath)
	assertContains(t, content, "print('ok')")
	assertNotContains(t, content, "print('no')")
	assertNotContains(t, content, "SECRET=123")
	assertNotContains(t, content, "node_modules")
	assertContains(t, content, "## `data/`")
}

func TestExportIgnoreDetailedAndHiddenSections(t *testing.T) {
	parseCases := []struct {
		name         string
		raw          string
		wantDetailed []string
		wantHidden   []string
		wantInclude  []string
	}{
		{
			name:         "no_headings_defaults_to_detailed",
			raw:          "# custom ignore\r\nfoo.py\r\nlogs/\r\n",
			wantDetailed: []string{"foo.py", "logs/"},
		},
		{
			name:         "all_sections_with_comments",
			raw:          "#DETAILED\n# comment\na.py\ndocs/\n# HIDDEN (omit completely)\n.env\nsecret.py\n# INCLUDE\n*.godot\nassets/\n",
			wantDetailed: []string{"a.py", "docs/"},
			wantHidden:   []string{".env", "secret.py"},
			wantInclude:  []string{"*.godot", "assets/"},
		},
		{
			name:         "hidden_then_detailed_override",
			raw:          "# HIDDEN\nhid.py\n# DETAILED\ndet.py\n",
			wantDetailed: []string{"det.py"},
			wantHidden:   []string{"hid.py"},
		},
		{
			name:         "comment_starting_with_word_detailed_is_ignored",
			raw:          "# detailed note about ignores\nx.py\n",
			wantDetailed: []string{"x.py"},
		},
	}
	for _, tc := range parseCases {
		t.Run("parse/"+tc.name, func(t *testing.T) {
			got := parseExportIgnore(tc.raw)
			if strings.Join(got.Detailed, ",") != strings.Join(tc.wantDetailed, ",") ||
				strings.Join(got.Hidden, ",") != strings.Join(tc.wantHidden, ",") ||
				strings.Join(got.Include, ",") != strings.Join(tc.wantInclude, ",") {
				t.Fatalf("parseExportIgnore() = %+v, want detailed=%v hidden=%v include=%v", got, tc.wantDetailed, tc.wantHidden, tc.wantInclude)
			}
		})
	}

	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "app.py"), "print('app')\n")
	writeTestFile(t, filepath.Join(root, "detailed_file.py"), "print('detailed-secret')\n")
	writeTestFile(t, filepath.Join(root, "hidden_file.py"), "print('hidden-secret')\n")
	writeTestFile(t, filepath.Join(root, "detailed_dir", "item.py"), "print('dir-item')\n")
	writeTestFile(t, filepath.Join(root, ".env"), "SECRET=abc\n")
	writeTestFile(t, filepath.Join(root, "logs", "app.log"), "log-line\n")
	writeTestFile(t, filepath.Join(root, "project.godot"), "[application]\nconfig/name=\"Demo\"\n")
	writeTestFile(t, filepath.Join(root, ".custom", "meta.dat"), "custom-meta\n")
	writeTestFile(t, filepath.Join(root, "assets", "level.tscn"), "[gd_scene format=3]\n")
	writeTestFile(t, filepath.Join(root, "assets", "bin.tscn"), string([]byte{0, 1, 2}))
	writeTestFile(t, filepath.Join(root, ".exportignore"), strings.Join([]string{
		"# DETAILED",
		"detailed_file.py",
		"detailed_dir/",
		"# HIDDEN",
		"hidden_file.py",
		".env",
		"logs/",
		"# INCLUDE",
		"*.godot",
		".custom/",
		"assets/*.tscn",
	}, "\n")+"\n")

	deps, _ := testDeps(t)
	outPath := filepath.Join(root, "exports", "project_export.md")
	assertExitCode(t, RunWithDeps([]string{"-r", root}, deps), 0)
	out := readTestFile(t, outPath)

	assertContains(t, out, "print('app')")
	assertContains(t, out, "## `.exportignore`\n")
	assertContains(t, out, "```bash\n# DETAILED\n")
	assertContains(t, out, "`detailed_file.py`")
	assertContains(t, out, "## `detailed_file.py`")
	assertNotContains(t, out, "detailed-secret")
	assertContains(t, out, "`detailed_dir/`")
	assertContains(t, out, "## `detailed_dir/`")
	assertNotContains(t, out, "dir-item")
	assertContains(t, out, "config/name=\"Demo\"")
	assertContains(t, out, "custom-meta")
	assertContains(t, out, "[gd_scene format=3]")
	assertContains(t, out, "## `assets/bin.tscn`\n")
	assertContains(t, out, "_(Content was not included by reta export)_")

	for _, banned := range []string{"hidden-secret", "SECRET=abc", "log-line", "`hidden_file.py`", "`.env`", "`logs/`"} {
		assertNotContains(t, out, banned)
	}
}

func TestEnsureExportIgnoreSectionsAndCodeFlag(t *testing.T) {
	ensureCases := []struct {
		name        string
		in          string
		wantChanged bool
		check       func(t *testing.T, out string)
	}{
		{
			name:        "empty",
			in:          "",
			wantChanged: true,
			check: func(t *testing.T, out string) {
				if !strings.HasPrefix(out, "# DETAILED") || !strings.Contains(out, "# HIDDEN") || !strings.Contains(out, "# INCLUDE") {
					t.Fatalf("unexpected output:\n%s", out)
				}
			},
		},
		{
			name:        "missing_all_prepends_detailed_appends_hidden_include",
			in:          "foo.log\r\n",
			wantChanged: true,
			check: func(t *testing.T, out string) {
				iDet := strings.Index(out, "# DETAILED")
				iRule := strings.Index(out, "foo.log")
				iHid := strings.Index(out, "# HIDDEN")
				iInc := strings.Index(out, "# INCLUDE")
				if !(iDet == 0 && iDet < iRule && iRule < iHid && iHid < iInc) {
					t.Fatalf("expected DETAILED < foo.log < HIDDEN < INCLUDE, got:\n%s", out)
				}
			},
		},
		{
			name:        "missing_only_detailed_prepends_detailed",
			in:          "# HIDDEN\n.env\n# INCLUDE\n*.godot\n",
			wantChanged: true,
			check: func(t *testing.T, out string) {
				if !strings.HasPrefix(out, "# DETAILED") || strings.Index(out, "# DETAILED") > strings.Index(out, "# HIDDEN") {
					t.Fatalf("expected DETAILED at top before HIDDEN:\n%s", out)
				}
			},
		},
		{
			name:        "missing_only_include_appends_include",
			in:          "# DETAILED\nfoo.log\n# HIDDEN\n.env\n",
			wantChanged: true,
			check: func(t *testing.T, out string) {
				if !strings.HasSuffix(strings.TrimSpace(out), IncludeHeading) {
					t.Fatalf("expected INCLUDE at end:\n%s", out)
				}
			},
		},
		{
			name:        "all_present_noop",
			in:          "#DETAILED\nfoo.log\n# HIDDEN\n.env\n# INCLUDE\n*.godot\n",
			wantChanged: false,
		},
	}

	for _, tc := range ensureCases {
		t.Run("ensure/"+tc.name, func(t *testing.T) {
			out, changed := EnsureExportIgnoreSections(tc.in)
			if changed != tc.wantChanged {
				t.Fatalf("changed = %v, want %v", changed, tc.wantChanged)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}

	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "main.go"), "package main\n")
	writeTestFile(t, filepath.Join(proj, "main_test.go"), "package main\n")
	writeTestFile(t, filepath.Join(proj, "test.go"), "package main\nfunc helper() {}\n")
	writeTestFile(t, filepath.Join(proj, "lib", "test.sh"), "#!/usr/bin/env bash\necho lib\n")
	writeTestFile(t, filepath.Join(proj, "tests", "run.sh"), "#!/usr/bin/env bash\necho suite\n")
	writeTestFile(t, filepath.Join(proj, "internal", "testutil", "helper.go"), "package testutil\n")
	writeTestFile(t, filepath.Join(proj, "src", "app.test.ts"), "test('x', () => {})\n")
	writeTestFile(t, filepath.Join(proj, "src", "api.spec.js"), "describe('x', () => {})\n")
	writeTestFile(t, filepath.Join(proj, "py", "test_app.py"), "def test_ok(): pass\n")
	writeTestFile(t, filepath.Join(proj, "README.md"), "# Project Docs\n")
	writeTestFile(t, filepath.Join(proj, "AGENTS.md"), "# Agent Rules\n")
	writeTestFile(t, filepath.Join(proj, "CLAUDE.md"), "# Claude Rules\n")
	writeTestFile(t, filepath.Join(proj, "docs", "guide.md"), "# Guide\n")
	writeTestFile(t, filepath.Join(proj, "templates", "README.md"), "# Template Docs\n")
	writeTestFile(t, filepath.Join(proj, "templates", ".exportignore"), "# DETAILED\n")
	writeTestFile(t, filepath.Join(proj, "templates", "Makefile"), "all:\n\t@echo ok\n")

	deps, _ := testDeps(t)
	outPath := filepath.Join(proj, "exports", "project_export.md")
	assertExitCode(t, RunWithDeps([]string{"-r", proj, "--code"}, deps), 0)
	codeOut := readTestFile(t, outPath)

	for _, kept := range []string{"main.go", "test.go", "lib/test.sh", "AGENTS.md", "CLAUDE.md", "templates/README.md", "templates/.exportignore", "templates/Makefile"} {
		assertContains(t, codeOut, kept)
	}
	for _, omitted := range []string{"main_test.go", "tests/run.sh", "testutil", "app.test.ts", "api.spec.js", "test_app.py", "- `README.md`", "## `README.md`", "docs/guide.md"} {
		assertNotContains(t, codeOut, omitted)
	}
}

func TestEstimateTokensCodeAndProse(t *testing.T) {
	numEst := estimateTokens("123456")
	if numEst.ChatGPT != 2 || numEst.Gemini != 6 || numEst.Claude != 6 {
		t.Fatalf("unexpected digit token counts for 123456: %+v", numEst)
	}

	trEst := estimateTokens("Merhaba dünya! 2026")
	if trEst.ChatGPT < 5 || trEst.ChatGPT > 8 || trEst.Gemini < 7 || trEst.Gemini > 10 || trEst.Claude < 8 || trEst.Claude > 13 {
		t.Fatalf("unexpected Turkish+digit token counts: %+v", trEst)
	}

	emojiEst := estimateTokens("👨‍👩‍👧‍👦")
	if emojiEst.ChatGPT > 6 || emojiEst.Claude > 6 {
		t.Fatalf("ZWJ emoji inflated token estimate: %+v", emojiEst)
	}

	jsonEst := estimateTokens(`{"id":123456,"user_name":"eray_dev","active":true}`)
	if jsonEst.Claude <= jsonEst.ChatGPT {
		t.Fatalf("expected Claude 4.7+ > ChatGPT on compact JSON: %+v", jsonEst)
	}

	code := "func get_user_by_id_from_db(userId int, isActiveSession bool) (string, error) {\n\tif userId <= 0 || !isActiveSession {\n\t\treturn \"\", nil\n\t}\n\treturn \"ok\", nil\n}\n"
	est := estimateTokens(code)
	if est.ChatGPT <= 0 || est.Gemini <= est.ChatGPT || est.Claude <= est.Gemini {
		t.Fatalf("unexpected model token counts for code: %+v", est)
	}

	var sink TokenEstimate
	allocs := testing.AllocsPerRun(100, func() {
		sink = estimateTokens(code)
	})
	if allocs != 0 || sink.ChatGPT == 0 {
		t.Fatalf("expected 0 allocations, got %.0f", allocs)
	}

	prose := "The quick brown fox jumps over the lazy dog."
	pEst := estimateTokens(prose)
	if pEst.ChatGPT < 8 || pEst.ChatGPT > 14 || pEst.Claude < 8 || pEst.Claude > 15 {
		t.Fatalf("unexpected prose token estimate: %+v", pEst)
	}
}

func TestExportCLIFlagsFenceEscapingAndCleanExports(t *testing.T) {
	home := setTempHome(t)
	emptyDir := t.TempDir()
	deps, _ := testDeps(t)

	cliCases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_flag", []string{"--unknown"}, 2},
		{"unexpected_pos", []string{"unexpected"}, 2},
		{"bad_warn_mb", []string{"--warn-mb", "not-a-number"}, 2},
		{"bad_max_size", []string{"--max-size", "badsize"}, 2},
		{"dangerous_home_root", []string{"-r", home}, 1},
		{"missing_root", []string{"-r", filepath.Join(home, "nonexistent")}, 1},
		{"empty_project", []string{"-r", emptyDir}, 1},
	}
	for _, tc := range cliCases {
		t.Run("CLI/"+tc.name, func(t *testing.T) {
			assertExitCode(t, RunWithDeps(tc.args, deps), tc.code)
		})
	}

	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "README.md"), "# Doc\n```go\nfmt.Println()\n```\n")
	runPath := writeTestFile(t, filepath.Join(proj, "run"), "#!/usr/bin/env bash\necho ok\n")
	if err := os.Chmod(runPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(proj, "big.py"), strings.Repeat("x", 128))
	customOut := writeTestFile(t, filepath.Join(proj, "custom", "out.md"), "STALE_EXPORT")

	assertExitCode(t, RunWithDeps([]string{"-r", proj, "-o", customOut, "--clean", "--max-size", "80"}, deps), 0)
	outText := readTestFile(t, customOut)
	assertNotContains(t, outText, "STALE_EXPORT")
	assertContains(t, outText, "````markdown")
	assertContains(t, outText, "## `run`")
	assertContains(t, outText, "`big.py`")
	assertContains(t, outText, "content omitted")

	assertExitCode(t, RunWithDeps([]string{"-r", proj, "--clean-exports"}, deps), 0)
	assertExitCode(t, RunWithDeps([]string{"-r", proj, "--dir", "custom", "--clean-exports"}, deps), 1)

	exportsDir := filepath.Join(proj, "exports")
	if err := os.MkdirAll(filepath.Join(exportsDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	expFile := writeTestFile(t, filepath.Join(exportsDir, "project_export.md"), "data")

	// Default ConfirmYes path reads from stdin.
	defaultDeps, _ := testDeps(t)
	defaultDeps.ConfirmYes = nil
	feedStdin(t, "n\n")
	assertExitCode(t, RunWithDeps([]string{"-r", proj, "--clean-exports"}, defaultDeps), 0)
	if _, err := os.Stat(expFile); err != nil {
		t.Fatalf("expected %s to remain after declining", expFile)
	}

	feedStdin(t, "y\n")
	assertExitCode(t, RunWithDeps([]string{"-r", proj, "--clean-exports"}, defaultDeps), 0)
	if _, err := os.Stat(expFile); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted", expFile)
	}
	if _, err := os.Stat(exportsDir); err != nil {
		t.Fatalf("expected %s directory to remain", exportsDir)
	}

	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		upperRoot := filepath.Join(t.TempDir(), "Exports")
		if err := os.MkdirAll(upperRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		if cleanErr := cleanExportsDir(upperRoot, filepath.Join(upperRoot, "exports"), deps); cleanErr == nil {
			t.Fatal("expected cleanExportsDir to refuse root named Exports")
		}
	}
}

func TestExporterEdgeCases(t *testing.T) {
	if !matchGlobTest(t, "file[0.txt", "file[0.txt") || matchGlobTest(t, "file[0.txt", "file0.txt") {
		t.Fatal("unclosed bracket in compileGlob should match literal '['")
	}

	if est := estimateTokens(""); est != (TokenEstimate{}) {
		t.Fatalf("estimateTokens(\"\") = %+v, want zero", est)
	}
	for _, sample := range []string{"日本語テスト", "Привет мир", "__init__", "a    b\n\n\nc"} {
		est := estimateTokens(sample)
		if est.ChatGPT <= 0 || est.Gemini <= 0 || est.Claude <= 0 {
			t.Fatalf("estimateTokens(%q) returned non-positive counts: %+v", sample, est)
		}
	}

	if runtime.GOOS != "windows" && !isDangerousPath("/etc", os.UserHomeDir) {
		t.Fatal("/etc must be dangerous on Unix")
	}

	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, ".github", "workflows", "ci.yml"), "name: CI\n")
	writeTestFile(t, filepath.Join(proj, ".hidden", "secret.py"), "x = 1\n")
	writeTestFile(t, filepath.Join(proj, "xbuild", "artifact.txt"), "stale build\n")

	deps, runOut, runErr := testDepsStreams(t)
	assertExitCode(t, RunWithDeps([]string{"-r", proj, "--warn-mb", "0.000001"}, deps), 0)
	if runOut.Len() != 0 {
		t.Fatalf("expected empty stdout in file mode, got %q", runOut.String())
	}
	assertContains(t, runErr.String(), "exceeds")

	stdoutDeps, stdOut, stdErr := testDepsStreams(t)
	res, execErr := Execute(ExecuteRequest{
		Subcommand: "export",
		Args:       []string{"-r", proj, "--stdout"},
	}, stdoutDeps)
	assertExitCode(t, execErr, 0)
	assertContains(t, stdOut.String(), "# Project Export")
	assertNotContains(t, stdOut.String(), "Scanning:")
	assertContains(t, stdErr.String(), "Scanning:")
	if string(res.Payload) != stdOut.String() {
		t.Fatalf("ExecuteResult.Payload does not match stdout payload")
	}

	exported := readTestFile(t, filepath.Join(proj, "exports", "project_export.md"))
	assertContains(t, exported, ".github/workflows/ci.yml")
	assertNotContains(t, exported, ".hidden")
	assertNotContains(t, exported, "xbuild")

	emptySub := filepath.Join(proj, "exports", "empty-sub")
	if mkErr := os.MkdirAll(emptySub, 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if rmErr := os.Remove(filepath.Join(proj, "exports", "project_export.md")); rmErr != nil {
		t.Fatal(rmErr)
	}
	cleanDeps, cleanOut, cleanErrOut := testDepsStreams(t)
	cleanDeps.ConfirmYes = func(io.Writer, string) bool { return true }
	if cleanErr := cleanExportsDir(proj, filepath.Join(proj, "exports"), cleanDeps); cleanErr != nil {
		t.Fatalf("cleanExportsDir(empty-sub) failed: %v", cleanErr)
	}
	if cleanOut.Len() != 0 {
		t.Fatalf("expected empty stdout during cleanExportsDir, got %q", cleanOut.String())
	}
	assertContains(t, cleanErrOut.String(), "empty folder(s)")
	if _, err := os.Stat(emptySub); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted", emptySub)
	}
}

func TestCompileAndMatchesCompiledIgnore(t *testing.T) {
	rules := compileIgnorePatterns([]string{"src/generated", "keepfile/", "tests/", "*.log", "[unclosed"})

	cases := []struct {
		name  string
		path  string
		isDir bool
		want  bool
	}{
		{"dir_without_slash", "src/generated", true, true},
		{"trailing_slash_skips_file", "keepfile", false, false},
		{"trailing_slash_matches_dir", "keepfile", true, true},
		{"nested_dir_trailing_slash", "pkg/tests", true, true},
		{"nested_child_under_dir_rule", "keepfile/sub", true, true},
		{"glob_basename", "var/app.log", false, true},
		{"unmatched_source_file", "src/main.go", false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesCompiledIgnore(tc.path, tc.isDir, rules); got != tc.want {
				t.Fatalf("matchesCompiledIgnore(%q, %v) = %v, want %v", tc.path, tc.isDir, got, tc.want)
			}
		})
	}
}

func TestExtensionlessEmptyFileExclusionsAndDirDotCleanExports(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "empty.txt"), "   \n")
	writeTestFile(t, filepath.Join(proj, "plainbin"), "no shebang here\n")
	writeTestFile(t, filepath.Join(proj, "package-lock.json"), "{}\n")
	writeTestFile(t, filepath.Join(proj, "logo.png"), "pngdata")
	writeTestFile(t, filepath.Join(proj, "client", "tests", "test_core_grid.gd"), "extends Node\n")

	deps, _ := testDeps(t)
	assertExitCode(t, RunWithDeps([]string{"-r", proj, "--dir", ".", "--clean-exports"}, deps), 1)
	assertExitCode(t, RunWithDeps([]string{"-r", proj}, deps), 0)

	exported := readTestFile(t, filepath.Join(proj, "exports", "project_export.md"))
	assertContains(t, exported, "_(empty file)_")
	assertContains(t, exported, "`package-lock.json`")
	assertContains(t, exported, "`logo.png`")
	assertContains(t, exported, "content omitted")
	assertContains(t, exported, "client/tests/test_core_grid.gd")
	assertContains(t, exported, "```gdscript")
	assertNotContains(t, exported, "plainbin")
}

func TestFormattingSizeErrorsAndSymlinkSkipping(t *testing.T) {
	if got, err := parseSize(""); err != nil || got != 0 {
		t.Fatalf("parseSize(\"\") = (%d, %v), want (0, nil)", got, err)
	}
	for _, bad := range []string{"-1M", "-5", "nanM", "infG", "9999999999999G"} {
		if _, err := parseSize(bad); err == nil {
			t.Fatalf("expected parseSize(%q) to fail", bad)
		}
	}

	commaCases := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1,000"},
		{1234567, "1,234,567"},
	}
	for _, tc := range commaCases {
		if got := formatCommas(tc.in); got != tc.want {
			t.Fatalf("formatCommas(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := humanSize(1024 * 1024 * 1024 * 1024); got != "1.0 TB" {
		t.Fatalf("humanSize(1TB) = %q, want 1.0 TB", got)
	}

	if runtime.GOOS != "windows" {
		proj := t.TempDir()
		realFile := writeTestFile(t, filepath.Join(proj, "real.go"), "package main\n")
		extFile := writeTestFile(t, filepath.Join(t.TempDir(), "ext.go"), "package ext\n")
		if err := os.Symlink(extFile, filepath.Join(proj, "link.go")); err != nil {
			t.Skipf("symlink creation not permitted: %v", err)
		}
		expSub := filepath.Join(proj, "exports")
		writeTestFile(t, filepath.Join(expSub, "a.md"), "1234")
		_ = os.Symlink(extFile, filepath.Join(expSub, "linked.md"))

		wantTotal := int64(len("package main\n") + 4)
		if sz := dirTotalSize(proj); sz != wantTotal {
			t.Fatalf("dirTotalSize() = %d, want %d (symlinks must be excluded)", sz, wantTotal)
		}
		cnt, expBytes := dirFileStats(expSub)
		if cnt != 1 || expBytes != 4 {
			t.Fatalf("dirFileStats() = (%d, %d), want (1, 4)", cnt, expBytes)
		}

		files, _, _ := scanProject(scanConfig{root: proj})
		if len(files) != 1 || files[0] != realFile {
			t.Fatalf("scanProject() = %v, want [%s]", files, realFile)
		}
	}
}
