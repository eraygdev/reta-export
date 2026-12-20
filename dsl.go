package retaexport

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	// RetaExportFileName is the profile DSL filename.
	RetaExportFileName = ".retaexport"

	newProfileDirective   = "##NEW"
	newTreeDirective      = "##NEWTREE"
	onlyRuleDirective     = "##ONLY"
	includeRuleDirective  = "##INCLUDE"
	detailedRuleDirective = "##DETAILED"
	hiddenRuleDirective   = "##HIDDEN"
	treeRefDirective      = "##TREE"
	clipboardSuffix       = "-c"

	formatFull    = "full"
	formatRepoMap = "repomap"
	formatTiered  = "tiered"

	presetDefault = "default"
	presetCode    = "code"
	presetDocs    = "docs"
	presetTest    = "test"
	presetTests   = "tests"
	presetRepoMap = "repomap"

	flagAll   = "ALL"
	flagCode  = "CODE"
	flagDocs  = "DOCS"
	flagTests = "TESTS"

	blockKindDefault = "default"
	blockKindNew     = "new"
	blockKindTree    = "tree"
	blockKindLegacy  = "legacy"

	ruleSectionNone     = ""
	ruleSectionOnly     = "only"
	ruleSectionInclude  = "include"
	ruleSectionDetailed = "detailed"
	ruleSectionHidden   = "hidden"
	ruleSectionTreeRoot = "tree_root"

	severityError = "error"
	severityWarn  = "warn"
)

var reservedProfileNames = map[string]bool{
	"c":             true,
	"code":          true,
	"clean":         true,
	"clean-exports": true,
	"map":           true,
	"repomap":       true,
}

var reservedNewBlockNames = map[string]bool{
	"c":             true,
	"code":          true,
	"docs":          true,
	"doc":           true,
	"test":          true,
	"tests":         true,
	"clean":         true,
	"clean-exports": true,
	"map":           true,
	"repomap":       true,
	"default":       true,
}

// IsReservedProfileName reports whether name is reserved by built-in commands.
func IsReservedProfileName(name string) bool {
	return reservedProfileNames[strings.ToLower(strings.TrimSpace(name))]
}

func isReservedNewBlockName(name string) bool {
	return reservedNewBlockNames[strings.ToLower(strings.TrimSpace(name))]
}

// DSLIssue describes a line-numbered .retaexport validation issue.
type DSLIssue struct {
	Line     int
	Severity string
	Message  string
}

func (i DSLIssue) String() string {
	if i.Line > 0 {
		return fmt.Sprintf("line %d [%s]: %s", i.Line, i.Severity, i.Message)
	}
	return fmt.Sprintf("[%s]: %s", i.Severity, i.Message)
}

// DSLRule represents a visibility rule inside a .retaexport profile.
type DSLRule struct {
	Raw      string
	Pattern  string
	Negated  bool
	Anchored bool
	Flags    []string
	Line     int
}

// TreeRef links a ##TREE <name> embed directive inside a block.
type TreeRef struct {
	Name string
	Line int
}

// RetaExportProfile stores parsed rules for a single block.
type RetaExportProfile struct {
	Name        string
	Kind        string
	DefinedLine int
	Extends     []string
	ExtendsLine int
	Format      string
	FormatLine  int
	Description string
	Trees       []TreeRef
	TreeTargets []DSLRule
	Only        []DSLRule
	Include     []DSLRule
	Detailed    []DSLRule
	Hidden      []DSLRule
}

// RetaExportConfig holds all parsed profiles from .retaexport.
type RetaExportConfig struct {
	Profiles map[string]*RetaExportProfile
	Order    []string
}

type compiledDSLRule struct {
	dirOnly  bool
	base     string
	hasSlash bool
	negated  bool
	pattern  string
	re       *regexp.Regexp
}

// ResolvedProfile contains compiled rules after flag/inheritance expansion.
type ResolvedProfile struct {
	Name            string
	Kind            string
	Format          string
	PresetMode      string
	Trees           []TreeRef
	TreeTargets     []compiledDSLRule
	Only            []compiledDSLRule
	Include         []compiledDSLRule
	Detailed        []compiledDSLRule
	Hidden          []compiledDSLRule
	IncludePatterns []string
}

func builtinPresetNames() []string {
	return []string{presetDefault, presetCode, presetDocs, presetTest, presetTests, presetRepoMap}
}

func isBuiltinPreset(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case presetDefault, presetCode, presetDocs, presetTest, presetTests, presetRepoMap:
		return true
	}
	return false
}

func builtinPresetProfile(name string) (*RetaExportProfile, bool) {
	low := strings.ToLower(strings.TrimSpace(name))
	switch low {
	case presetDefault:
		return &RetaExportProfile{Name: presetDefault, Kind: blockKindDefault, Format: formatFull}, true
	case presetCode:
		return &RetaExportProfile{Name: presetCode, Kind: blockKindDefault, Format: formatFull}, true
	case presetDocs:
		return &RetaExportProfile{Name: presetDocs, Kind: blockKindDefault, Format: formatFull}, true
	case presetTest, presetTests:
		return &RetaExportProfile{Name: low, Kind: blockKindDefault, Format: formatFull}, true
	case presetRepoMap:
		return &RetaExportProfile{Name: presetRepoMap, Kind: blockKindDefault, Format: formatRepoMap}, true
	}
	return nil, false
}

func isValidProfileName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func isValidExportFormat(format string) bool {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case formatFull, formatRepoMap, formatTiered:
		return true
	}
	return false
}

func validateDSLGlob(pattern string) error {
	if pattern == "" {
		return fmt.Errorf("empty pattern")
	}
	for i := 0; i < len(pattern); i++ {
		if pattern[i] != '[' {
			continue
		}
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
			return fmt.Errorf("unclosed character class in %q", pattern)
		}
		i = j
	}
	return nil
}

func compileDSLGlob(pattern string) (*regexp.Regexp, error) {
	if err := validateDSLGlob(pattern); err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		if pattern[i] == '*' {
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				if i+2 < len(pattern) && pattern[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
					continue
				}
				b.WriteString(".*")
				i++
				continue
			}
			b.WriteString("[^/]*")
			continue
		}
		switch pattern[i] {
		case '?':
			b.WriteString("[^/]")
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
			stuff := strings.ReplaceAll(pattern[i+1:j], `\`, `\\`)
			if strings.HasPrefix(stuff, "!") {
				stuff = "^" + stuff[1:]
			}
			b.WriteByte('[')
			b.WriteString(stuff)
			b.WriteByte(']')
			i = j
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

func compileDSLRules(rules []DSLRule) ([]compiledDSLRule, []DSLIssue) {
	compiled := make([]compiledDSLRule, 0, len(rules))
	var issues []DSLIssue
	for _, r := range rules {
		if strings.HasSuffix(r.Pattern, "/") {
			base := strings.TrimRight(r.Pattern, "/")
			var re *regexp.Regexp
			if strings.ContainsAny(base, "*?[") {
				var err error
				re, err = compileDSLGlob(base)
				if err != nil {
					issues = append(issues, DSLIssue{
						Line:     r.Line,
						Severity: severityError,
						Message:  err.Error(),
					})
					continue
				}
			}
			compiled = append(compiled, compiledDSLRule{
				dirOnly:  true,
				base:     base,
				hasSlash: r.Anchored || strings.Contains(base, "/"),
				negated:  r.Negated,
				pattern:  r.Pattern,
				re:       re,
			})
			continue
		}
		re, err := compileDSLGlob(r.Pattern)
		if err != nil {
			issues = append(issues, DSLIssue{
				Line:     r.Line,
				Severity: severityError,
				Message:  err.Error(),
			})
			continue
		}
		compiled = append(compiled, compiledDSLRule{
			hasSlash: r.Anchored || strings.Contains(r.Pattern, "/"),
			negated:  r.Negated,
			pattern:  r.Pattern,
			re:       re,
		})
	}
	return compiled, issues
}

func hasUnscopedFileGlob(rules []compiledDSLRule) bool {
	for _, rule := range rules {
		if !rule.negated && !rule.dirOnly && (!rule.hasSlash || strings.Contains(rule.pattern, "**")) {
			return true
		}
	}
	return false
}

func matchDirPath(dirPath string, rule compiledDSLRule) bool {
	if rule.re != nil {
		if rule.hasSlash {
			if rule.re.MatchString(dirPath) {
				return true
			}
			for idx := strings.IndexByte(dirPath, '/'); idx >= 0; {
				if rule.re.MatchString(dirPath[:idx]) {
					return true
				}
				next := strings.IndexByte(dirPath[idx+1:], '/')
				if next < 0 {
					break
				}
				idx += 1 + next
			}
			return false
		}
		for _, seg := range strings.Split(dirPath, "/") {
			if rule.re.MatchString(seg) {
				return true
			}
		}
		return false
	}
	if rule.hasSlash {
		return dirPath == rule.base || strings.HasPrefix(dirPath, rule.base+"/")
	}
	for _, seg := range strings.Split(dirPath, "/") {
		if seg == rule.base {
			return true
		}
	}
	return false
}

func dslRuleMatches(relClean, baseName string, isDir bool, rule compiledDSLRule) bool {
	if rule.dirOnly {
		if isDir {
			return matchDirPath(relClean, rule)
		}
		slashIdx := strings.LastIndexByte(relClean, '/')
		if slashIdx < 0 {
			return false
		}
		return matchDirPath(relClean[:slashIdx], rule)
	}
	if rule.re == nil {
		return false
	}
	if rule.re.MatchString(relClean) {
		return true
	}
	return !rule.hasSlash && rule.re.MatchString(baseName)
}

func negatedRuleCanMatchChild(clean string, rule compiledDSLRule) bool {
	if !rule.negated {
		return false
	}
	trimmed := strings.TrimLeft(rule.pattern, "/")
	if len(trimmed) > len(clean) && trimmed[len(clean)] == '/' && strings.HasPrefix(trimmed, clean) {
		return true
	}
	if !rule.hasSlash || strings.HasPrefix(trimmed, "**/") {
		return true
	}
	if starIdx := strings.IndexAny(trimmed, "*?["); starIdx >= 0 && starIdx <= len(clean) {
		return true
	}
	return false
}

func matchesDSLDirDecision(relPosix string, rules []compiledDSLRule) (matched, checkChildren bool) {
	if len(rules) == 0 {
		return false, false
	}
	relClean := strings.TrimRight(relPosix, "/")
	baseName := filepath.Base(filepath.FromSlash(relClean))
	lastMatchIdx := -1
	for idx, rule := range rules {
		if dslRuleMatches(relClean, baseName, true, rule) {
			matched = !rule.negated
			lastMatchIdx = idx
		}
	}
	if !matched {
		return false, false
	}
	for idx := lastMatchIdx + 1; idx < len(rules); idx++ {
		if negatedRuleCanMatchChild(relClean, rules[idx]) {
			return true, true
		}
	}
	return true, false
}

func matchesDSLPatterns(relPosix string, isDir bool, rules []compiledDSLRule) bool {
	if len(rules) == 0 {
		return false
	}
	relClean := strings.TrimRight(relPosix, "/")
	baseName := filepath.Base(filepath.FromSlash(relClean))
	matched := false
	for _, rule := range rules {
		if dslRuleMatches(relClean, baseName, isDir, rule) {
			matched = !rule.negated
		}
	}
	return matched
}

func matchesDSLForceIncludeFile(relPosix string, rules []compiledDSLRule) bool {
	if len(rules) == 0 {
		return false
	}
	relClean := strings.TrimRight(relPosix, "/")
	baseName := filepath.Base(filepath.FromSlash(relClean))
	slashIdx := strings.LastIndexByte(relClean, '/')
	dirPart := ""
	if slashIdx >= 0 {
		dirPart = relClean[:slashIdx]
	}

	matched := false
	for _, rule := range rules {
		if !rule.dirOnly {
			if dslRuleMatches(relClean, baseName, false, rule) {
				matched = !rule.negated
			}
			continue
		}
		if dirPart != "" && matchDirPath(dirPart, rule) {
			matched = !rule.negated
		}
	}
	return matched
}

func hasDSLIncludeSubpath(relPosix string, rules []compiledDSLRule) bool {
	if len(rules) == 0 {
		return false
	}
	clean := strings.TrimRight(relPosix, "/")
	cleanSegs := strings.Split(clean, "/")
	for _, rule := range rules {
		if rule.negated {
			continue
		}
		trimmed := strings.TrimLeft(rule.pattern, "/")
		if strings.HasPrefix(trimmed, "**/") {
			return true
		}
		if dsIdx := strings.Index(trimmed, "**"); dsIdx > 0 {
			prefix := strings.TrimRight(trimmed[:dsIdx], "/")
			if prefix == "" || clean == prefix || strings.HasPrefix(clean, prefix+"/") || strings.HasPrefix(prefix, clean+"/") {
				return true
			}
		}
		if len(trimmed) > len(clean) && trimmed[len(clean)] == '/' && strings.HasPrefix(trimmed, clean) {
			return true
		}
		if strings.ContainsAny(trimmed, "*?[") && !strings.Contains(trimmed, "**") {
			trimmedSegs := strings.Split(strings.TrimRight(trimmed, "/"), "/")
			if len(trimmedSegs) > len(cleanSegs) {
				prefixPat := strings.Join(trimmedSegs[:len(cleanSegs)], "/")
				if re, err := compileDSLGlob(prefixPat); err == nil && re.MatchString(clean) {
					return true
				}
			}
		}
	}
	return false
}

func stripInlinePathComment(line string) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "#") {
		return ""
	}
	for i := 1; i < len(trimmed); i++ {
		if trimmed[i] == '#' && (trimmed[i-1] == ' ' || trimmed[i-1] == '\t') {
			return strings.TrimSpace(trimmed[:i])
		}
	}
	return trimmed
}

func parseDirectiveAssignment(line string) (key, val string, ok bool) {
	eqIdx := strings.IndexByte(line, '=')
	if eqIdx < 0 {
		return "", "", false
	}
	before := strings.TrimSpace(line[:eqIdx])
	if before == "" || strings.ContainsAny(before, " \t") {
		return "", "", false
	}
	key = strings.ToLower(before)
	rawVal := strings.TrimSpace(line[eqIdx+1:])
	if key != "description" {
		rawVal = stripInlinePathComment(rawVal)
	}
	return key, rawVal, true
}

func parseDSLRuleToken(rawArg string, flags []string, lineNum int) (DSLRule, *DSLIssue) {
	trimmed := stripInlinePathComment(rawArg)
	if trimmed == "" {
		return DSLRule{}, &DSLIssue{
			Line:     lineNum,
			Severity: severityError,
			Message:  "missing pattern",
		}
	}
	negated := strings.HasPrefix(trimmed, "!")
	if negated {
		trimmed = strings.TrimSpace(trimmed[1:])
	}
	anchored := strings.HasPrefix(trimmed, "/")
	trimmed = strings.TrimLeft(trimmed, "/")
	if trimmed == "" {
		return DSLRule{}, &DSLIssue{
			Line:     lineNum,
			Severity: severityError,
			Message:  "empty pattern after negation",
		}
	}
	if err := validateDSLGlob(trimmed); err != nil {
		return DSLRule{}, &DSLIssue{
			Line:     lineNum,
			Severity: severityError,
			Message:  err.Error(),
		}
	}
	return DSLRule{
		Raw:      rawArg,
		Pattern:  trimmed,
		Negated:  negated,
		Anchored: anchored,
		Flags:    flags,
		Line:     lineNum,
	}, nil
}

func matchHashDirective(line, kw string) (rest string, ok bool) {
	if len(line) < len(kw) || !strings.EqualFold(line[:len(kw)], kw) {
		return "", false
	}
	if len(line) == len(kw) {
		return "", true
	}
	next := line[len(kw)]
	if next != ' ' && next != '\t' {
		return "", false
	}
	return strings.TrimSpace(line[len(kw):]), true
}

func parseRuleFlags(raw string, lineNum int) ([]string, *DSLIssue) {
	cleaned := stripInlinePathComment(raw)
	if cleaned == "" {
		return []string{flagAll}, nil
	}
	tokens := strings.Fields(strings.ReplaceAll(cleaned, ",", " "))
	seen := make(map[string]bool, len(tokens))
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		up := strings.ToUpper(strings.TrimSpace(tok))
		switch up {
		case "DOC":
			up = flagDocs
		case "TEST":
			up = flagTests
		}
		switch up {
		case flagAll, flagCode, flagDocs, flagTests:
			if !seen[up] {
				seen[up] = true
				out = append(out, up)
			}
		default:
			return nil, &DSLIssue{
				Line:     lineNum,
				Severity: severityError,
				Message:  fmt.Sprintf("unknown rule flag %q (expected ALL, CODE, DOCS, TESTS)", tok),
			}
		}
	}
	if len(out) == 0 {
		return []string{flagAll}, nil
	}
	return out, nil
}

func parseBlockHeader(line string) (rawName, kind string, isHeader bool, errMsg string) {
	if strings.HasPrefix(line, "[") {
		if !strings.HasSuffix(line, "]") {
			return "", "", true, "unclosed profile header"
		}
		return strings.TrimSpace(line[1 : len(line)-1]), blockKindLegacy, true, ""
	}
	if rest, ok := matchHashDirective(line, newTreeDirective); ok {
		name := stripInlinePathComment(rest)
		if name == "" {
			return "", "", true, "missing name after ##NEWTREE"
		}
		if strings.ContainsAny(name, " \t") {
			return "", "", true, fmt.Sprintf("invalid tree name %q", name)
		}
		return name, blockKindTree, true, ""
	}
	if rest, ok := matchHashDirective(line, newProfileDirective); ok {
		name := stripInlinePathComment(rest)
		if name == "" {
			return "", "", true, "missing profile name after ##NEW"
		}
		if strings.ContainsAny(name, " \t") {
			return "", "", true, fmt.Sprintf("invalid profile name %q", name)
		}
		return name, blockKindNew, true, ""
	}
	return "", "", false, ""
}

func ensureDefaultBlock(cfg *RetaExportConfig, lineNum int) *RetaExportProfile {
	if prof, ok := cfg.Profiles[presetDefault]; ok {
		return prof
	}
	prof := &RetaExportProfile{Name: presetDefault, Kind: blockKindDefault, DefinedLine: lineNum}
	cfg.Profiles[presetDefault] = prof
	cfg.Order = append(cfg.Order, presetDefault)
	return prof
}

// ParseRetaExport parses and validates a .retaexport DSL file.
func ParseRetaExport(raw string) (*RetaExportConfig, []DSLIssue) {
	cfg := &RetaExportConfig{
		Profiles: make(map[string]*RetaExportProfile),
	}
	var issues []DSLIssue
	var current *RetaExportProfile
	activeRule := ruleSectionNone
	activeFlags := []string{flagAll}

	for idx, rawLine := range strings.Split(normalizeText(raw), "\n") {
		lineNum := idx + 1
		line := strings.TrimSpace(rawLine)

		if rawName, kind, isHeader, errMsg := parseBlockHeader(line); isHeader {
			if errMsg != "" {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: errMsg})
				continue
			}
			name := strings.ToLower(rawName)
			if !isValidProfileName(name) {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("invalid profile name %q", name)})
				continue
			}
			if kind == blockKindLegacy {
				if IsReservedProfileName(name) {
					issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("profile name %q is reserved and cannot be used in %s", name, RetaExportFileName)})
					continue
				}
			} else if isReservedNewBlockName(name) {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("profile name %q is reserved and cannot be used in %s", name, RetaExportFileName)})
				continue
			}
			if strings.HasSuffix(name, clipboardSuffix) {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("profile name %q cannot end with '%s' (reserved for clipboard suffix)", name, clipboardSuffix)})
				continue
			}
			if existing, ok := cfg.Profiles[name]; ok {
				if existing.Kind != kind {
					issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("block name [%s] conflicts with earlier definition on line %d", name, existing.DefinedLine)})
					continue
				}
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityWarn, Message: fmt.Sprintf("duplicate profile section [%s] (first defined on line %d)", name, existing.DefinedLine)})
				current = existing
				activeRule = ruleSectionNone
				if kind == blockKindTree {
					activeRule = ruleSectionTreeRoot
				}
				activeFlags = []string{flagAll}
				continue
			}
			prof := &RetaExportProfile{Name: name, Kind: kind, DefinedLine: lineNum}
			cfg.Profiles[name] = prof
			cfg.Order = append(cfg.Order, name)
			current = prof
			activeRule = ruleSectionNone
			if kind == blockKindTree {
				activeRule = ruleSectionTreeRoot
			}
			activeFlags = []string{flagAll}
			continue
		}

		if rest, ok := matchHashDirective(line, onlyRuleDirective); ok {
			if current == nil {
				current = ensureDefaultBlock(cfg, lineNum)
			}
			flags, flagErr := parseRuleFlags(rest, lineNum)
			if flagErr != nil {
				issues = append(issues, *flagErr)
				continue
			}
			activeRule = ruleSectionOnly
			activeFlags = flags
			continue
		}
		if rest, ok := matchHashDirective(line, includeRuleDirective); ok {
			if current == nil {
				current = ensureDefaultBlock(cfg, lineNum)
			}
			flags, flagErr := parseRuleFlags(rest, lineNum)
			if flagErr != nil {
				issues = append(issues, *flagErr)
				continue
			}
			activeRule = ruleSectionInclude
			activeFlags = flags
			continue
		}
		if rest, ok := matchHashDirective(line, detailedRuleDirective); ok {
			if current == nil {
				current = ensureDefaultBlock(cfg, lineNum)
			}
			flags, flagErr := parseRuleFlags(rest, lineNum)
			if flagErr != nil {
				issues = append(issues, *flagErr)
				continue
			}
			activeRule = ruleSectionDetailed
			activeFlags = flags
			continue
		}
		if rest, ok := matchHashDirective(line, hiddenRuleDirective); ok {
			if current == nil {
				current = ensureDefaultBlock(cfg, lineNum)
			}
			flags, flagErr := parseRuleFlags(rest, lineNum)
			if flagErr != nil {
				issues = append(issues, *flagErr)
				continue
			}
			activeRule = ruleSectionHidden
			activeFlags = flags
			continue
		}
		if rest, ok := matchHashDirective(line, treeRefDirective); ok {
			if current == nil {
				current = ensureDefaultBlock(cfg, lineNum)
			}
			if current.Kind == blockKindTree {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: "cannot embed ##TREE inside ##NEWTREE"})
				continue
			}
			treeName := strings.ToLower(stripInlinePathComment(rest))
			if treeName == "" || strings.ContainsAny(treeName, " \t") {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: "invalid tree name after ##TREE"})
				continue
			}
			current.Trees = append(current.Trees, TreeRef{Name: treeName, Line: lineNum})
			activeRule = ruleSectionNone
			continue
		}

		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}

		if current == nil {
			fields := strings.Fields(line)
			if len(fields) > 0 {
				up := strings.ToUpper(fields[0])
				if up == "INCLUDE" || up == "DETAILED" || up == "HIDDEN" || strings.Contains(line, "=") {
					issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: "directive outside any [profile] section"})
					continue
				}
			}
			issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: "path outside rule section (add ##INCLUDE, ##DETAILED, or ##HIDDEN above)"})
			continue
		}

		if key, val, ok := parseDirectiveAssignment(line); ok {
			if activeRule == ruleSectionNone || key == "extends" || key == "format" || key == "description" {
				switch key {
				case "extends":
					if val == "" {
						issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: "extends requires at least one profile name"})
						continue
					}
					current.ExtendsLine = lineNum
					for _, part := range strings.Split(val, ",") {
						parent := strings.ToLower(strings.TrimSpace(part))
						if parent == "" {
							issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: "empty profile name in extends"})
							continue
						}
						current.Extends = append(current.Extends, parent)
					}
				case "format":
					lowFmt := strings.ToLower(val)
					if !isValidExportFormat(lowFmt) {
						issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("invalid format %q (expected full, repomap, or tiered)", val)})
						continue
					}
					current.Format = lowFmt
					current.FormatLine = lineNum
				case "description":
					current.Description = strings.Trim(val, `"'`)
				default:
					issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("unknown directive %q", key)})
				}
				continue
			}
		}

		if activeRule != ruleSectionNone {
			rule, issue := parseDSLRuleToken(line, activeFlags, lineNum)
			if issue != nil {
				issues = append(issues, *issue)
				continue
			}
			switch activeRule {
			case ruleSectionTreeRoot:
				current.TreeTargets = append(current.TreeTargets, rule)
			case ruleSectionOnly:
				current.Only = append(current.Only, rule)
			case ruleSectionInclude:
				current.Include = append(current.Include, rule)
			case ruleSectionDetailed:
				current.Detailed = append(current.Detailed, rule)
			case ruleSectionHidden:
				current.Hidden = append(current.Hidden, rule)
			}
			continue
		}

		fields := strings.Fields(line)
		directive := strings.ToUpper(fields[0])
		arg := strings.TrimSpace(line[len(fields[0]):])
		switch directive {
		case "INCLUDE", "DETAILED", "HIDDEN":
			rule, issue := parseDSLRuleToken(arg, []string{flagAll}, lineNum)
			if issue != nil {
				issues = append(issues, *issue)
				continue
			}
			switch directive {
			case "INCLUDE":
				current.Include = append(current.Include, rule)
			case "DETAILED":
				current.Detailed = append(current.Detailed, rule)
			case "HIDDEN":
				current.Hidden = append(current.Hidden, rule)
			}
		default:
			issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("unknown directive %q", fields[0])})
		}
	}

	return cfg, issues
}

func loadRetaExport(root string) (*RetaExportConfig, []DSLIssue, bool, error) {
	dslPath := filepath.Join(root, RetaExportFileName)
	raw, err := os.ReadFile(dslPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, false, nil
		}
		return nil, nil, false, fmt.Errorf("reading %s: %w", dslPath, err)
	}
	cfg, issues := ParseRetaExport(string(raw))
	return cfg, issues, true, nil
}

func filterDSLErrors(issues []DSLIssue) []DSLIssue {
	var errs []DSLIssue
	for _, issue := range issues {
		if issue.Severity == severityError {
			errs = append(errs, issue)
		}
	}
	return errs
}

func formatDSLIssues(issues []DSLIssue) string {
	lines := make([]string, 0, len(issues))
	for _, issue := range issues {
		lines = append(lines, issue.String())
	}
	return strings.Join(lines, "; ")
}

func ruleMatchesMode(flags []string, activeMode string) bool {
	if len(flags) == 0 {
		return true
	}
	target := strings.ToUpper(strings.TrimSpace(activeMode))
	if target == "" {
		target = flagAll
	}
	for _, f := range flags {
		if f == flagAll || f == target {
			return true
		}
	}
	return false
}

func activeModeForPreset(presetMode, profileName string, isCodeOnly bool) string {
	if isCodeOnly || presetMode == presetCode || profileName == presetCode {
		return flagCode
	}
	if presetMode == presetDocs || profileName == presetDocs {
		return flagDocs
	}
	if presetMode == presetTest || profileName == presetTest || profileName == presetTests {
		return flagTests
	}
	return flagAll
}

type profileResolver struct {
	cfg     *RetaExportConfig
	state   map[string]int
	issues  []DSLIssue
	chain   []*RetaExportProfile
	seenKey map[string]bool
}

func (r *profileResolver) visit(name string, fromLine int, allowBuiltinSelf bool) bool {
	key := name
	if allowBuiltinSelf {
		key = "builtin:" + name
	}
	if r.state[key] == 2 {
		return true
	}
	if r.state[key] == 1 {
		r.issues = append(r.issues, DSLIssue{
			Line:     fromLine,
			Severity: severityError,
			Message:  fmt.Sprintf("cyclic profile inheritance involving [%s]", name),
		})
		return false
	}

	var prof *RetaExportProfile
	if !allowBuiltinSelf && r.cfg != nil {
		prof = r.cfg.Profiles[name]
	}
	if prof == nil {
		builtin, ok := builtinPresetProfile(name)
		if !ok {
			r.issues = append(r.issues, DSLIssue{
				Line:     fromLine,
				Severity: severityError,
				Message:  fmt.Sprintf("unknown profile [%s]", name),
			})
			return false
		}
		if r.cfg != nil {
			if globalDef := r.cfg.Profiles[presetDefault]; globalDef != nil && name != presetDefault {
				r.visit(presetDefault, 0, false)
			}
		}
		prof = builtin
	}

	r.state[key] = 1
	if (prof.Kind == blockKindNew || prof.Kind == blockKindTree) && len(prof.Extends) == 0 && r.cfg != nil {
		if globalDef := r.cfg.Profiles[presetDefault]; globalDef != nil {
			r.visit(presetDefault, 0, false)
		}
	}
	for _, parent := range prof.Extends {
		extendBuiltinSelf := parent == name && isBuiltinPreset(name) && !allowBuiltinSelf
		if !r.visit(parent, prof.ExtendsLine, extendBuiltinSelf) {
			r.state[key] = 2
			return false
		}
	}
	r.state[key] = 2
	if !r.seenKey[key] {
		r.seenKey[key] = true
		r.chain = append(r.chain, prof)
	}
	return true
}

// ResolveProfile resolves inheritance and compiles rules for a target profile.
func ResolveProfile(cfg *RetaExportConfig, profileName string) (ResolvedProfile, []DSLIssue) {
	return ResolveProfileForMode(cfg, profileName, "")
}

// ResolveProfileForMode resolves rules filtered by active export mode flags.
func ResolveProfileForMode(cfg *RetaExportConfig, profileName, activeMode string) (ResolvedProfile, []DSLIssue) {
	target := strings.ToLower(strings.TrimSpace(profileName))
	if target == "" {
		target = presetDefault
	}

	resolver := &profileResolver{
		cfg:     cfg,
		state:   make(map[string]int),
		seenKey: make(map[string]bool),
	}
	if !resolver.visit(target, 0, false) {
		return ResolvedProfile{}, resolver.issues
	}

	var onlyRules, incRules, detRules, hidRules, treeTargetRules []DSLRule
	var trees []TreeRef
	var incPatterns []string
	var targetProf *RetaExportProfile
	resolvedFormat := ""
	presetMode := ""
	resolvedKind := blockKindDefault

	for _, prof := range resolver.chain {
		if prof.Name == target {
			resolvedKind = prof.Kind
			targetProf = prof
		}
		if prof.Format != "" {
			resolvedFormat = prof.Format
		}
		switch prof.Name {
		case presetDocs:
			presetMode = presetDocs
		case presetTest, presetTests:
			presetMode = presetTest
		case presetCode:
			if presetMode == "" {
				presetMode = presetCode
			}
		}
	}

	modeFlag := strings.ToUpper(strings.TrimSpace(activeMode))
	if modeFlag == "" {
		modeFlag = activeModeForPreset(presetMode, target, false)
	}

	seenTrees := make(map[string]bool)
	for _, prof := range resolver.chain {
		for _, tr := range prof.Trees {
			if !seenTrees[tr.Name] {
				seenTrees[tr.Name] = true
				trees = append(trees, tr)
			}
		}
		treeTargetRules = append(treeTargetRules, prof.TreeTargets...)
		for _, rule := range prof.Only {
			if ruleMatchesMode(rule.Flags, modeFlag) {
				onlyRules = append(onlyRules, rule)
			}
		}
		for _, rule := range prof.Include {
			if ruleMatchesMode(rule.Flags, modeFlag) {
				incRules = append(incRules, rule)
				if !rule.Negated {
					incPatterns = append(incPatterns, rule.Pattern)
				}
			}
		}
		for _, rule := range prof.Detailed {
			if ruleMatchesMode(rule.Flags, modeFlag) {
				detRules = append(detRules, rule)
			}
		}
		for _, rule := range prof.Hidden {
			if ruleMatchesMode(rule.Flags, modeFlag) {
				hidRules = append(hidRules, rule)
			}
		}
	}

	if resolvedFormat == "" {
		resolvedFormat = formatFull
	}
	compTargets, targetIssues := compileDSLRules(treeTargetRules)
	compOnly, onlyIssues := compileDSLRules(onlyRules)
	compInc, incIssues := compileDSLRules(incRules)
	compDet, detIssues := compileDSLRules(detRules)
	compHid, hidIssues := compileDSLRules(hidRules)

	issues := append(resolver.issues, targetIssues...)
	issues = append(issues, onlyIssues...)
	issues = append(issues, incIssues...)
	issues = append(issues, detIssues...)
	issues = append(issues, hidIssues...)
	if targetProf != nil && targetProf.Kind == blockKindNew && len(targetProf.Include) > 0 && len(targetProf.Only) == 0 && len(targetProf.Hidden) == 0 && len(targetProf.Detailed) == 0 && len(targetProf.Extends) == 0 {
		issues = append(issues, DSLIssue{
			Line:     targetProf.DefinedLine,
			Severity: severityWarn,
			Message:  fmt.Sprintf("profile [%s] uses ##INCLUDE without ##ONLY or ##HIDDEN; ##INCLUDE adds to the full project scan (use ##ONLY for an allowlist-only export)", targetProf.Name),
		})
	}

	for _, tr := range trees {
		if cfg == nil {
			issues = append(issues, DSLIssue{
				Line:     tr.Line,
				Severity: severityError,
				Message:  fmt.Sprintf("unknown tree [%s] referenced by ##TREE", tr.Name),
			})
			continue
		}
		tProf, ok := cfg.Profiles[tr.Name]
		if !ok || tProf.Kind != blockKindTree {
			issues = append(issues, DSLIssue{
				Line:     tr.Line,
				Severity: severityError,
				Message:  fmt.Sprintf("unknown tree [%s] referenced by ##TREE", tr.Name),
			})
		}
	}

	return ResolvedProfile{
		Name:            target,
		Kind:            resolvedKind,
		Format:          resolvedFormat,
		PresetMode:      presetMode,
		Trees:           trees,
		TreeTargets:     compTargets,
		Only:            compOnly,
		Include:         compInc,
		Detailed:        compDet,
		Hidden:          compHid,
		IncludePatterns: incPatterns,
	}, issues
}

func resolveRulesForRoot(root string, rules []compiledDSLRule) []compiledDSLRule {
	if len(rules) == 0 || strings.TrimSpace(root) == "" {
		return rules
	}
	var out []compiledDSLRule
	for i, rule := range rules {
		if rule.dirOnly || strings.ContainsAny(rule.pattern, "*?[") {
			continue
		}
		targetAbs := filepath.Join(root, filepath.FromSlash(rule.pattern))
		info, err := os.Stat(targetAbs)
		if err != nil || !info.IsDir() {
			continue
		}
		if out == nil {
			out = make([]compiledDSLRule, len(rules))
			copy(out, rules)
		}
		base := strings.TrimRight(rule.pattern, "/")
		out[i] = compiledDSLRule{
			dirOnly:  true,
			base:     base,
			hasSlash: rule.hasSlash || strings.Contains(base, "/"),
			negated:  rule.negated,
			pattern:  base + "/",
		}
	}
	if out == nil {
		return rules
	}
	return out
}

func resolveProfileForRoot(root string, prof ResolvedProfile) ResolvedProfile {
	prof.TreeTargets = resolveRulesForRoot(root, prof.TreeTargets)
	prof.Only = resolveRulesForRoot(root, prof.Only)
	prof.Include = resolveRulesForRoot(root, prof.Include)
	prof.Detailed = resolveRulesForRoot(root, prof.Detailed)
	prof.Hidden = resolveRulesForRoot(root, prof.Hidden)
	return prof
}

// ValidateRetaExport validates all profile definitions and tree references.
func ValidateRetaExport(cfg *RetaExportConfig) []DSLIssue {
	if cfg == nil {
		return nil
	}
	var all []DSLIssue
	for _, name := range cfg.Order {
		_, issues := ResolveProfileForMode(cfg, name, flagAll)
		all = append(all, issues...)
	}
	return all
}

// AvailableProfiles returns sorted profile names from presets and .retaexport.
func AvailableProfiles(cfg *RetaExportConfig) []string {
	seen := make(map[string]bool)
	for _, name := range builtinPresetNames() {
		seen[name] = true
	}
	if cfg != nil {
		for name := range cfg.Profiles {
			seen[name] = true
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ConvertExportIgnoreToRetaExport converts legacy .exportignore rules to .retaexport v3 DSL.
func ConvertExportIgnoreToRetaExport(raw string) string {
	rules := parseExportIgnore(raw)
	var b strings.Builder
	b.WriteString(extractRetaExportManagedBlock())
	b.WriteString("\n# Migrated from .exportignore\n")
	if len(rules.Hidden) > 0 {
		b.WriteString("\n##HIDDEN\n")
		for _, pat := range rules.Hidden {
			fmt.Fprintf(&b, "%s\n", pat)
		}
	}
	if len(rules.Detailed) > 0 {
		b.WriteString("\n##DETAILED\n")
		for _, pat := range rules.Detailed {
			fmt.Fprintf(&b, "%s\n", pat)
		}
	}
	if len(rules.Include) > 0 {
		b.WriteString("\n##INCLUDE\n")
		for _, pat := range rules.Include {
			fmt.Fprintf(&b, "%s\n", pat)
		}
	}
	return b.String()
}
