package retaexport

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	utf8BOM          = "\xef\xbb\xbf"
	defaultDirPerm   = os.FileMode(0o755)
	defaultFilePerm  = os.FileMode(0o644)
	bytesPerKB       = 1024
	bytesPerMB       = 1024 * 1024
	bytesPerGB       = 1024 * 1024 * 1024
	binaryProbeLimit = 4096
)

var osJunkFiles = map[string]bool{
	".DS_Store":   true,
	"Thumbs.db":   true,
	"desktop.ini": true,
}

var envTemplateFiles = map[string]bool{
	".env.example":  true,
	".env.sample":   true,
	".env.template": true,
}

var exportArtifactFiles = map[string]bool{
	"project_export.md":  true,
	"project_export.txt": true,
}

var ignoredVCSAndBuildDirs = map[string]bool{
	".git":           true,
	".hg":            true,
	".svn":           true,
	"__pycache__":    true,
	"__pypackages__": true,
	"venv":           true,
	".venv":          true,
	"env":            true,
	"ENV":            true,
	"node_modules":   true,
	".pnpm-store":    true,
	".yarn":          true,
	"dist":           true,
	"build":          true,
	"target":         true,
	".next":          true,
	".nuxt":          true,
	".output":        true,
	".angular":       true,
	".vite":          true,
	".dart_tool":     true,
	".expo":          true,
	".sass-cache":    true,
	".terraform":     true,
	".pytest_cache":  true,
	".mypy_cache":    true,
	".ruff_cache":    true,
}

var testDirs = map[string]bool{
	"tests": true, "test": true, "__tests__": true,
	"testdata": true, "testutil": true, "testutils": true,
}

var extLanguageMap = map[string]string{
	".py": "python", ".pyi": "python",
	".js": "javascript", ".jsx": "jsx", ".mjs": "javascript", ".cjs": "javascript",
	".ts": "typescript", ".tsx": "tsx",
	".vue": "vue", ".svelte": "svelte", ".astro": "astro",
	".go": "go", ".rs": "rust", ".java": "java",
	".kt": "kotlin", ".kts": "kotlin", ".scala": "scala", ".groovy": "groovy",
	".rb": "ruby", ".php": "php", ".cs": "csharp", ".fs": "fsharp", ".vb": "vbnet",
	".swift": "swift", ".m": "objectivec", ".mm": "objectivec",
	".c": "c", ".h": "c", ".cpp": "cpp", ".hpp": "cpp", ".cc": "cpp", ".cxx": "cpp", ".hxx": "cpp", ".hh": "cpp",
	".lua": "lua", ".pl": "perl", ".r": "r", ".R": "r", ".jl": "julia", ".dart": "dart",
	".ex": "elixir", ".exs": "elixir", ".erl": "erlang", ".gd": "gdscript",
	".sh": "bash", ".bash": "bash", ".zsh": "bash", ".fish": "fish", ".ps1": "powershell", ".psm1": "powershell",
	".html": "html", ".htm": "html", ".xhtml": "html",
	".css": "css", ".scss": "scss", ".sass": "sass", ".less": "less",
	".json": "json", ".jsonc": "jsonc", ".json5": "json5",
	".yml": "yaml", ".yaml": "yaml", ".toml": "toml",
	".ini": "ini", ".cfg": "ini", ".conf": "nginx", ".config": "xml", ".properties": "properties",
	".xml": "xml", ".plist": "xml",
	".mk": "makefile", ".mak": "makefile", ".cmake": "cmake", ".gradle": "groovy",
	".md": "markdown", ".markdown": "markdown", ".mdx": "mdx",
	".rst": "rst", ".adoc": "asciidoc", ".asciidoc": "asciidoc",
	".sql": "sql", ".graphql": "graphql", ".gql": "graphql", ".proto": "protobuf", ".prisma": "prisma",
	".service": "ini", ".socket": "ini", ".timer": "ini", ".target": "ini", ".mount": "ini",
}

var specialFileLanguageMap = map[string]string{
	"Dockerfile":          "dockerfile",
	"Containerfile":       "dockerfile",
	"Makefile":            "makefile",
	"makefile":            "makefile",
	"GNUmakefile":         "makefile",
	"Justfile":            "makefile",
	"justfile":            "makefile",
	"docker-compose.yml":  "yaml",
	"docker-compose.yaml": "yaml",
	"compose.yml":         "yaml",
	"compose.yaml":        "yaml",
	".env.example":        "bash",
	".env.sample":         "bash",
	".env.template":       "bash",
	".gitignore":          "bash",
	".exportignore":       "bash",
	".retaexport":         "ini",
	".dockerignore":       "bash",
	".editorconfig":       "bash",
	".nvmrc":              "bash",
	".python-version":     "bash",
	".ruby-version":       "bash",
	".node-version":       "bash",
	".tool-versions":      "bash",
}

func isEnvTemplateFile(name string) bool {
	return envTemplateFiles[strings.ToLower(name)]
}

func isExportArtifactFile(name string) bool {
	return exportArtifactFiles[strings.ToLower(name)]
}

func isIgnoredVCSOrBuildDir(name string) bool {
	return ignoredVCSAndBuildDirs[name]
}

func isEnvSecretFile(name string) bool {
	low := strings.ToLower(name)
	if low == ".env" {
		return true
	}
	return strings.HasPrefix(low, ".env.") && !isEnvTemplateFile(low)
}

func isOSJunkFile(name string) bool {
	return osJunkFiles[name]
}

func isMinifiedAssetFile(name string) bool {
	low := strings.ToLower(name)
	return strings.HasSuffix(low, ".min.js") ||
		strings.HasSuffix(low, ".min.mjs") ||
		strings.HasSuffix(low, ".min.cjs") ||
		strings.HasSuffix(low, ".min.css") ||
		strings.HasSuffix(low, ".bundle.js") ||
		strings.HasSuffix(low, ".chunk.js")
}

func isGeneratedExportArtifact(name string) bool {
	if isExportArtifactFile(name) {
		return true
	}
	low := strings.ToLower(name)
	return strings.HasSuffix(low, ".md") &&
		(strings.HasPrefix(low, "export_") || strings.HasPrefix(low, "tree_"))
}

func isBinaryBytes(rawBytes []byte) bool {
	limit := len(rawBytes)
	if limit > binaryProbeLimit {
		limit = binaryProbeLimit
	}
	return bytes.IndexByte(rawBytes[:limit], 0) >= 0
}

func normalizeText(raw string) string {
	cleaned := strings.TrimPrefix(raw, utf8BOM)
	return strings.ReplaceAll(cleaned, "\r\n", "\n")
}

func isTestDir(name string) bool {
	return testDirs[strings.ToLower(name)]
}

func isTestFilename(name string) bool {
	low := strings.ToLower(name)
	return strings.HasPrefix(low, "test_") ||
		strings.Contains(low, "_test.") ||
		strings.Contains(low, ".test.") ||
		strings.Contains(low, ".spec.") ||
		strings.HasSuffix(low, "_spec.rb") ||
		strings.HasSuffix(low, "test.java") ||
		strings.HasSuffix(low, "tests.java") ||
		strings.HasSuffix(low, "test.kt") ||
		low == "conftest.py"
}

func detectLanguage(filePath string) string {
	base := filepath.Base(filePath)
	if lang, ok := specialFileLanguageMap[base]; ok {
		return lang
	}
	ext := filepath.Ext(base)
	if lang, ok := extLanguageMap[ext]; ok {
		return lang
	}
	if lang, ok := extLanguageMap[strings.ToLower(ext)]; ok {
		return lang
	}
	return ""
}

func expandTilde(rawPath string, homeFn func() (string, error)) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return ""
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		if home, err := homeFn(); err == nil {
			if trimmed == "~" {
				return home
			}
			rel := filepath.FromSlash(strings.ReplaceAll(trimmed[2:], `\`, "/"))
			return filepath.Clean(filepath.Join(home, rel))
		}
	}
	return filepath.Clean(trimmed)
}

func resolveAbs(rawPath string) string {
	abs, err := filepath.Abs(rawPath)
	if err != nil {
		abs = filepath.Clean(rawPath)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}

func equalFoldOS(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func equalPath(a, b string) bool {
	return equalFoldOS(filepath.Clean(a), filepath.Clean(b))
}

func isDocFilename(relPosix, name string) bool {
	if name == "AGENTS.md" || name == "CLAUDE.md" {
		return true
	}
	clean := strings.Trim(filepath.ToSlash(relPosix), "/")
	if clean == "docs" || strings.HasPrefix(clean, "docs/") {
		return true
	}
	low := strings.ToLower(name)
	if strings.HasPrefix(low, "readme") ||
		strings.HasPrefix(low, "changelog") ||
		strings.HasPrefix(low, "license") ||
		strings.HasPrefix(low, "licence") ||
		low == "notice" || low == "authors" || low == "maintainers" {
		return true
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown", ".mdx", ".rst", ".adoc", ".asciidoc", ".txt":
		return true
	}
	return false
}

func isTestPath(relPosix, name string) bool {
	if isTestFilename(name) {
		return true
	}
	clean := strings.Trim(filepath.ToSlash(relPosix), "/")
	for _, seg := range strings.Split(clean, "/") {
		if isTestDir(seg) {
			return true
		}
	}
	return false
}
