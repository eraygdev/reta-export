package retaexport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	roleEntrypoint = "entrypoint"
	roleCore       = "core"
	roleConfig     = "config"
	roleTests      = "tests"
	roleUtility    = "utility"
	roleDocs       = "docs"
	roleCI         = "ci"

	maxRepoMapStructFields = 4
)

// Symbol represents an extracted function, type, class, or interface declaration.
type Symbol struct {
	Kind      string
	Name      string
	Signature string
	Line      int
}

// FileSymbols holds extracted architectural metadata for a source file.
type FileSymbols struct {
	Path         string
	Language     string
	Role         string
	Imports      []string
	InternalDeps []string
	ExternalDeps []string
	Symbols      []Symbol
}

type workspaceInfo struct {
	root       string
	goModule   string
	jsPackage  string
	rustCrate  string
	localRoots map[string]bool
}

var (
	tsImportFromRE  = regexp.MustCompile(`^\s*import\s+(?:.+?\s+from\s+)?["']([^"']+)["']`)
	tsImportSideRE  = regexp.MustCompile(`^\s*import\s+["']([^"']+)["']`)
	tsRequireRE     = regexp.MustCompile(`require\(\s*["']([^"']+)["']\s*\)`)
	tsFuncDeclRE    = regexp.MustCompile(`^(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*(?:<[^>]*>)?\s*\([^)]*\)(?:\s*:\s*[^{;]+)?`)
	tsClassDeclRE   = regexp.MustCompile(`^(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)([^{]*)`)
	tsIfaceDeclRE   = regexp.MustCompile(`^(?:export\s+)?interface\s+([A-Za-z_$][\w$]*)([^{]*)`)
	tsTypeDeclRE    = regexp.MustCompile(`^(?:export\s+)?type\s+([A-Za-z_$][\w$]*)(?:\s*<[^>]*>)?\s*=`)
	tsEnumDeclRE    = regexp.MustCompile(`^(?:export\s+)?(?:const\s+)?enum\s+([A-Za-z_$][\w$]*)`)
	tsArrowExportRE = regexp.MustCompile(`^export\s+(?:const|let)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?\([^)]*\)\s*(?::\s*[^=]+)?=>`)

	pyImportRE     = regexp.MustCompile(`^\s*import\s+(.+)$`)
	pyFromImportRE = regexp.MustCompile(`^\s*from\s+(\S+)\s+import\s+`)
	pyClassRE      = regexp.MustCompile(`^(\s*)class\s+([A-Za-z_]\w*)(?:\(([^)]*)\))?\s*:`)
	pyDefRE        = regexp.MustCompile(`^(\s*)(async\s+)?def\s+([A-Za-z_]\w*)\s*\(([^)]*)\)(?:\s*->\s*([^:]+))?\s*:`)

	rustUseRE    = regexp.MustCompile(`^\s*(?:pub\s+)?use\s+([^;]+);`)
	rustModRE    = regexp.MustCompile(`^\s*(?:pub\s+)?mod\s+([A-Za-z_]\w*)\s*;`)
	rustFnRE     = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?fn\s+([A-Za-z_]\w*)[^{;]*`)
	rustTypeRE   = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(struct|enum|trait)\s+([A-Za-z_]\w*)[^;{]*`)
	rustImplRE   = regexp.MustCompile(`^\s*impl(?:<[^>]*>)?\s+([^{]+)`)
	shellSrcRE   = regexp.MustCompile(`^\s*(?:source|\.)\s+["']?([^\s"'#;]+)["']?`)
	shellFnKwRE  = regexp.MustCompile(`^\s*function\s+([A-Za-z_][\w-]*)\s*(?:\(\s*\))?`)
	shellFnParRE = regexp.MustCompile(`^\s*([A-Za-z_][\w-]*)\s*\(\s*\)\s*\{?`)
)

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func appendUniqueStr(dst []string, val string) []string {
	if val == "" {
		return dst
	}
	for _, item := range dst {
		if item == val {
			return dst
		}
	}
	return append(dst, val)
}

func detectWorkspaceInfo(root string) workspaceInfo {
	info := workspaceInfo{
		root:       root,
		localRoots: make(map[string]bool),
	}
	if modBytes, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		for _, line := range strings.Split(normalizeText(string(modBytes)), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "module" {
				info.goModule = fields[1]
				break
			}
		}
	}
	if pkgBytes, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
		var pkg struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(pkgBytes, &pkg) == nil {
			info.jsPackage = pkg.Name
		}
	}
	if cargoBytes, err := os.ReadFile(filepath.Join(root, "Cargo.toml")); err == nil {
		for _, line := range strings.Split(normalizeText(string(cargoBytes)), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "name") && strings.Contains(trimmed, "=") {
				parts := strings.SplitN(trimmed, "=", 2)
				info.rustCrate = strings.Trim(strings.TrimSpace(parts[1]), `"'`)
				break
			}
		}
	}
	if entries, err := os.ReadDir(root); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			stem := strings.TrimSuffix(name, filepath.Ext(name))
			if stem != "" {
				info.localRoots[stem] = true
			}
		}
	}
	return info
}

func classifyImport(lang, imp string, ws workspaceInfo) bool {
	if strings.HasPrefix(imp, "./") || strings.HasPrefix(imp, "../") || strings.HasPrefix(imp, "@/") || strings.HasPrefix(imp, "~/") {
		return true
	}
	switch lang {
	case "go":
		return ws.goModule != "" && (imp == ws.goModule || strings.HasPrefix(imp, ws.goModule+"/"))
	case "python":
		if strings.HasPrefix(imp, ".") {
			return true
		}
		top := strings.SplitN(imp, ".", 2)[0]
		return ws.localRoots[top]
	case "rust":
		if strings.HasPrefix(imp, "crate::") || strings.HasPrefix(imp, "self::") || strings.HasPrefix(imp, "super::") || strings.HasPrefix(imp, "mod:") {
			return true
		}
		top := strings.SplitN(imp, "::", 2)[0]
		return (ws.rustCrate != "" && top == ws.rustCrate) || ws.localRoots[top]
	case "javascript", "typescript", "jsx", "tsx":
		return ws.jsPackage != "" && (imp == ws.jsPackage || strings.HasPrefix(imp, ws.jsPackage+"/"))
	case "bash":
		return !strings.HasPrefix(imp, "/") && !strings.HasPrefix(imp, "$")
	}
	return false
}

func classifyFileRole(relPosix string) string {
	clean := strings.Trim(filepath.ToSlash(relPosix), "/")
	low := strings.ToLower(clean)
	base := filepath.Base(clean)
	lowBase := strings.ToLower(base)

	if strings.HasPrefix(low, ".github/workflows/") || lowBase == ".gitlab-ci.yml" {
		return roleCI
	}
	if isTestPath(clean, base) {
		return roleTests
	}
	if strings.HasPrefix(low, "cmd/") && strings.HasSuffix(lowBase, ".go") {
		return roleEntrypoint
	}
	if low == "lib.rs" || low == "src/lib.rs" {
		return roleEntrypoint
	}
	switch lowBase {
	case "main.go", "main.py", "app.py", "server.py", "main.ts", "main.js", "index.ts", "index.js", "main.rs", "cli.go", "cli.py":
		return roleEntrypoint
	}
	if isDocFilename(clean, base) {
		return roleDocs
	}
	if includeNames[base] || strings.HasPrefix(lowBase, ".env") {
		return roleConfig
	}
	switch strings.ToLower(filepath.Ext(base)) {
	case ".json", ".jsonc", ".json5", ".yml", ".yaml", ".toml", ".ini", ".cfg", ".conf", ".config", ".xml", ".properties", ".mk", ".mak", ".cmake":
		return roleConfig
	}
	if strings.Contains(low, "/utils/") || strings.Contains(low, "/util/") || strings.Contains(low, "/helpers/") ||
		strings.Contains(lowBase, "util") || strings.Contains(lowBase, "helper") || strings.Contains(lowBase, "meta") || strings.Contains(lowBase, "common") {
		return roleUtility
	}
	return roleCore
}

func extractNodeSlice(src []byte, fset *token.FileSet, startPos, endPos token.Pos) string {
	start := fset.Position(startPos).Offset
	end := fset.Position(endPos).Offset
	if start < 0 || end < start || end > len(src) {
		return ""
	}
	return collapseWhitespace(string(src[start:end]))
}

func extractGoSymbols(relPosix string, src []byte) ([]string, []Symbol) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPosix, src, 0)
	if err != nil {
		return nil, nil
	}

	var imports []string
	for _, imp := range file.Imports {
		val := strings.Trim(imp.Path.Value, `"`)
		imports = appendUniqueStr(imports, val)
	}

	var symbols []Symbol
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				line := fset.Position(ts.Pos()).Line
				switch t := ts.Type.(type) {
				case *ast.StructType:
					sig := fmt.Sprintf("type %s struct", ts.Name.Name)
					if t.Fields != nil && len(t.Fields.List) > 0 && len(t.Fields.List) <= maxRepoMapStructFields {
						var fieldNames []string
						for _, fld := range t.Fields.List {
							for _, nm := range fld.Names {
								fieldNames = append(fieldNames, nm.Name)
							}
						}
						if len(fieldNames) > 0 {
							sig = fmt.Sprintf("type %s struct { %s }", ts.Name.Name, strings.Join(fieldNames, ", "))
						}
					}
					symbols = append(symbols, Symbol{Kind: "struct", Name: ts.Name.Name, Signature: sig, Line: line})
				case *ast.InterfaceType:
					var methods []string
					if t.Methods != nil {
						for _, m := range t.Methods.List {
							if mSig := extractNodeSlice(src, fset, m.Pos(), m.End()); mSig != "" {
								methods = append(methods, mSig)
							}
						}
					}
					sig := fmt.Sprintf("type %s interface", ts.Name.Name)
					if len(methods) > 0 {
						sig = fmt.Sprintf("type %s interface { %s }", ts.Name.Name, strings.Join(methods, "; "))
					}
					symbols = append(symbols, Symbol{Kind: "interface", Name: ts.Name.Name, Signature: sig, Line: line})
				default:
					typeExpr := extractNodeSlice(src, fset, ts.Type.Pos(), ts.Type.End())
					sig := fmt.Sprintf("type %s %s", ts.Name.Name, typeExpr)
					symbols = append(symbols, Symbol{Kind: "type", Name: ts.Name.Name, Signature: sig, Line: line})
				}
			}
		case *ast.FuncDecl:
			sig := extractNodeSlice(src, fset, d.Pos(), d.Type.End())
			if sig == "" {
				continue
			}
			kind := "func"
			if d.Recv != nil {
				kind = "method"
			}
			symbols = append(symbols, Symbol{
				Kind:      kind,
				Name:      d.Name.Name,
				Signature: sig,
				Line:      fset.Position(d.Pos()).Line,
			})
		}
	}
	return imports, symbols
}

func extractTSJSSymbols(src []byte) ([]string, []Symbol) {
	var imports []string
	var symbols []Symbol
	inBlockComment := false

	for idx, rawLine := range strings.Split(normalizeText(string(src)), "\n") {
		lineNum := idx + 1
		line := strings.TrimSpace(rawLine)
		if inBlockComment {
			if endIdx := strings.Index(line, "*/"); endIdx >= 0 {
				inBlockComment = false
				line = strings.TrimSpace(line[endIdx+2:])
			} else {
				continue
			}
		}
		if strings.HasPrefix(line, "/*") {
			if !strings.Contains(line, "*/") {
				inBlockComment = true
				continue
			}
			endIdx := strings.Index(line, "*/")
			line = strings.TrimSpace(line[endIdx+2:])
		}
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if m := tsImportFromRE.FindStringSubmatch(line); len(m) == 2 {
			imports = appendUniqueStr(imports, m[1])
			continue
		}
		if m := tsImportSideRE.FindStringSubmatch(line); len(m) == 2 {
			imports = appendUniqueStr(imports, m[1])
			continue
		}
		for _, m := range tsRequireRE.FindAllStringSubmatch(line, -1) {
			if len(m) == 2 {
				imports = appendUniqueStr(imports, m[1])
			}
		}
		if m := tsFuncDeclRE.FindStringSubmatch(line); len(m) >= 2 {
			sig := strings.TrimSpace(strings.TrimSuffix(m[0], "{"))
			symbols = append(symbols, Symbol{Kind: "func", Name: m[1], Signature: collapseWhitespace(sig), Line: lineNum})
			continue
		}
		if m := tsArrowExportRE.FindStringSubmatch(line); len(m) >= 2 {
			sig := strings.TrimSpace(strings.TrimSuffix(m[0], "=>"))
			symbols = append(symbols, Symbol{Kind: "func", Name: m[1], Signature: collapseWhitespace(sig + " => ..."), Line: lineNum})
			continue
		}
		if m := tsIfaceDeclRE.FindStringSubmatch(line); len(m) >= 2 {
			sig := strings.TrimSpace(strings.TrimSuffix(m[0], "{"))
			symbols = append(symbols, Symbol{Kind: "interface", Name: m[1], Signature: collapseWhitespace(sig), Line: lineNum})
			continue
		}
		if m := tsClassDeclRE.FindStringSubmatch(line); len(m) >= 2 {
			sig := strings.TrimSpace(strings.TrimSuffix(m[0], "{"))
			symbols = append(symbols, Symbol{Kind: "class", Name: m[1], Signature: collapseWhitespace(sig), Line: lineNum})
			continue
		}
		if m := tsTypeDeclRE.FindStringSubmatch(line); len(m) >= 2 {
			symbols = append(symbols, Symbol{Kind: "type", Name: m[1], Signature: collapseWhitespace(strings.TrimSuffix(line, ";")), Line: lineNum})
			continue
		}
		if m := tsEnumDeclRE.FindStringSubmatch(line); len(m) >= 2 {
			symbols = append(symbols, Symbol{Kind: "enum", Name: m[1], Signature: "enum " + m[1], Line: lineNum})
		}
	}
	return imports, symbols
}

func extractPythonSymbols(src []byte) ([]string, []Symbol) {
	var imports []string
	var symbols []Symbol
	currentClass := ""
	classIndent := -1

	for idx, rawLine := range strings.Split(normalizeText(string(src)), "\n") {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(rawLine) - len(strings.TrimLeft(rawLine, " \t"))
		if currentClass != "" && indent <= classIndent {
			currentClass = ""
			classIndent = -1
		}

		if m := pyFromImportRE.FindStringSubmatch(rawLine); len(m) == 2 {
			imports = appendUniqueStr(imports, m[1])
			continue
		}
		if m := pyImportRE.FindStringSubmatch(rawLine); len(m) == 2 {
			for _, part := range strings.Split(m[1], ",") {
				mod := strings.Fields(strings.TrimSpace(part))
				if len(mod) > 0 {
					imports = appendUniqueStr(imports, mod[0])
				}
			}
			continue
		}
		if m := pyClassRE.FindStringSubmatch(rawLine); len(m) >= 3 {
			currentClass = m[2]
			classIndent = len(m[1])
			sig := "class " + m[2]
			if strings.TrimSpace(m[3]) != "" {
				sig += "(" + collapseWhitespace(m[3]) + ")"
			}
			symbols = append(symbols, Symbol{Kind: "class", Name: m[2], Signature: sig, Line: lineNum})
			continue
		}
		if m := pyDefRE.FindStringSubmatch(rawLine); len(m) >= 5 {
			prefix := strings.TrimSpace(m[2])
			if prefix != "" {
				prefix += " "
			}
			name := m[3]
			kind := "func"
			if currentClass != "" && len(m[1]) > classIndent {
				kind = "method"
				name = currentClass + "." + name
			}
			sig := fmt.Sprintf("%sdef %s(%s)", prefix, name, collapseWhitespace(m[4]))
			if strings.TrimSpace(m[5]) != "" {
				sig += " -> " + collapseWhitespace(m[5])
			}
			symbols = append(symbols, Symbol{Kind: kind, Name: name, Signature: sig, Line: lineNum})
		}
	}
	return imports, symbols
}

func extractRustSymbols(src []byte) ([]string, []Symbol) {
	var imports []string
	var symbols []Symbol
	for idx, rawLine := range strings.Split(normalizeText(string(src)), "\n") {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if m := rustUseRE.FindStringSubmatch(trimmed); len(m) == 2 {
			imports = appendUniqueStr(imports, strings.TrimSpace(m[1]))
			continue
		}
		if m := rustModRE.FindStringSubmatch(trimmed); len(m) == 2 {
			imports = appendUniqueStr(imports, "mod:"+m[1])
			continue
		}
		if m := rustFnRE.FindStringSubmatch(trimmed); len(m) == 2 {
			sig := collapseWhitespace(strings.TrimSuffix(strings.TrimSuffix(m[0], "{"), ";"))
			symbols = append(symbols, Symbol{Kind: "func", Name: m[1], Signature: sig, Line: lineNum})
			continue
		}
		if m := rustTypeRE.FindStringSubmatch(trimmed); len(m) == 3 {
			sig := collapseWhitespace(strings.TrimSuffix(strings.TrimSuffix(m[0], "{"), ";"))
			symbols = append(symbols, Symbol{Kind: m[1], Name: m[2], Signature: sig, Line: lineNum})
			continue
		}
		if m := rustImplRE.FindStringSubmatch(trimmed); len(m) == 2 {
			target := collapseWhitespace(strings.TrimSpace(m[1]))
			symbols = append(symbols, Symbol{Kind: "impl", Name: target, Signature: "impl " + target, Line: lineNum})
		}
	}
	return imports, symbols
}

func extractShellSymbols(src []byte) ([]string, []Symbol) {
	var imports []string
	var symbols []Symbol
	for idx, rawLine := range strings.Split(normalizeText(string(src)), "\n") {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if m := shellSrcRE.FindStringSubmatch(trimmed); len(m) == 2 {
			imports = appendUniqueStr(imports, m[1])
			continue
		}
		if m := shellFnKwRE.FindStringSubmatch(trimmed); len(m) == 2 {
			symbols = append(symbols, Symbol{Kind: "func", Name: m[1], Signature: "function " + m[1] + "()", Line: lineNum})
			continue
		}
		if m := shellFnParRE.FindStringSubmatch(trimmed); len(m) == 2 {
			symbols = append(symbols, Symbol{Kind: "func", Name: m[1], Signature: m[1] + "()", Line: lineNum})
		}
	}
	return imports, symbols
}

// ExtractFileSymbols extracts imports, symbols, and role metadata from source bytes.
func ExtractFileSymbols(root, relPosix string, src []byte) FileSymbols {
	lang := langFor(relPosix)
	ws := detectWorkspaceInfo(root)
	return extractFileSymbolsWithWorkspace(relPosix, lang, src, ws)
}

func extractFileSymbolsWithWorkspace(relPosix, lang string, src []byte, ws workspaceInfo) FileSymbols {
	var imports []string
	var symbols []Symbol

	switch lang {
	case "go":
		imports, symbols = extractGoSymbols(relPosix, src)
	case "javascript", "typescript", "jsx", "tsx":
		imports, symbols = extractTSJSSymbols(src)
	case "python":
		imports, symbols = extractPythonSymbols(src)
	case "rust":
		imports, symbols = extractRustSymbols(src)
	case "bash":
		imports, symbols = extractShellSymbols(src)
	}

	var internalDeps, externalDeps []string
	for _, imp := range imports {
		if classifyImport(lang, imp, ws) {
			internalDeps = appendUniqueStr(internalDeps, imp)
		} else {
			externalDeps = appendUniqueStr(externalDeps, imp)
		}
	}
	sort.Strings(internalDeps)
	sort.Strings(externalDeps)

	return FileSymbols{
		Path:         relPosix,
		Language:     lang,
		Role:         classifyFileRole(relPosix),
		Imports:      imports,
		InternalDeps: internalDeps,
		ExternalDeps: externalDeps,
		Symbols:      symbols,
	}
}

func buildRepoMapEntries(root string, valid []validFile) []FileSymbols {
	ws := detectWorkspaceInfo(root)
	entries := make([]FileSymbols, 0, len(valid))
	for _, vf := range valid {
		rel := relativeSlashPath(root, vf.Path)
		entries = append(entries, extractFileSymbolsWithWorkspace(rel, langFor(vf.Path), vf.Content, ws))
	}
	return entries
}

func writeRepoMapSection(out *bytes.Buffer, root string, entries []FileSymbols, skipped []sizedPath, summaries []sizedPath) {
	out.WriteString("## Repo Map\n\n")
	for _, fs := range entries {
		fmt.Fprintf(out, "- `%s` [%s]\n", fs.Path, fs.Role)
		if len(fs.InternalDeps) > 0 {
			fmt.Fprintf(out, "  - internal: `%s`\n", strings.Join(fs.InternalDeps, "`, `"))
		}
		if len(fs.ExternalDeps) > 0 {
			fmt.Fprintf(out, "  - external: `%s`\n", strings.Join(fs.ExternalDeps, "`, `"))
		}
		for _, sym := range fs.Symbols {
			fmt.Fprintf(out, "  - `%s`\n", sym.Signature)
		}
	}
	for _, sp := range skipped {
		fmt.Fprintf(out, "- `%s` [omitted, %s]\n", relativeSlashPath(root, sp.Path), humanSize(float64(sp.Size)))
	}
	for _, sm := range summaries {
		fmt.Fprintf(out, "- `%s/` [dir omitted, %s]\n", relativeSlashPath(root, sm.Path), humanSize(float64(sm.Size)))
	}
}

func renderRepoMapExport(in exportRenderInput) ([]byte, int64) {
	entries := buildRepoMapEntries(in.root, in.valid)
	var totalBytes int64
	for _, vf := range in.valid {
		totalBytes += int64(len(vf.Content))
	}

	var out bytes.Buffer
	fmt.Fprintf(&out, "# Project Repo Map — %s\n\n", filepath.Base(in.root))
	fmt.Fprintf(&out, "**Root:** `%s`\n\n", in.root)
	fmt.Fprintf(&out, "**Files:** %d\n\n", in.totalFiles)
	out.WriteString("---\n\n")
	if len(in.trees) > 0 {
		writeEmbeddedTrees(&out, in.trees)
	}
	writeRepoMapSection(&out, in.root, entries, in.skipped, in.summaries)
	return out.Bytes(), totalBytes
}

func renderTieredExport(in exportRenderInput) ([]byte, int64) {
	entries := buildRepoMapEntries(in.root, in.valid)
	fullRendered, totalBytes := renderExportMarkdown(in)

	var out bytes.Buffer
	out.Grow(len(fullRendered) + len(entries)*128)
	fmt.Fprintf(&out, "# Project Export (Tiered) — %s\n\n", filepath.Base(in.root))
	fmt.Fprintf(&out, "**Root:** `%s`\n\n", in.root)
	fmt.Fprintf(&out, "**Files:** %d\n\n", in.totalFiles)
	out.WriteString("---\n\n")
	if len(in.trees) > 0 {
		writeEmbeddedTrees(&out, in.trees)
	}
	writeRepoMapSection(&out, in.root, entries, in.skipped, in.summaries)
	out.WriteString("\n---\n\n")

	if idx := bytes.Index(fullRendered, []byte("## Contents\n")); idx >= 0 {
		out.Write(fullRendered[idx:])
	} else {
		out.Write(fullRendered)
	}
	return out.Bytes(), totalBytes
}
