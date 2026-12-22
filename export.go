package retaexport

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

const (
	defaultMaxFileSize  = "2M"
	defaultMaxTotalSize = "20M"
	defaultWarnMB       = "0.8"
	// DetailedHeading marks detailed .exportignore section.
	DetailedHeading = "# DETAILED (omitted from content, listed with byte size)"
	// HiddenHeading marks hidden .exportignore section.
	HiddenHeading = "# HIDDEN (completely omitted — no filename, no byte size)"
	// IncludeHeading marks force-include .exportignore section.
	IncludeHeading         = "# INCLUDE (force-included, even if unlisted extension or dot-dir)"
	maxLatinExtRune        = 0x024F
	emojiZWJ               = 0x200D
	emojiVSMin             = 0xFE00
	emojiVSMax             = 0xFE0F
	emojiSkinMin           = 0x1F3FB
	emojiSkinMax           = 0x1F3FF
	gptSubwordBaseLen      = 5
	gptSubwordCharStep     = 4.8
	gptDigitChunkSize      = 3
	gptSingleDigitGap      = 2
	nonFirstSegBase        = 0.85
	latinExtGPTWeight      = 0.12
	latinExtGeminiWeight   = 0.08
	latinExtClaudeWeight   = 0.32
	otherScriptGPTCost     = 0.85
	otherScriptGemCost     = 0.75
	otherScriptClaude      = 1.15
	shebangPrefixLen       = 2
	nonFirstGeminiScale    = 1.04
	nonFirstClaudeScale    = 1.12
	camelGeminiDelta       = 0.07
	camelClaudeDelta       = 0.25
	camelClaudeScale       = 1.10
	subseqGeminiScale      = 1.05
	subseqClaudeAdd        = 0.12
	underscoreGPTCost      = 0.35
	underscoreGeminiCost   = 0.70
	underscoreClaudeCost   = 0.90
	bareUnderGPTCost       = 0.90
	bareUnderGeminiCost    = 0.95
	bareUnderClaudeCost    = 1.00
	leadingUnderGPTCost    = 0.45
	leadingUnderGeminiCost = 0.75
	leadingUnderClaudeCost = 0.90
	punctSpaceGPTCost      = 0.25
	punctSpaceGeminiCost   = 0.55
	punctSpaceClaudeCost   = 0.85
	newlineEvenWeight      = 1.0
	newlineOddGPTWeight    = 0.35
	extraSpaceDivGPT       = 4.0
	extraSpaceDivOther     = 2.4
	symbolBaseGPT          = 1.5
	symbolBaseGemini       = 1.4
	symbolBaseClaude       = 1.8
	symbolModCost          = 0.5
	punctSingleGPT         = 0.85
	punctSingleGemini      = 0.95
	punctSingleClaude      = 1.05
	punctRunBaseGPT        = 0.45
	punctRunStepGPT        = 0.35
	punctRunBaseGemini     = 0.60
	punctRunStepGemini     = 0.55
	punctRunBaseClaude     = 0.75
	punctRunStepClaude     = 0.85
)

// Deps holds host integration callbacks.
type Deps struct {
	Stdout           io.Writer
	Stderr           io.Writer
	HomeDir          func() (string, error)
	ConfirmYes       func(w io.Writer, prompt string) bool
	RequireSignature func(targetDir string) error
	CopyFile         func(path string) error
}

type tokenCost struct {
	gpt    float64
	gemini float64
	claude float64
}

type runeClassification struct {
	isOK          bool
	size          int
	isUnderscore  bool
	isUpper       bool
	isLatinExt    bool
	isOtherScript bool
}

var includeExt = map[string]bool{
	".py": true, ".pyi": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
	".ts": true, ".tsx": true, ".vue": true, ".svelte": true, ".astro": true,
	".go": true, ".rs": true, ".java": true, ".kt": true, ".kts": true, ".scala": true,
	".groovy": true, ".rb": true, ".php": true, ".cs": true, ".fs": true, ".vb": true,
	".cpp": true, ".cc": true, ".cxx": true, ".c": true, ".h": true, ".hpp": true, ".hxx": true, ".hh": true,
	".swift": true, ".m": true, ".mm": true, ".lua": true, ".pl": true, ".r": true, ".R": true,
	".jl": true, ".dart": true, ".ex": true, ".exs": true, ".erl": true, ".gd": true,
	".sh": true, ".bash": true, ".zsh": true, ".fish": true, ".ps1": true, ".psm1": true,
	".json": true, ".jsonc": true, ".json5": true, ".yml": true, ".yaml": true, ".toml": true,
	".ini": true, ".cfg": true, ".conf": true, ".config": true, ".xml": true, ".plist": true, ".properties": true,
	".mk": true, ".mak": true, ".cmake": true, ".gradle": true,
	".md": true, ".markdown": true, ".mdx": true, ".txt": true, ".rst": true, ".adoc": true, ".asciidoc": true,
	".html": true, ".htm": true, ".xhtml": true, ".css": true, ".scss": true, ".sass": true, ".less": true,
	".sql": true, ".graphql": true, ".gql": true, ".proto": true, ".prisma": true,
	".service": true, ".socket": true, ".timer": true, ".target": true, ".mount": true,
	".nginx": true, ".apache": true, ".htaccess": true,
	".nvmrc": true, ".python-version": true, ".ruby-version": true, ".node-version": true,
	".tool-versions": true, ".terraform-version": true, ".retaexport": true,
}

var includeNames = map[string]bool{
	"Dockerfile": true, "Containerfile": true, "Makefile": true, "makefile": true, "GNUmakefile": true,
	"Justfile": true, "justfile": true, "Taskfile.yml": true, "Taskfile.yaml": true, "Vagrantfile": true,
	"Brewfile": true, "Gemfile": true, "Rakefile": true, "requirements.txt": true, "requirements-dev.txt": true,
	"pyproject.toml": true, "Pipfile": true, "setup.py": true, "setup.cfg": true, "tox.ini": true,
	".python-version": true, "package.json": true, "tsconfig.json": true, "jsconfig.json": true,
	".npmrc": true, ".nvmrc": true, ".yarnrc": true, "Cargo.toml": true, "go.mod": true,
	"LICENSE": true, "LICENCE": true, "COPYING": true, "NOTICE": true, "VERSION": true, "CHANGELOG": true,
	"AUTHORS": true, "MAINTAINERS": true, ".env.example": true, ".env.sample": true, ".env.template": true,
	".gitkeep": true, ".keep": true, ".pre-commit-config.yaml": true, ".editorconfig": true, ".prettierrc": true,
	".prettierignore": true, ".eslintrc": true, ".eslintrc.js": true, ".eslintrc.json": true, ".stylelintrc": true,
	"docker-compose.yml": true, "docker-compose.yaml": true, "compose.yml": true, "compose.yaml": true,
	"Procfile": true, "fly.toml": true, "netlify.toml": true, "vercel.json": true,
	".dockerignore": true, ".exportignore": true, ".retaexport": true, ".gitignore": true, ".gitattributes": true, ".gitmodules": true,
	"AGENTS.md": true, "CLAUDE.md": true,
}

var excludeNames = map[string]bool{
	"package-lock.json": true, "npm-shrinkwrap.json": true, "yarn.lock": true, "pnpm-lock.yaml": true, "bun.lockb": true,
	"poetry.lock": true, "Pipfile.lock": true, "uv.lock": true, "Cargo.lock": true,
	"composer.lock": true, "Gemfile.lock": true, "go.sum": true, "go.work.sum": true,
}

var hiddenDirs = map[string]bool{
	".vscode": true, ".idea": true, ".fleet": true, ".nova": true, ".env": true,
	".tox": true, ".nox": true, ".eggs": true, ".coverage": true, "htmlcov": true, "coverage": true,
	".nyc_output": true, ".svelte-kit": true, ".astro": true, "out": true, ".turbo": true,
	".parcel-cache": true, ".vercel": true, ".netlify": true, ".cache": true,
	"playwright-report": true, "vendor": true, ".gradle": true, "gradle": true, ".m2": true,
	"Pods": true, "xbuild": true,
}

var summaryDirs = map[string]bool{
	"data": true, "datasets": true, "raw": true, "processed": true, "models": true, "checkpoints": true,
	"weights": true, "assets": true, "media": true, "backups": true, "exports": true,
	"reports": true, "logs": true, "notebooks": true, "mlruns": true, "mlartifacts": true,
	"faster-whisper-tiny": true, "piper-data": true, "tmp": true, "temp": true,
	"storage": true, "uploads": true, "staticfiles": true, "dumps": true,
}

var excludeExt = map[string]bool{
	".pyc": true, ".pyo": true, ".pyd": true, ".so": true, ".dll": true, ".dylib": true, ".exe": true,
	".o": true, ".a": true, ".lib": true, ".obj": true, ".class": true, ".jar": true, ".war": true, ".ear": true,
	".dsym": true, ".map": true, ".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".bmp": true,
	".webp": true, ".tiff": true, ".svg": true, ".ico": true, ".heic": true, ".raw": true,
	".mp4": true, ".mov": true, ".avi": true, ".webm": true, ".mkv": true, ".flv": true, ".wmv": true,
	".mp3": true, ".wav": true, ".flac": true, ".ogg": true, ".m4a": true, ".aac": true, ".wma": true,
	".ttf": true, ".otf": true, ".woff": true, ".woff2": true, ".eot": true,
	".pt": true, ".pth": true, ".onnx": true, ".pkl": true, ".joblib": true, ".h5": true, ".keras": true,
	".tflite": true, ".pb": true, ".ckpt": true, ".safetensors": true, ".gguf": true, ".ggml": true,
	".csv": true, ".tsv": true, ".parquet": true, ".feather": true, ".arff": true, ".npy": true, ".npz": true,
	".bin": true, ".dat": true, ".hdf5": true, ".zip": true, ".tar": true, ".gz": true, ".bz2": true,
	".xz": true, ".7z": true, ".rar": true, ".zst": true, ".pdf": true, ".docx": true, ".xlsx": true,
	".pptx": true, ".odt": true, ".ods": true, ".db": true, ".sqlite": true, ".sqlite3": true, ".mdb": true,
	".pem": true, ".key": true, ".crt": true, ".cer": true, ".p12": true, ".pfx": true, ".der": true,
	".lock": true, ".log": true, ".bak": true, ".tmp": true, ".swp": true, ".swo": true, ".orig": true, ".rej": true,
}

type sizedPath struct {
	Path string
	Size int64
}

type validFile struct {
	Path    string
	Content []byte
}

// ExportIgnoreRules stores .exportignore patterns.
type ExportIgnoreRules struct {
	Detailed []string
	Hidden   []string
	Include  []string
}

var (
	exportIgnoreHeadingRE = regexp.MustCompile(`(?i)^#\s*(?:===\s*)?(DETAILED|HIDDEN|INCLUDE)(?:\s*===|\s*\(.*\)|\s*:.*)?\s*$`)
	codeExcludedDirs      = map[string]bool{
		"docs": true,
	}
)

type scanConfig struct {
	root         string
	include      []string
	exportignore ExportIgnoreRules
	profile      ResolvedProfile
	hasDSL       bool
	skipAbs      string
	codeOnly     bool
	presetMode   string
}

type segmentInput struct {
	length       int
	latinExt     int
	otherScript  int
	isFirst      bool
	isAfterCamel bool
}

type embeddedTree struct {
	name string
	text string
}

type exportRenderInput struct {
	root       string
	totalFiles int
	valid      []validFile
	skipped    []sizedPath
	summaries  []sizedPath
	trees      []embeddedTree
}

func defaultConfirmYes(w io.Writer, prompt string) bool {
	if prompt != "" {
		fmt.Fprint(w, prompt)
	}
	var buf [1]byte
	var line []byte
	for {
		n, err := os.Stdin.Read(buf[:])
		if n > 0 {
			if buf[0] == '\n' {
				break
			}
			line = append(line, buf[0])
		}
		if err != nil {
			break
		}
	}
	ans := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(string(line), "\r")))
	return ans == "y" || ans == "yes"
}

func normalizeDeps(deps Deps) Deps {
	if deps.Stdout == nil {
		deps.Stdout = os.Stdout
	}
	if deps.Stderr == nil {
		deps.Stderr = os.Stderr
	}
	if deps.HomeDir == nil {
		deps.HomeDir = os.UserHomeDir
	}
	if deps.ConfirmYes == nil {
		deps.ConfirmYes = defaultConfirmYes
	}
	return deps
}

func printHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: reta export [options]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Export project source files into a single markdown file for AI context.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  -r, --root DIR        Project root directory (default: .)")
	fmt.Fprintln(w, "  -d, --dir DIR         Output directory (default: exports)")
	fmt.Fprintln(w, "  -o, --output FILE     Explicit output markdown path")
	fmt.Fprintln(w, "      --stdout          Write rendered export payload only to stdout")
	fmt.Fprintln(w, "      --max-size SIZE       Max file size to include (default: 2M)")
	fmt.Fprintln(w, "      --max-total-size SIZE Max total exported payload size (default: 20M, 0 disables)")
	fmt.Fprintln(w, "      --include GLOB    Glob pattern to filter files (repeatable)")
	fmt.Fprintln(w, "  -p, --profile NAME    Profile, ##NEW/##NEWTREE block, or preset (default, code, docs, test, repomap)")
	fmt.Fprintln(w, "      --format FMT      Output format: full, repomap, or tiered (default: full)")
	fmt.Fprintln(w, "      --code            Exclude test files/dirs and documentation")
	fmt.Fprintln(w, "      --warn-mb NUM     Warn if total exported MB exceeds NUM (default: 0.8)")
	fmt.Fprintln(w, "  -c, --copy            Copy generated export path via host clipboard hook")
	fmt.Fprintln(w, "      --clean           Remove existing export file before regenerating")
	fmt.Fprintln(w, "      --clean-exports   Remove all files inside exports/ (with confirmation)")
	fmt.Fprintln(w, "  -h, --help            Show this help message")
}

func humanSize(n float64) string {
	for _, unit := range []string{"B", "KB", "MB", "GB"} {
		if n < bytesPerKB {
			return fmt.Sprintf("%.1f %s", n, unit)
		}
		n /= bytesPerKB
	}
	return fmt.Sprintf("%.1f TB", n)
}

func formatCommas(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func parseSize(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return 0, nil
	}
	mult := map[byte]float64{
		'K': bytesPerKB,
		'M': bytesPerMB,
		'G': bytesPerGB,
		'B': 1,
	}
	last := s[len(s)-1]
	if m, ok := mult[last]; ok {
		v, err := strconv.ParseFloat(s[:len(s)-1], 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return 0, fmt.Errorf("invalid non-negative size %q", s)
		}
		scaled := v * m
		if math.IsInf(scaled, 0) || scaled >= float64(math.MaxInt64) {
			return 0, fmt.Errorf("size %q overflows max int64", s)
		}
		return int64(scaled), nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("invalid non-negative size %q", s)
	}
	return v, nil
}

func compileGlob(pattern string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteByte('.')
		case '[':
			j := i + 1
			if j < len(pattern) && (pattern[j] == '!' || pattern[j] == '^') {
				j++
			}
			if j < len(pattern) && pattern[j] == ']' {
				j++
			}
			for j < len(pattern) && pattern[j] != ']' {
				j++
			}
			if j >= len(pattern) {
				b.WriteString(`\[`)
			} else {
				stuff := pattern[i+1 : j]
				stuff = strings.ReplaceAll(stuff, `\`, `\\`)
				if strings.HasPrefix(stuff, "!") {
					stuff = "^" + stuff[1:]
				}
				b.WriteByte('[')
				b.WriteString(stuff)
				b.WriteByte(']')
				i = j
			}
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

type compiledIgnorePattern struct {
	dirOnly  bool
	base     string
	hasSlash bool
	re       *regexp.Regexp
}

func compileIgnorePatterns(patterns []string) []compiledIgnorePattern {
	compiled := make([]compiledIgnorePattern, 0, len(patterns))
	for _, pat := range patterns {
		anchored := strings.HasPrefix(pat, "/")
		cleanPat := strings.TrimLeft(pat, "/")
		if cleanPat == "" {
			continue
		}
		if strings.HasSuffix(cleanPat, "/") {
			base := strings.TrimRight(cleanPat, "/")
			compiled = append(compiled, compiledIgnorePattern{
				dirOnly:  true,
				base:     base,
				hasSlash: anchored || strings.Contains(base, "/"),
			})
			continue
		}
		re, err := compileGlob(cleanPat)
		if err != nil {
			continue
		}
		compiled = append(compiled, compiledIgnorePattern{
			hasSlash: anchored || strings.Contains(cleanPat, "/"),
			re:       re,
		})
	}
	return compiled
}

func matchesCompiledIgnore(relPosix string, isDir bool, rules []compiledIgnorePattern) bool {
	relClean := strings.TrimRight(relPosix, "/")
	baseName := filepath.Base(filepath.FromSlash(relClean))
	for _, rule := range rules {
		if rule.dirOnly {
			if !isDir {
				continue
			}
			if relClean == rule.base || strings.HasPrefix(relClean, rule.base+"/") {
				return true
			}
			if !rule.hasSlash && baseName == rule.base {
				return true
			}
		} else if rule.re != nil {
			if rule.re.MatchString(relClean) || (!rule.hasSlash && rule.re.MatchString(baseName)) {
				return true
			}
		}
	}
	return false
}

func parseExportIgnoreHeading(line string) (string, bool) {
	m := exportIgnoreHeadingRE.FindStringSubmatch(strings.TrimSpace(line))
	if len(m) != 2 {
		return "", false
	}
	return strings.ToUpper(m[1]), true
}

func parseExportIgnore(raw string) ExportIgnoreRules {
	var rules ExportIgnoreRules
	// Default unheaded rules to DETAILED.
	section := "DETAILED"
	for _, rawLine := range strings.Split(normalizeText(raw), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if heading, ok := parseExportIgnoreHeading(line); ok {
			section = heading
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		if strings.TrimLeft(line, "/") == "" {
			continue
		}
		switch section {
		case "HIDDEN":
			rules.Hidden = append(rules.Hidden, line)
		case "INCLUDE":
			rules.Include = append(rules.Include, line)
		default:
			rules.Detailed = append(rules.Detailed, line)
		}
	}
	return rules
}

func loadExportignore(root string) (ExportIgnoreRules, error) {
	ignorePath := filepath.Join(root, ".exportignore")
	ignoreBytes, err := os.ReadFile(ignorePath)
	if err != nil {
		if os.IsNotExist(err) {
			return ExportIgnoreRules{}, nil
		}
		return ExportIgnoreRules{}, fmt.Errorf("reading %s: %w", ignorePath, err)
	}
	return parseExportIgnore(string(ignoreBytes)), nil
}

// EnsureExportIgnoreSections adds missing .exportignore headings.
func EnsureExportIgnoreSections(content string) (string, bool) {
	normalized := normalizeText(content)
	hasDetailed, hasHidden, hasInclude := false, false, false
	for _, rawLine := range strings.Split(normalized, "\n") {
		if heading, ok := parseExportIgnoreHeading(rawLine); ok {
			switch heading {
			case "DETAILED":
				hasDetailed = true
			case "HIDDEN":
				hasHidden = true
			case "INCLUDE":
				hasInclude = true
			}
		}
	}
	if hasDetailed && hasHidden && hasInclude {
		return normalized, false
	}

	trimmed := strings.TrimRight(normalized, "\n")
	if !hasDetailed {
		if trimmed == "" {
			trimmed = DetailedHeading
		} else {
			trimmed = DetailedHeading + "\n" + trimmed
		}
	}
	if !hasHidden {
		if trimmed == "" {
			trimmed = HiddenHeading
		} else {
			trimmed = trimmed + "\n\n" + HiddenHeading
		}
	}
	if !hasInclude {
		if trimmed == "" {
			trimmed = IncludeHeading
		} else {
			trimmed = trimmed + "\n\n" + IncludeHeading
		}
	}
	return trimmed + "\n", true
}

func isTemplatesPath(relPosix string) bool {
	clean := strings.Trim(filepath.ToSlash(relPosix), "/")
	return clean == "templates" || strings.HasPrefix(clean, "templates/")
}

func isMandatoryRetaExportFile(name string) bool {
	return equalFoldOS(name, RetaExportFileName)
}

func isCodeExcluded(relPosix string, isDir bool) bool {
	if isTemplatesPath(relPosix) {
		return false
	}
	base := filepath.Base(filepath.FromSlash(strings.TrimRight(relPosix, "/")))
	low := strings.ToLower(base)
	if isDir {
		return isTestDir(low) || codeExcludedDirs[low]
	}
	if base == "AGENTS.md" || base == "CLAUDE.md" || isMandatoryRetaExportFile(base) {
		return false
	}
	if strings.HasPrefix(low, "readme") ||
		strings.HasPrefix(low, "changelog") ||
		strings.HasPrefix(low, "license") ||
		strings.HasPrefix(low, "licence") {
		return true
	}
	return isTestFilename(base)
}

func isExportsDirName(name string) bool {
	return equalFoldOS(name, "exports")
}

func isExcludedFile(path string) bool {
	name := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(name))
	return isEnvSecretFile(name) ||
		isExportArtifactFile(name) ||
		isOSJunkFile(name) ||
		isMinifiedAssetFile(name) ||
		excludeNames[name] ||
		excludeExt[ext]
}

func shouldIncludeNonExcludedFile(path, name string) bool {
	if name == "AGENTS.md" || name == "CLAUDE.md" || isMandatoryRetaExportFile(name) {
		return true
	}
	if isEnvTemplateFile(name) || includeNames[name] {
		return true
	}
	ext := filepath.Ext(name)
	if ext != "" {
		return includeExt[ext] || includeExt[strings.ToLower(ext)]
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var buf [shebangPrefixLen]byte
	n, readErr := f.Read(buf[:])
	return readErr == nil && n == shebangPrefixLen && buf[0] == '#' && buf[1] == '!'
}

func dirTotalSize(root string) int64 {
	var total int64
	stack := []string{root}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(cur)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			full := filepath.Join(cur, entry.Name())
			if entry.IsDir() {
				stack = append(stack, full)
			} else if entry.Type().IsRegular() {
				if info, err := entry.Info(); err == nil {
					total += info.Size()
				}
			}
		}
	}
	return total
}

func compileIncludeGlobs(patterns []string) []*regexp.Regexp {
	var compiled []*regexp.Regexp
	for _, pat := range patterns {
		normPat := strings.ReplaceAll(pat, `\`, "/")
		if re, err := compileGlob(normPat); err == nil {
			compiled = append(compiled, re)
		}
	}
	return compiled
}

func matchesCompiledInclude(relPosix string, compiled []*regexp.Regexp) bool {
	if len(compiled) == 0 {
		return true
	}
	for _, re := range compiled {
		if re.MatchString(relPosix) {
			return true
		}
	}
	return false
}

func hasIncludeSubpath(relPosix string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	clean := strings.TrimRight(relPosix, "/")
	for _, pat := range patterns {
		trimmed := strings.TrimLeft(pat, "/")
		if len(trimmed) > len(clean) && trimmed[len(clean)] == '/' && strings.HasPrefix(trimmed, clean) {
			return true
		}
	}
	return false
}

func isForceIncludedFileAllowed(name string) bool {
	return !isEnvSecretFile(name) &&
		!isOSJunkFile(name) &&
		!isExportArtifactFile(name)
}

func matchesForceIncludeFile(relPosix string, rules []compiledIgnorePattern) bool {
	if len(rules) == 0 {
		return false
	}
	if matchesCompiledIgnore(relPosix, false, rules) {
		return true
	}
	relClean := strings.TrimRight(relPosix, "/")
	slashIdx := strings.LastIndexByte(relClean, '/')
	if slashIdx < 0 {
		return false
	}
	dirPart := relClean[:slashIdx]
	for _, rule := range rules {
		if !rule.dirOnly {
			continue
		}
		if rule.hasSlash {
			if dirPart == rule.base || (len(dirPart) > len(rule.base) && dirPart[len(rule.base)] == '/' && strings.HasPrefix(dirPart, rule.base)) {
				return true
			}
			continue
		}
		for start := 0; start <= len(dirPart); {
			relEnd := strings.IndexByte(dirPart[start:], '/')
			var seg string
			if relEnd < 0 {
				seg = dirPart[start:]
				start = len(dirPart) + 1
			} else {
				seg = dirPart[start : start+relEnd]
				start += relEnd + 1
			}
			if seg == rule.base {
				return true
			}
		}
	}
	return false
}

func lessFold(a, b string) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		ba, bb := a[i], b[j]
		if ba < utf8.RuneSelf && bb < utf8.RuneSelf {
			if ba >= 'A' && ba <= 'Z' {
				ba += 'a' - 'A'
			}
			if bb >= 'A' && bb <= 'Z' {
				bb += 'a' - 'A'
			}
			if ba != bb {
				return ba < bb
			}
			i++
			j++
			continue
		}
		ra, sa := utf8.DecodeRuneInString(a[i:])
		rb, sb := utf8.DecodeRuneInString(b[j:])
		la, lb := unicode.ToLower(ra), unicode.ToLower(rb)
		if la != lb {
			return la < lb
		}
		i += sa
		j += sb
	}
	return len(a[i:]) < len(b[j:])
}

func (c scanConfig) isHiddenMatch(relPosix string, isDir bool, legacy []compiledIgnorePattern) bool {
	if c.hasDSL {
		return matchesDSLPatterns(relPosix, isDir, c.profile.Hidden)
	}
	return matchesCompiledIgnore(relPosix, isDir, legacy)
}

func (c scanConfig) isHiddenDirDecision(relPosix string, legacy []compiledIgnorePattern) (bool, bool) {
	if c.hasDSL {
		return matchesDSLDirDecision(relPosix, c.profile.Hidden)
	}
	return matchesCompiledIgnore(relPosix, true, legacy), false
}

func (c scanConfig) isDetailedMatch(relPosix string, isDir bool, legacy []compiledIgnorePattern) bool {
	if c.hasDSL {
		return matchesDSLPatterns(relPosix, isDir, c.profile.Detailed)
	}
	return matchesCompiledIgnore(relPosix, isDir, legacy)
}

func (c scanConfig) isDetailedDirDecision(relPosix string, legacy []compiledIgnorePattern) (bool, bool) {
	if c.hasDSL {
		return matchesDSLDirDecision(relPosix, c.profile.Detailed)
	}
	return matchesCompiledIgnore(relPosix, true, legacy), false
}

func (c scanConfig) isForceIncludeDir(relPosix string, legacy []compiledIgnorePattern) bool {
	if c.hasDSL {
		return matchesDSLPatterns(relPosix, true, c.profile.Include) || hasDSLIncludeSubpath(relPosix, c.profile.Include)
	}
	return matchesCompiledIgnore(relPosix, true, legacy) || hasIncludeSubpath(relPosix, c.exportignore.Include)
}

func (c scanConfig) isForceIncludeFile(relPosix string, legacy []compiledIgnorePattern) bool {
	if c.hasDSL {
		return matchesDSLForceIncludeFile(relPosix, c.profile.Include)
	}
	return matchesForceIncludeFile(relPosix, legacy)
}

func (c scanConfig) hasOnlyRules() bool {
	return c.hasDSL && len(c.profile.Only) > 0
}

func (c scanConfig) isOnlyDirAllowed(relPosix string, hasUnscopedOnly bool) bool {
	if !c.hasOnlyRules() {
		return true
	}
	if matchesDSLPatterns(relPosix, true, c.profile.Only) || hasDSLIncludeSubpath(relPosix, c.profile.Only) {
		return true
	}
	if hasUnscopedOnly {
		matched, checkKids := matchesDSLDirDecision(relPosix, c.profile.Only)
		return !matched || checkKids
	}
	return false
}

func (c scanConfig) isOnlyFileMatched(relPosix string) bool {
	if !c.hasOnlyRules() {
		return true
	}
	return matchesDSLForceIncludeFile(relPosix, c.profile.Only)
}

func (c scanConfig) hasIncludeRules() bool {
	if c.hasDSL {
		return len(c.profile.Include) > 0
	}
	return len(c.exportignore.Include) > 0
}

func (c scanConfig) hasForceIncludeDescendant(dirAbs string, hiddenRules, detailedRules, forceIncludeRules []compiledIgnorePattern, includeRules []*regexp.Regexp) bool {
	if !c.hasIncludeRules() {
		return false
	}
	skipBase := filepath.Base(c.skipAbs)
	stack := []string{dirAbs}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(cur)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := entry.Name()
			full := filepath.Join(cur, name)
			rel, relErr := filepath.Rel(c.root, full)
			if relErr != nil {
				continue
			}
			relPosix := filepath.ToSlash(rel)
			if entry.IsDir() {
				if name == ".git" {
					continue
				}
				if isExportsDirName(name) && !c.isForceIncludeDir(relPosix, forceIncludeRules) {
					continue
				}
				if c.codeOnly && isCodeExcluded(relPosix, true) {
					continue
				}
				if hid, checkKids := c.isHiddenDirDecision(relPosix, hiddenRules); hid && !checkKids {
					continue
				}
				if det, checkKids := c.isDetailedDirDecision(relPosix, detailedRules); det && !checkKids {
					continue
				}
				if !c.isForceIncludeDir(relPosix, forceIncludeRules) && name != ".github" {
					if isIgnoredVCSOrBuildDir(name) || hiddenDirs[name] || strings.HasPrefix(name, ".") {
						continue
					}
				}
				stack = append(stack, full)
				continue
			}
			if !entry.Type().IsRegular() || (equalFoldOS(name, skipBase) && equalFoldOS(resolveAbs(full), c.skipAbs)) {
				continue
			}
			isMandatoryAgentDoc := name == "AGENTS.md" || name == "CLAUDE.md"
			isRetaExport := isMandatoryRetaExportFile(name)
			if !isMandatoryAgentDoc && !isRetaExport && c.codeOnly && isCodeExcluded(relPosix, false) {
				continue
			}
			if c.isHiddenMatch(relPosix, false, hiddenRules) || c.isDetailedMatch(relPosix, false, detailedRules) {
				continue
			}
			if isForceIncludedFileAllowed(name) && c.isForceIncludeFile(relPosix, forceIncludeRules) && matchesCompiledInclude(relPosix, includeRules) {
				return true
			}
		}
	}
	return false
}

func scanProject(cfg scanConfig) ([]string, []sizedPath, []sizedPath) {
	var files []string
	var skipped []sizedPath
	var summaries []sizedPath

	hiddenRules := compileIgnorePatterns(cfg.exportignore.Hidden)
	detailedRules := compileIgnorePatterns(cfg.exportignore.Detailed)
	forceIncludeRules := compileIgnorePatterns(cfg.exportignore.Include)
	includeRules := compileIncludeGlobs(cfg.include)
	skipBase := filepath.Base(cfg.skipAbs)
	skipDirAbs := resolveAbs(filepath.Dir(cfg.skipAbs))
	hasOnly := cfg.hasOnlyRules()
	hasUnscopedOnly := hasOnly && hasUnscopedFileGlob(cfg.profile.Only)

	stack := []string{cfg.root}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(cur)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := entry.Name()
			full := filepath.Join(cur, name)
			rel, err := filepath.Rel(cfg.root, full)
			if err != nil {
				continue
			}
			relPosix := filepath.ToSlash(rel)

			if entry.IsDir() {
				if name == ".git" {
					continue
				}
				if cfg.codeOnly && isCodeExcluded(relPosix, true) {
					continue
				}
				if hid, checkKids := cfg.isHiddenDirDecision(relPosix, hiddenRules); hid && !checkKids {
					continue
				}
				if hasOnly && !cfg.isOnlyDirAllowed(relPosix, hasUnscopedOnly) && !cfg.isForceIncludeDir(relPosix, forceIncludeRules) {
					continue
				}
				// Priority: HIDDEN > DETAILED > INCLUDE.
				if det, checkKids := cfg.isDetailedDirDecision(relPosix, detailedRules); det && !checkKids {
					summaries = append(summaries, sizedPath{Path: full, Size: dirTotalSize(full)})
					continue
				}
				onlyTargetsSubdir := hasOnly && (matchesDSLPatterns(relPosix, true, cfg.profile.Only) || hasDSLIncludeSubpath(relPosix, cfg.profile.Only))
				if !cfg.isForceIncludeDir(relPosix, forceIncludeRules) && !onlyTargetsSubdir && name != ".github" {
					if summaryDirs[name] {
						if !cfg.hasForceIncludeDescendant(full, hiddenRules, detailedRules, forceIncludeRules, includeRules) {
							summaries = append(summaries, sizedPath{Path: full, Size: dirTotalSize(full)})
							continue
						}
					} else if isIgnoredVCSOrBuildDir(name) || hiddenDirs[name] || strings.HasPrefix(name, ".") {
						continue
					}
				}
				stack = append(stack, full)
				continue
			}

			if !entry.Type().IsRegular() || (equalFoldOS(name, skipBase) && equalFoldOS(resolveAbs(full), cfg.skipAbs)) {
				continue
			}
			if isGeneratedExportArtifact(name) && equalFoldOS(resolveAbs(filepath.Dir(full)), skipDirAbs) {
				continue
			}
			isMandatoryAgentDoc := name == "AGENTS.md" || name == "CLAUDE.md"
			isRetaExport := isMandatoryRetaExportFile(name)
			if !isMandatoryAgentDoc && !isRetaExport && cfg.codeOnly && isCodeExcluded(relPosix, false) {
				continue
			}
			if cfg.isHiddenMatch(relPosix, false, hiddenRules) {
				continue
			}
			// Priority: HIDDEN > DETAILED > INCLUDE.
			if cfg.isDetailedMatch(relPosix, false, detailedRules) {
				if info, err := entry.Info(); err == nil {
					skipped = append(skipped, sizedPath{Path: full, Size: info.Size()})
				}
				continue
			}
			// Always include .retaexport across code, docs, test, ##ONLY, --include, and default exclusions.
			if isRetaExport {
				files = append(files, full)
				continue
			}
			if isForceIncludedFileAllowed(name) && cfg.isForceIncludeFile(relPosix, forceIncludeRules) {
				if matchesCompiledInclude(relPosix, includeRules) {
					files = append(files, full)
				}
				continue
			}
			if hasOnly && !cfg.isOnlyFileMatched(relPosix) {
				continue
			}
			if cfg.presetMode == presetDocs && !isDocFilename(relPosix, name) {
				continue
			}
			if cfg.presetMode == presetTest && !isTestPath(relPosix, name) {
				continue
			}
			if isExcludedFile(full) {
				if info, err := entry.Info(); err == nil {
					skipped = append(skipped, sizedPath{Path: full, Size: info.Size()})
				}
				continue
			}
			if matchesCompiledInclude(relPosix, includeRules) && shouldIncludeNonExcludedFile(full, name) {
				files = append(files, full)
			}
		}
	}

	sort.Slice(files, func(i, j int) bool {
		return lessFold(files[i], files[j])
	})
	sort.Slice(skipped, func(i, j int) bool {
		return lessFold(skipped[i].Path, skipped[j].Path)
	})
	sort.Slice(summaries, func(i, j int) bool {
		return lessFold(summaries[i].Path, summaries[j].Path)
	})
	return files, skipped, summaries
}

func defaultFilenameForProfile(prof ResolvedProfile) string {
	switch prof.Kind {
	case blockKindTree:
		return fmt.Sprintf("tree_%s.md", prof.Name)
	case blockKindNew:
		return fmt.Sprintf("export_%s.md", prof.Name)
	default:
		return "project_export.md"
	}
}

func resolveOutputFromDirWithFile(root, exportDir, filename string, homeFn func() (string, error)) string {
	val := strings.TrimSpace(exportDir)
	if val == "" {
		val = "exports"
	}
	if filename == "" {
		filename = "project_export.md"
	}
	if val == "." {
		return resolveAbs(filepath.Join(root, filename))
	}
	val = expandTilde(val, homeFn)
	if filepath.IsAbs(val) {
		return resolveAbs(filepath.Join(val, filename))
	}
	return resolveAbs(filepath.Join(root, val, filename))
}

func resolveOutputFromDir(root, exportDir string, homeFn func() (string, error)) string {
	return resolveOutputFromDirWithFile(root, exportDir, "project_export.md", homeFn)
}

func isDangerousPath(p string, homeFn func() (string, error)) bool {
	clean := filepath.Clean(p)
	resolved := resolveAbs(p)
	if home, err := homeFn(); err == nil {
		if equalPath(clean, home) || equalPath(resolved, resolveAbs(home)) {
			return true
		}
	}
	if runtime.GOOS == "windows" {
		vol := filepath.VolumeName(clean)
		if clean == vol+`\` || clean == vol || clean == `\` {
			return true
		}
		return false
	}
	dangerous := map[string]bool{
		"/": true, "/home": true, "/usr": true, "/etc": true, "/var": true,
		"/boot": true, "/sys": true, "/proc": true, "/root": true,
	}
	if runtime.GOOS == "darwin" {
		dangerous["/Users"] = true
		dangerous["/System"] = true
		dangerous["/Applications"] = true
		dangerous["/private/etc"] = true
		dangerous["/private/var"] = true
	}
	return dangerous[clean] || dangerous[resolved]
}

func dirFileStats(root string) (int, int64) {
	count := 0
	var totalBytes int64
	stack := []string{root}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(cur)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			full := filepath.Join(cur, entry.Name())
			if entry.IsDir() {
				stack = append(stack, full)
			} else if entry.Type().IsRegular() {
				count++
				if info, err := entry.Info(); err == nil {
					totalBytes += info.Size()
				}
			}
		}
	}
	return count, totalBytes
}

func cleanExportsDir(root, targetDir string, deps Deps) error {
	targetResolved := resolveAbs(targetDir)
	rootResolved := resolveAbs(root)

	if isExportsDirName(filepath.Base(rootResolved)) {
		return exitErrKind(ExitFailure, ErrKindSafety, "Refusing to bulk-delete: project root directory '%s' is named 'exports'.", rootResolved)
	}
	if equalFoldOS(targetResolved, rootResolved) {
		return exitErrKind(ExitFailure, ErrKindSafety, "Refusing to bulk-delete project root directory. Use 'make clean-export' to remove only project_export.md.")
	}
	if !isExportsDirName(filepath.Base(targetResolved)) {
		return exitErrKind(ExitFailure, ErrKindSafety, "Refusing to bulk-delete '%s': only directories named 'exports' can be bulk-cleaned.", targetResolved)
	}
	if isDangerousPath(targetResolved, deps.HomeDir) {
		return exitErrKind(ExitFailure, ErrKindSafety, "Refusing to clean protected path: %s", targetResolved)
	}
	info, err := os.Stat(targetResolved)
	if err != nil || !info.IsDir() {
		fmt.Fprintf(deps.Stderr, "Nothing to clean (%s does not exist).\n", targetResolved)
		return nil
	}
	children, err := os.ReadDir(targetResolved)
	if err != nil || len(children) == 0 {
		fmt.Fprintf(deps.Stderr, "Nothing to clean (%s is already empty).\n", targetResolved)
		return nil
	}

	fileCount, totalBytes := dirFileStats(targetResolved)
	topDirs := 0
	for _, c := range children {
		if c.IsDir() {
			topDirs++
		}
	}
	detail := fmt.Sprintf("%d file(s)", fileCount)
	if topDirs > 0 && fileCount == 0 {
		detail = fmt.Sprintf("%d empty folder(s)", topDirs)
	}

	fmt.Fprintf(deps.Stderr, "About to delete %s (%s) inside: %s/\n", detail, humanSize(float64(totalBytes)), targetResolved)
	if !deps.ConfirmYes(deps.Stderr, "Continue? [y/N] ") {
		fmt.Fprintln(deps.Stderr, "Cancelled.")
		return nil
	}

	for _, item := range children {
		itemPath := filepath.Join(targetResolved, item.Name())
		if rmErr := os.RemoveAll(itemPath); rmErr != nil {
			return wrapErrKind(ExitFailure, ErrKindIO, rmErr, "removing %s", itemPath)
		}
	}
	fmt.Fprintf(deps.Stderr, "Cleaned %s (%s) from %s/.\n", detail, humanSize(float64(totalBytes)), targetResolved)
	return nil
}

func langFor(path string) string {
	if strings.EqualFold(filepath.Ext(path), ".txt") {
		return "text"
	}
	return detectLanguage(path)
}

func decodeText(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	// Fallback to Latin-1 byte mapping.
	runes := make([]rune, len(raw))
	for i, b := range raw {
		runes[i] = rune(b)
	}
	return string(runes)
}

// TokenEstimate holds estimated token counts across LLM providers.
type TokenEstimate struct {
	ChatGPT int64
	Claude  int64
	Gemini  int64
}

// ExecuteRequest carries an opaquely forwarded subcommand and raw flags.
type ExecuteRequest struct {
	Subcommand string
	Args       []string
}

// ExecuteResult contains rendered export output and summary metadata.
type ExecuteResult struct {
	OutputPath string
	Payload    []byte
	TotalBytes int64
	Included   int
	Skipped    int
	Summarized int
	Tokens     TokenEstimate
	Copied     bool
}

func isEmojiModifier(r rune) bool {
	return r == emojiZWJ ||
		(r >= emojiVSMin && r <= emojiVSMax) ||
		(r >= emojiSkinMin && r <= emojiSkinMax)
}

func classifyWordRune(s string, idx int) runeClassification {
	b := s[idx]
	if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
		return runeClassification{isOK: true, size: 1, isUpper: b >= 'A' && b <= 'Z'}
	}
	if b == '_' {
		return runeClassification{isOK: true, size: 1, isUnderscore: true}
	}
	if b >= 0x80 {
		r, sz := utf8.DecodeRuneInString(s[idx:])
		if sz <= 0 {
			sz = 1
		}
		if unicode.IsLetter(r) {
			if r <= maxLatinExtRune {
				return runeClassification{isOK: true, size: sz, isUpper: unicode.IsUpper(r), isLatinExt: true}
			}
			return runeClassification{isOK: true, size: sz, isUpper: unicode.IsUpper(r), isOtherScript: true}
		}
	}
	return runeClassification{}
}

func segmentCost(in segmentInput) tokenCost {
	if in.length == 0 {
		return tokenCost{}
	}
	var cost tokenCost
	latinLen := in.length - in.otherScript
	if latinLen > 0 {
		base := 1.0
		if !in.isFirst {
			base = nonFirstSegBase
		}
		if latinLen > gptSubwordBaseLen {
			base += float64(latinLen-gptSubwordBaseLen) / gptSubwordCharStep
		}
		cost.gpt += base + float64(in.latinExt)*latinExtGPTWeight
		switch {
		case in.isFirst:
			cost.gemini += base*nonFirstGeminiScale + float64(in.latinExt)*latinExtGeminiWeight
			cost.claude += base*nonFirstClaudeScale + float64(in.latinExt)*latinExtClaudeWeight
		case in.isAfterCamel:
			cost.gemini += (base+camelGeminiDelta)*nonFirstGeminiScale + float64(in.latinExt)*latinExtGeminiWeight
			cost.claude += (base+camelClaudeDelta)*camelClaudeScale + float64(in.latinExt)*latinExtClaudeWeight
		default:
			cost.gemini += base*subseqGeminiScale + float64(in.latinExt)*latinExtGeminiWeight
			cost.claude += (base+subseqClaudeAdd)*nonFirstClaudeScale + float64(in.latinExt)*latinExtClaudeWeight
		}
	}
	if in.otherScript > 0 {
		cost.gpt += float64(in.otherScript) * otherScriptGPTCost
		cost.gemini += float64(in.otherScript) * otherScriptGemCost
		cost.claude += float64(in.otherScript) * otherScriptClaude
	}
	return cost
}

func scanWhitespaceCost(text string, idx int) (int, tokenCost) {
	n := len(text)
	firstByte := text[idx]
	start := idx
	newlines := 0
	for idx < n && (text[idx] == ' ' || text[idx] == '\t' || text[idx] == '\n' || text[idx] == '\r') {
		if text[idx] == '\n' {
			newlines++
		}
		idx++
	}
	wsLen := idx - start
	if newlines == 0 && wsLen == 1 && firstByte == ' ' {
		if idx >= n {
			return idx, tokenCost{gpt: 1.0, gemini: 1.0, claude: 1.0}
		}
		if rc := classifyWordRune(text, idx); rc.isOK && !rc.isUnderscore {
			return idx, tokenCost{}
		}
		if text[idx] >= '0' && text[idx] <= '9' {
			return idx, tokenCost{gpt: 1.0, gemini: 1.0, claude: 1.0}
		}
		return idx, tokenCost{gpt: punctSpaceGPTCost, gemini: punctSpaceGeminiCost, claude: punctSpaceClaudeCost}
	}
	extraWS := float64(wsLen - newlines)
	return idx, tokenCost{
		gpt:    float64(newlines/2)*newlineEvenWeight + float64(newlines%2)*newlineOddGPTWeight + extraWS/extraSpaceDivGPT,
		gemini: float64(newlines)*newlineEvenWeight + extraWS/extraSpaceDivOther,
		claude: float64(newlines)*newlineEvenWeight + extraWS/extraSpaceDivOther,
	}
}

func scanIdentifierCost(text string, idx int) (int, tokenCost) {
	first := classifyWordRune(text, idx)
	if !first.isOK {
		return idx, tokenCost{}
	}
	segLen, segLatinExt, segOther, letterSegs, underscores := 0, 0, 0, 0, 0
	isAfterCamel, isPrevLower := false, false
	var cost tokenCost

	if first.isUnderscore {
		underscores++
	} else {
		segLen = 1
		if first.isLatinExt {
			segLatinExt = 1
		}
		if first.isOtherScript {
			segOther = 1
		}
		isPrevLower = !first.isUpper
	}
	idx += first.size

	n := len(text)
	for idx < n {
		next := classifyWordRune(text, idx)
		if !next.isOK {
			break
		}
		if next.isUnderscore {
			if segLen > 0 {
				segCost := segmentCost(segmentInput{length: segLen, latinExt: segLatinExt, otherScript: segOther, isFirst: letterSegs == 0, isAfterCamel: isAfterCamel})
				cost.gpt, cost.gemini, cost.claude = cost.gpt+segCost.gpt, cost.gemini+segCost.gemini, cost.claude+segCost.claude
				letterSegs++
				segLen, segLatinExt, segOther = 0, 0, 0
				isAfterCamel = false
			}
			underscores++
			cost.gpt += underscoreGPTCost
			cost.gemini += underscoreGeminiCost
			cost.claude += underscoreClaudeCost
			isPrevLower = false
			idx += next.size
			continue
		}
		if isPrevLower && next.isUpper && segLen > 0 {
			segCost := segmentCost(segmentInput{length: segLen, latinExt: segLatinExt, otherScript: segOther, isFirst: letterSegs == 0, isAfterCamel: isAfterCamel})
			cost.gpt, cost.gemini, cost.claude = cost.gpt+segCost.gpt, cost.gemini+segCost.gemini, cost.claude+segCost.claude
			letterSegs++
			segLen, segLatinExt, segOther = 0, 0, 0
			isAfterCamel = true
		}
		segLen++
		if next.isLatinExt {
			segLatinExt++
		}
		if next.isOtherScript {
			segOther++
		}
		isPrevLower = !next.isUpper
		idx += next.size
	}

	if segLen > 0 {
		segCost := segmentCost(segmentInput{length: segLen, latinExt: segLatinExt, otherScript: segOther, isFirst: letterSegs == 0, isAfterCamel: isAfterCamel})
		cost.gpt, cost.gemini, cost.claude = cost.gpt+segCost.gpt, cost.gemini+segCost.gemini, cost.claude+segCost.claude
		letterSegs++
	}
	if letterSegs == 0 && underscores > 0 {
		cost.gpt += float64(underscores) * bareUnderGPTCost
		cost.gemini += float64(underscores) * bareUnderGeminiCost
		cost.claude += float64(underscores) * bareUnderClaudeCost
	} else if first.isUnderscore && letterSegs > 0 {
		cost.gpt += leadingUnderGPTCost
		cost.gemini += leadingUnderGeminiCost
		cost.claude += leadingUnderClaudeCost
	}
	return idx, cost
}

func scanSymbolCost(text string, idx int) (int, tokenCost) {
	r, size := utf8.DecodeRuneInString(text[idx:])
	if size <= 0 {
		size = 1
	}
	idx += size
	if isEmojiModifier(r) {
		return idx, tokenCost{gpt: symbolModCost, gemini: symbolModCost, claude: symbolModCost}
	}
	if r <= maxLatinExtRune {
		return idx, tokenCost{gpt: 1.0, gemini: 1.0, claude: nonFirstClaudeScale}
	}
	cost := tokenCost{gpt: symbolBaseGPT, gemini: symbolBaseGemini, claude: symbolBaseClaude}
	n := len(text)
	for idx < n {
		nr, nsz := utf8.DecodeRuneInString(text[idx:])
		if nsz <= 0 || !isEmojiModifier(nr) {
			break
		}
		idx += nsz
		cost.gpt, cost.gemini, cost.claude = cost.gpt+symbolModCost, cost.gemini+symbolModCost, cost.claude+symbolModCost
		if nr == emojiZWJ && idx < n {
			jr, jsz := utf8.DecodeRuneInString(text[idx:])
			if jsz > 0 && jr >= 0x80 && !unicode.IsSpace(jr) {
				idx += jsz
				cost.gpt, cost.gemini, cost.claude = cost.gpt+symbolModCost, cost.gemini+symbolModCost, cost.claude+symbolModCost
			}
		}
	}
	return idx, cost
}

func estimateTokens(text string) TokenEstimate {
	if len(text) == 0 {
		return TokenEstimate{}
	}

	var total tokenCost
	n := len(text)
	for i := 0; i < n; {
		b := text[i]
		if b == '\n' || b == '\r' || b == ' ' || b == '\t' {
			var step tokenCost
			i, step = scanWhitespaceCost(text, i)
			total.gpt, total.gemini, total.claude = total.gpt+step.gpt, total.gemini+step.gemini, total.claude+step.claude
			continue
		}
		// Digits: OpenAI=3/token, Gemini/Claude=1/token.
		if b >= '0' && b <= '9' {
			start := i
			for i < n && text[i] >= '0' && text[i] <= '9' {
				i++
			}
			dLen := i - start
			total.gpt += float64((dLen + gptSingleDigitGap) / gptDigitChunkSize)
			total.gemini += float64(dLen)
			total.claude += float64(dLen)
			continue
		}
		if rc := classifyWordRune(text, i); rc.isOK {
			var step tokenCost
			i, step = scanIdentifierCost(text, i)
			total.gpt, total.gemini, total.claude = total.gpt+step.gpt, total.gemini+step.gemini, total.claude+step.claude
			continue
		}
		if b >= 0x80 {
			var step tokenCost
			i, step = scanSymbolCost(text, i)
			total.gpt, total.gemini, total.claude = total.gpt+step.gpt, total.gemini+step.gemini, total.claude+step.claude
			continue
		}

		start := i
		for i < n {
			ch := text[i]
			if ch >= 0x80 || ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' ||
				(ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' {
				break
			}
			i++
		}
		pLen := i - start
		if pLen == 1 {
			total.gpt += punctSingleGPT
			total.gemini += punctSingleGemini
			total.claude += punctSingleClaude
		} else {
			total.gpt += punctRunBaseGPT + float64(pLen)*punctRunStepGPT
			total.gemini += punctRunBaseGemini + float64(pLen)*punctRunStepGemini
			total.claude += punctRunBaseClaude + float64(pLen)*punctRunStepClaude
		}
	}

	return TokenEstimate{
		ChatGPT: int64(total.gpt + 0.5),
		Claude:  int64(total.claude + 0.5),
		Gemini:  int64(total.gemini + 0.5),
	}
}

func relativeSlashPath(root, fullPath string) string {
	rel, err := filepath.Rel(root, fullPath)
	if err != nil {
		return filepath.ToSlash(fullPath)
	}
	return filepath.ToSlash(rel)
}

func readFileCapped(path string, maxSize int64) (raw []byte, size int64, isOversized bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, false, err
	}
	size = info.Size()
	if size < 0 {
		return nil, 0, false, fmt.Errorf("invalid negative file size %d for %s", size, path)
	}
	if size > maxSize {
		return nil, size, true, nil
	}
	allocSize := size
	if allocSize < math.MaxInt64 {
		allocSize++
	}
	buf := make([]byte, allocSize)
	total := 0
	for total < len(buf) {
		n, readErr := f.Read(buf[total:])
		total += n
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, size, false, readErr
		}
	}
	if total == len(buf) {
		rest, readErr := io.ReadAll(io.LimitReader(f, maxSize-int64(total)+1))
		if readErr != nil {
			return nil, size, false, readErr
		}
		buf = append(buf[:total], rest...)
		total = len(buf)
	}
	if int64(total) > maxSize {
		return nil, int64(total), true, nil
	}
	return buf[:total], int64(total), false, nil
}

func formatLargestFilesHint(root string, valid []validFile, extra sizedPath) string {
	candidates := make([]sizedPath, 0, len(valid)+1)
	for _, vf := range valid {
		candidates = append(candidates, sizedPath{Path: vf.Path, Size: int64(len(vf.Content))})
	}
	if extra.Path != "" {
		candidates = append(candidates, extra)
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Size > candidates[j].Size
	})
	limit := 5
	if len(candidates) < limit {
		limit = len(candidates)
	}
	parts := make([]string, 0, limit)
	for _, c := range candidates[:limit] {
		parts = append(parts, fmt.Sprintf("%s (%s)", relativeSlashPath(root, c.Path), humanSize(float64(c.Size))))
	}
	return strings.Join(parts, ", ")
}

func collectValidFiles(out io.Writer, root string, files []string, maxSize, maxTotalSize int64) ([]validFile, []sizedPath, error) {
	valid := make([]validFile, 0, len(files))
	var oversized []sizedPath
	var totalBytes int64
	for _, f := range files {
		raw, size, isOversized, err := readFileCapped(f, maxSize)
		if err != nil {
			fmt.Fprintf(out, "  skipped (read): %s\n", relativeSlashPath(root, f))
			continue
		}
		if isOversized {
			oversized = append(oversized, sizedPath{Path: f, Size: size})
			fmt.Fprintf(out, "  skipped (size): %s\n", relativeSlashPath(root, f))
			continue
		}
		if isBinaryBytes(raw) {
			oversized = append(oversized, sizedPath{Path: f, Size: size})
			fmt.Fprintf(out, "  skipped (binary): %s\n", relativeSlashPath(root, f))
			continue
		}
		content := raw
		if !utf8.Valid(raw) {
			content = []byte(decodeText(raw))
		}
		contentLen := int64(len(content))
		if maxTotalSize > 0 && totalBytes+contentLen > maxTotalSize {
			top := formatLargestFilesHint(root, valid, sizedPath{Path: f, Size: contentLen})
			return nil, nil, exitErrKind(ExitFailure, ErrKindSafety,
				"export payload exceeds --max-total-size (%s); largest files: %s. Use ##ONLY / ##HIDDEN / ##DETAILED in .retaexport or raise --max-total-size",
				humanSize(float64(maxTotalSize)), top)
		}
		totalBytes += contentLen
		valid = append(valid, validFile{Path: f, Content: content})
	}
	return valid, oversized, nil
}

func writeEmbeddedTrees(out *bytes.Buffer, trees []embeddedTree) {
	for _, t := range trees {
		fmt.Fprintf(out, "## Tree: `%s`\n\n", t.name)
		out.WriteString("```text\n")
		out.WriteString(t.text)
		if !strings.HasSuffix(t.text, "\n") {
			out.WriteByte('\n')
		}
		out.WriteString("```\n\n---\n\n")
	}
}

func maxBacktickFence(content []byte) string {
	maxRun := 0
	cur := 0
	for _, ch := range content {
		if ch == '`' {
			cur++
			if cur > maxRun {
				maxRun = cur
			}
		} else {
			cur = 0
		}
	}
	if maxRun < 3 {
		return "```"
	}
	return strings.Repeat("`", maxRun+1)
}

func renderExportMarkdown(in exportRenderInput) ([]byte, int64) {
	estimatedCap := 512 + (len(in.valid)+len(in.skipped)+len(in.summaries))*160
	for _, vf := range in.valid {
		estimatedCap += len(vf.Content)
	}
	var out bytes.Buffer
	out.Grow(estimatedCap)
	fmt.Fprintf(&out, "# Project Export — %s\n\n", filepath.Base(in.root))
	fmt.Fprintf(&out, "**Root:** `%s`\n\n", in.root)
	fmt.Fprintf(&out, "**Files:** %d\n\n", in.totalFiles)
	out.WriteString("---\n\n")
	if len(in.trees) > 0 {
		writeEmbeddedTrees(&out, in.trees)
	}
	out.WriteString("## Contents\n\n")

	for _, vf := range in.valid {
		fmt.Fprintf(&out, "- `%s`\n", relativeSlashPath(in.root, vf.Path))
	}
	for _, sp := range in.skipped {
		fmt.Fprintf(&out, "- `%s` (%s, content omitted)\n", relativeSlashPath(in.root, sp.Path), humanSize(float64(sp.Size)))
	}
	for _, sm := range in.summaries {
		fmt.Fprintf(&out, "- `%s/` (%s, content omitted)\n", relativeSlashPath(in.root, sm.Path), humanSize(float64(sm.Size)))
	}
	out.WriteString("\n---\n\n")

	var totalBytes int64
	for _, vf := range in.valid {
		size := int64(len(vf.Content))
		totalBytes += size
		fmt.Fprintf(&out, "## `%s`\n\n", relativeSlashPath(in.root, vf.Path))
		fmt.Fprintf(&out, "Size: %s bytes\n\n", formatCommas(size))
		if len(bytes.TrimSpace(vf.Content)) == 0 {
			out.WriteString("_(empty file)_\n\n")
		}
		fence := maxBacktickFence(vf.Content)
		fmt.Fprintf(&out, "%s%s\n", fence, langFor(vf.Path))
		out.Write(vf.Content)
		if len(vf.Content) == 0 || vf.Content[len(vf.Content)-1] != '\n' {
			out.WriteByte('\n')
		}
		fmt.Fprintf(&out, "%s\n\n---\n\n", fence)
	}

	for _, sp := range in.skipped {
		fmt.Fprintf(&out, "## `%s`\n\n", relativeSlashPath(in.root, sp.Path))
		fmt.Fprintf(&out, "Size: %s bytes\n\n", formatCommas(sp.Size))
		out.WriteString("_(Content was not included by reta export)_\n\n---\n\n")
	}
	for _, sm := range in.summaries {
		fmt.Fprintf(&out, "## `%s/`\n\n", relativeSlashPath(in.root, sm.Path))
		fmt.Fprintf(&out, "Size: %s bytes\n\n", formatCommas(sm.Size))
		out.WriteString("_(Directory content was not included by reta export)_\n\n---\n\n")
	}
	return out.Bytes(), totalBytes
}

func isSubcommandArg(arg string) bool {
	return arg == "export" || strings.HasPrefix(arg, "export-")
}

type invocationConfig struct {
	shouldClean        bool
	shouldCleanExports bool
	shouldCopy         bool
	isCodeOnly         bool
	profile            string
}

func resolveInvocationCommand(cmdName string) invocationConfig {
	cmd := strings.ToLower(strings.TrimSpace(cmdName))
	cmd = strings.TrimSuffix(cmd, ".exe")
	switch cmd {
	case "", "export", "export-context", "reta", "reta-export":
		return invocationConfig{}
	case "export-clean":
		return invocationConfig{shouldClean: true}
	case "export-clean-exports":
		return invocationConfig{shouldCleanExports: true}
	case "export-c":
		return invocationConfig{shouldCopy: true}
	case "export-code":
		return invocationConfig{isCodeOnly: true}
	case "export-code-c":
		return invocationConfig{isCodeOnly: true, shouldCopy: true}
	}

	if !strings.HasPrefix(cmd, "export-") {
		return invocationConfig{}
	}
	rest := strings.TrimPrefix(cmd, "export-")
	var copyAfter bool
	if strings.HasSuffix(rest, clipboardSuffix) && len(rest) > len(clipboardSuffix) {
		copyAfter = true
		rest = strings.TrimSuffix(rest, clipboardSuffix)
	}
	if rest == "map" {
		rest = presetRepoMap
	}
	if rest == presetCode {
		return invocationConfig{isCodeOnly: true, shouldCopy: copyAfter}
	}
	return invocationConfig{profile: rest, shouldCopy: copyAfter}
}

func normalizeExecutionRequest(req ExecuteRequest) (string, []string) {
	cmd := strings.ToLower(strings.TrimSpace(req.Subcommand))
	cmd = strings.TrimSuffix(cmd, ".exe")
	args := req.Args
	isWrapperCmd := cmd == "" || cmd == "export" || cmd == "export-context" || cmd == "reta" || cmd == "reta-export"
	if isWrapperCmd && len(args) > 0 && isSubcommandArg(args[0]) {
		return args[0], args[1:]
	}
	return req.Subcommand, args
}

// Execute runs an opaquely forwarded export command and returns structured output.
func Execute(req ExecuteRequest, deps Deps) (ExecuteResult, error) {
	cmdName, args := normalizeExecutionRequest(req)
	return runExportWithCommand(cmdName, args, deps)
}

// Run executes the standalone export CLI.
func Run(args []string) error {
	return RunWithDeps(args, Deps{})
}

// RunInvocation executes a named export subcommand or profile invocation.
func RunInvocation(cmdName string, args []string) error {
	return RunInvocationWithDeps(cmdName, args, Deps{})
}

// RunInvocationWithDeps executes a named export subcommand using injected dependencies.
func RunInvocationWithDeps(cmdName string, args []string, deps Deps) error {
	_, err := Execute(ExecuteRequest{Subcommand: cmdName, Args: args}, deps)
	return err
}

// RunWithDeps exports project files using injected dependencies.
func RunWithDeps(args []string, deps Deps) error {
	_, err := Execute(ExecuteRequest{Args: args}, deps)
	return err
}

func resolveEmbeddedTrees(dslCfg *RetaExportConfig, refs []TreeRef, activeMode, root, skipAbs string) ([]embeddedTree, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	out := make([]embeddedTree, 0, len(refs))
	for _, ref := range refs {
		treeProf, issues := ResolveProfileForMode(dslCfg, ref.Name, activeMode)
		if errs := filterDSLErrors(issues); len(errs) > 0 {
			return nil, exitErrKind(ExitFailure, ErrKindConfig, "tree [%s] error: %s", ref.Name, formatDSLIssues(errs))
		}
		res := renderTreeData(root, treeProf, skipAbs)
		out = append(out, embeddedTree{name: ref.Name, text: res.treeText})
	}
	return out, nil
}

func writeExportPayload(output string, writeToFile, toStdout, shouldCopy bool, rendered []byte, deps Deps) (string, error) {
	writtenPath := ""
	if writeToFile {
		if err := os.MkdirAll(filepath.Dir(output), defaultDirPerm); err != nil {
			return "", wrapErrKind(ExitFailure, ErrKindIO, err, "creating output dir")
		}
		if err := os.WriteFile(output, rendered, defaultFilePerm); err != nil {
			return "", wrapErrKind(ExitFailure, ErrKindIO, err, "writing %s", output)
		}
		writtenPath = output
	}
	if toStdout {
		if _, writeErr := deps.Stdout.Write(rendered); writeErr != nil {
			return "", wrapErrKind(ExitFailure, ErrKindIO, writeErr, "writing export payload to stdout")
		}
	}
	if shouldCopy {
		if deps.CopyFile == nil {
			return "", exitErrKind(ExitFailure, ErrKindClipboard, "clipboard copy callback is not configured")
		}
		if copyErr := deps.CopyFile(writtenPath); copyErr != nil {
			return "", wrapErrKind(ExitFailure, ErrKindClipboard, copyErr, "copying export to clipboard")
		}
	}
	return writtenPath, nil
}

func runExportWithCommand(cmdName string, args []string, deps Deps) (ExecuteResult, error) {
	deps = normalizeDeps(deps)

	parser := newFlagParser()
	var showHelp bool
	var toStdout bool
	var shouldClean bool
	var shouldCleanExports bool
	var shouldCopy bool
	var isCodeOnly bool
	rootArg := "."
	dirArg := "exports"
	outputArg := ""
	profileArg := ""
	formatArg := ""
	maxSizeStr := defaultMaxFileSize
	maxTotalSizeStr := defaultMaxTotalSize
	var includeArgs []string
	warnMBStr := defaultWarnMB

	parser.Bool(&showHelp, "help", "h")
	parser.Bool(&toStdout, "stdout", "")
	parser.Bool(&shouldClean, "clean", "")
	parser.Bool(&shouldCleanExports, "clean-exports", "")
	parser.Bool(&shouldCopy, "copy", "c")
	parser.Bool(&isCodeOnly, "code", "")
	parser.String(&rootArg, "root", "r")
	parser.String(&dirArg, "dir", "d")
	parser.String(&outputArg, "output", "o")
	parser.String(&profileArg, "profile", "p")
	parser.String(&formatArg, "format", "")
	parser.String(&maxSizeStr, "max-size", "")
	parser.String(&maxTotalSizeStr, "max-total-size", "")
	parser.StringSlice(&includeArgs, "include", "")
	parser.String(&warnMBStr, "warn-mb", "")

	pos, err := parser.Parse(args)
	if err != nil {
		return ExecuteResult{}, err
	}
	if showHelp {
		printHelp(deps.Stdout)
		return ExecuteResult{}, nil
	}
	if len(pos) > 0 {
		return ExecuteResult{}, exitErrKind(ExitUsage, ErrKindUsage, "unexpected argument: %s", pos[0])
	}

	if formatArg != "" && !isValidExportFormat(formatArg) {
		return ExecuteResult{}, exitErrKind(ExitUsage, ErrKindUsage, "invalid --format value %q (expected full, repomap, or tiered)", formatArg)
	}

	warnMB, err := strconv.ParseFloat(warnMBStr, 64)
	if err != nil || math.IsNaN(warnMB) || math.IsInf(warnMB, 0) || warnMB < 0 {
		return ExecuteResult{}, exitErrKind(ExitUsage, ErrKindUsage, "invalid --warn-mb value: %s", warnMBStr)
	}

	root := resolveAbs(rootArg)
	maxSize, err := parseSize(maxSizeStr)
	if err != nil {
		return ExecuteResult{}, exitErrKind(ExitUsage, ErrKindUsage, "invalid --max-size '%s': %v", maxSizeStr, err)
	}
	maxTotalSize, err := parseSize(maxTotalSizeStr)
	if err != nil {
		return ExecuteResult{}, exitErrKind(ExitUsage, ErrKindUsage, "invalid --max-total-size '%s': %v", maxTotalSizeStr, err)
	}

	if isDangerousPath(root, deps.HomeDir) {
		return ExecuteResult{}, exitErrKind(ExitFailure, ErrKindSafety, "Refusing to scan protected path: %s", root)
	}
	if _, err := os.Stat(root); err != nil {
		return ExecuteResult{}, exitErrKind(ExitFailure, ErrKindIO, "Root not found: %s", root)
	}
	if deps.RequireSignature != nil {
		if err := deps.RequireSignature(root); err != nil {
			return ExecuteResult{}, exitErrKind(ExitFailure, ErrKindSafety, "%s", err.Error())
		}
	}

	inv := resolveInvocationCommand(cmdName)
	if inv.shouldClean {
		shouldClean = true
	}
	if inv.shouldCleanExports {
		shouldCleanExports = true
	}
	if inv.shouldCopy {
		shouldCopy = true
	}
	if inv.isCodeOnly {
		isCodeOnly = true
	}
	if profileArg == "" && inv.profile != "" {
		profileArg = inv.profile
	}

	if shouldCleanExports {
		baseOutput := resolveOutputFromDir(root, dirArg, deps.HomeDir)
		if outputArg != "" {
			baseOutput = resolveAbs(outputArg)
		}
		return ExecuteResult{}, cleanExportsDir(root, filepath.Dir(baseOutput), deps)
	}

	dslCfg, parseIssues, hasDSL, err := loadRetaExport(root)
	if err != nil {
		return ExecuteResult{}, wrapErrKind(ExitFailure, ErrKindConfig, err, "loading %s from %s", RetaExportFileName, root)
	}
	if hasDSL {
		if errs := filterDSLErrors(parseIssues); len(errs) > 0 {
			return ExecuteResult{}, exitErrKind(ExitFailure, ErrKindConfig, "invalid %s: %s", RetaExportFileName, formatDSLIssues(errs))
		}
	}

	targetProfile := strings.ToLower(strings.TrimSpace(profileArg))
	if targetProfile == "map" {
		targetProfile = presetRepoMap
	}
	if targetProfile == "" {
		if isCodeOnly {
			targetProfile = presetCode
		} else {
			targetProfile = presetDefault
		}
	}
	explicitMode := ""
	if isCodeOnly {
		explicitMode = flagCode
	}

	var resolved ResolvedProfile
	var exportignore ExportIgnoreRules
	activePresetMode := ""
	activeCodeOnly := isCodeOnly

	if hasDSL {
		lookupProfile := targetProfile
		if isCodeOnly && profileArg == "" {
			lookupProfile = presetDefault
		}
		var resolveIssues []DSLIssue
		resolved, resolveIssues = ResolveProfileForMode(dslCfg, lookupProfile, explicitMode)
		if errs := filterDSLErrors(resolveIssues); len(errs) > 0 {
			return ExecuteResult{}, exitErrKind(ExitFailure, ErrKindConfig, "profile [%s] error: %s", lookupProfile, formatDSLIssues(errs))
		}
		resolved = resolveProfileForRoot(root, resolved)
		activePresetMode = resolved.PresetMode
		if activePresetMode == presetCode || explicitMode == flagCode {
			activeCodeOnly = true
		}
	} else {
		if targetProfile != presetDefault {
			var resolveIssues []DSLIssue
			resolved, resolveIssues = ResolveProfileForMode(nil, targetProfile, explicitMode)
			if errs := filterDSLErrors(resolveIssues); len(errs) > 0 {
				return ExecuteResult{}, exitErrKind(ExitFailure, ErrKindConfig, "profile [%s] error: %s", targetProfile, formatDSLIssues(errs))
			}
			activePresetMode = resolved.PresetMode
			if activePresetMode == presetCode {
				activeCodeOnly = true
			}
		}
		exportignore, err = loadExportignore(root)
		if err != nil {
			return ExecuteResult{}, wrapErrKind(ExitFailure, ErrKindConfig, err, "loading .exportignore from %s", root)
		}
	}
	effectiveMode := activeModeForPreset(activePresetMode, targetProfile, activeCodeOnly)

	output := resolveOutputFromDirWithFile(root, dirArg, defaultFilenameForProfile(resolved), deps.HomeDir)
	if outputArg != "" {
		output = resolveAbs(outputArg)
	}

	if shouldClean {
		if info, statErr := os.Stat(output); statErr == nil && info.Mode().IsRegular() {
			if rmErr := os.Remove(output); rmErr != nil {
				return ExecuteResult{}, wrapErrKind(ExitFailure, ErrKindIO, rmErr, "removing %s", output)
			}
			fmt.Fprintf(deps.Stderr, "Removed old export: %s\n", output)
		}
	}

	activeFormat := strings.ToLower(strings.TrimSpace(formatArg))
	if activeFormat == "" {
		if resolved.Format != "" {
			activeFormat = resolved.Format
		} else {
			activeFormat = formatFull
		}
	}

	writeToFile := !toStdout || outputArg != "" || shouldCopy
	fmt.Fprintf(deps.Stderr, "Scanning: %s\n", root)
	if writeToFile {
		fmt.Fprintf(deps.Stderr, "Output:   %s\n", output)
	}
	fmt.Fprintf(deps.Stderr, "Max size: %s\n", humanSize(float64(maxSize)))
	if hasDSL {
		fmt.Fprintf(deps.Stderr, "Profile:  %s (format: %s, source: %s)\n", resolved.Name, activeFormat, RetaExportFileName)
	} else {
		ruleCount := len(exportignore.Detailed) + len(exportignore.Hidden) + len(exportignore.Include)
		if ruleCount > 0 {
			fmt.Fprintf(deps.Stderr, "Ignore:   %d rules from .exportignore (%d detailed, %d hidden, %d include)\n",
				ruleCount, len(exportignore.Detailed), len(exportignore.Hidden), len(exportignore.Include))
		}
	}
	fmt.Fprintln(deps.Stderr)

	if resolved.Kind == blockKindTree {
		rendered, entryCount, totalBytes := renderTreeDocument(root, resolved.Name, resolved, output)
		if entryCount == 0 {
			return ExecuteResult{}, exitErrKind(ExitFailure, ErrKindEmpty, "No matching files.")
		}
		writtenPath, writeErr := writeExportPayload(output, writeToFile, toStdout, shouldCopy, rendered, deps)
		if writeErr != nil {
			return ExecuteResult{}, writeErr
		}
		est := estimateTokens(unsafe.String(unsafe.SliceData(rendered), len(rendered)))
		fmt.Fprintln(deps.Stderr, "Done.")
		fmt.Fprintf(deps.Stderr, "Tree:   %d entries, Total referenced: %s\n", entryCount, humanSize(float64(totalBytes)))
		fmt.Fprintf(deps.Stderr, "Tokens: ~%s ChatGPT (o200k) | ~%s Gemini | ~%s Claude 4.7+ (est.)\n",
			formatCommas(est.ChatGPT), formatCommas(est.Gemini), formatCommas(est.Claude))
		if writtenPath != "" {
			fmt.Fprintf(deps.Stderr, "Output: %s\n", writtenPath)
		}
		return ExecuteResult{
			OutputPath: writtenPath,
			Payload:    rendered,
			TotalBytes: totalBytes,
			Included:   entryCount,
			Tokens:     est,
			Copied:     shouldCopy,
		}, nil
	}

	embeddedTrees, treeErr := resolveEmbeddedTrees(dslCfg, resolved.Trees, effectiveMode, root, output)
	if treeErr != nil {
		return ExecuteResult{}, treeErr
	}

	files, skipped, summaries := scanProject(scanConfig{
		root:         root,
		include:      includeArgs,
		exportignore: exportignore,
		profile:      resolved,
		hasDSL:       hasDSL,
		skipAbs:      output,
		codeOnly:     activeCodeOnly,
		presetMode:   activePresetMode,
	})
	if len(files) == 0 && len(embeddedTrees) == 0 {
		return ExecuteResult{}, exitErrKind(ExitFailure, ErrKindEmpty, "No matching files.")
	}

	fmt.Fprintf(deps.Stderr, "Found %d files (%d skipped, %d dirs summarized). Writing...\n\n", len(files), len(skipped), len(summaries))
	valid, oversized, collectErr := collectValidFiles(deps.Stderr, root, files, maxSize, maxTotalSize)
	if collectErr != nil {
		return ExecuteResult{}, collectErr
	}
	if len(oversized) > 0 {
		skipped = append(skipped, oversized...)
		sort.Slice(skipped, func(i, j int) bool {
			return lessFold(skipped[i].Path, skipped[j].Path)
		})
	}

	renderIn := exportRenderInput{
		root:       root,
		totalFiles: len(files),
		valid:      valid,
		skipped:    skipped,
		summaries:  summaries,
		trees:      embeddedTrees,
	}
	var rendered []byte
	var totalBytes int64
	switch activeFormat {
	case formatRepoMap:
		rendered, totalBytes = renderRepoMapExport(renderIn)
	case formatTiered:
		rendered, totalBytes = renderTieredExport(renderIn)
	default:
		rendered, totalBytes = renderExportMarkdown(renderIn)
	}

	writtenPath, writeErr := writeExportPayload(output, writeToFile, toStdout, shouldCopy, rendered, deps)
	if writeErr != nil {
		return ExecuteResult{}, writeErr
	}

	sizeMB := float64(totalBytes) / bytesPerMB
	est := estimateTokens(unsafe.String(unsafe.SliceData(rendered), len(rendered)))
	fmt.Fprintln(deps.Stderr, "\nDone.")
	fmt.Fprintf(deps.Stderr, "Files:  %d included, %d skipped, %d dirs summarized, Total: %s\n",
		len(valid), len(skipped), len(summaries), humanSize(float64(totalBytes)))
	fmt.Fprintf(deps.Stderr, "Tokens: ~%s ChatGPT (o200k) | ~%s Gemini | ~%s Claude 4.7+ (est.)\n",
		formatCommas(est.ChatGPT), formatCommas(est.Gemini), formatCommas(est.Claude))
	if writtenPath != "" {
		fmt.Fprintf(deps.Stderr, "Output: %s\n", writtenPath)
	}

	if sizeMB > warnMB {
		fmt.Fprintf(deps.Stderr, "\nWarning: %.2f MB exceeds %.1f MB threshold.\n", sizeMB, warnMB)
		fmt.Fprintln(deps.Stderr, "Add .retaexport / .exportignore rules or narrow with --include.")
	}
	return ExecuteResult{
		OutputPath: writtenPath,
		Payload:    rendered,
		TotalBytes: totalBytes,
		Included:   len(valid),
		Skipped:    len(skipped),
		Summarized: len(summaries),
		Tokens:     est,
		Copied:     shouldCopy,
	}, nil
}
