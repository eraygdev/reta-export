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

	newProfileDirective = "##NEW"
	clipboardSuffix     = "-c"

	formatFull    = "full"
	formatRepoMap = "repomap"
	formatTiered  = "tiered"

	presetDefault = "default"
	presetCode    = "code"
	presetDocs    = "docs"
	presetTest    = "test"
	presetTests   = "tests"
	presetRepoMap = "repomap"

	severityError = "error"
	severityWarn  = "warn"
)

var reservedProfileNames = map[string]bool{
	"c":             true,
	"code":          true,
	"clean":         true,
	"clean-exports": true,
	"map":           true,
}

// IsReservedProfileName reports whether name is reserved by built-in commands.
func IsReservedProfileName(name string) bool {
	return reservedProfileNames[strings.ToLower(strings.TrimSpace(name))]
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
	Raw     string
	Pattern string
	Negated bool
	Line    int
}

// RetaExportProfile stores parsed rules for a single [profile] block.
type RetaExportProfile struct {
	Name        string
	DefinedLine int
	Extends     []string
	ExtendsLine int
	Format      string
	FormatLine  int
	Description string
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

// ResolvedProfile contains compiled rules after inheritance expansion.
type ResolvedProfile struct {
	Name            string
	Format          string
	PresetMode      string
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
		return &RetaExportProfile{Name: presetDefault, Format: formatFull}, true
	case presetCode:
		return &RetaExportProfile{Name: presetCode, Format: formatFull}, true
	case presetDocs:
		return &RetaExportProfile{Name: presetDocs, Format: formatFull}, true
	case presetTest, presetTests:
		return &RetaExportProfile{Name: low, Format: formatFull}, true
	case presetRepoMap:
		return &RetaExportProfile{Name: presetRepoMap, Format: formatRepoMap}, true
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
			compiled = append(compiled, compiledDSLRule{
				dirOnly:  true,
				base:     base,
				hasSlash: strings.Contains(base, "/"),
				negated:  r.Negated,
				pattern:  r.Pattern,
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
			hasSlash: strings.Contains(r.Pattern, "/"),
			negated:  r.Negated,
			pattern:  r.Pattern,
			re:       re,
		})
	}
	return compiled, issues
}

func dslRuleMatches(relClean, baseName string, isDir bool, rule compiledDSLRule) bool {
	if rule.dirOnly {
		if !isDir {
			return false
		}
		if rule.hasSlash {
			return relClean == rule.base || strings.HasPrefix(relClean, rule.base+"/")
		}
		return relClean == rule.base || strings.HasPrefix(relClean, rule.base+"/") || baseName == rule.base
	}
	if rule.re == nil {
		return false
	}
	if rule.re.MatchString(relClean) {
		return true
	}
	return !rule.hasSlash && rule.re.MatchString(baseName)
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

func fileDirMatchesDSLRule(dirPart string, rule compiledDSLRule) bool {
	if rule.hasSlash {
		return dirPart == rule.base || (len(dirPart) > len(rule.base) && dirPart[len(rule.base)] == '/' && strings.HasPrefix(dirPart, rule.base))
	}
	for _, seg := range strings.Split(dirPart, "/") {
		if seg == rule.base {
			return true
		}
	}
	return false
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
		if dirPart != "" && fileDirMatchesDSLRule(dirPart, rule) {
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
	for _, rule := range rules {
		if rule.negated {
			continue
		}
		trimmed := strings.TrimLeft(rule.pattern, "/")
		if len(trimmed) > len(clean) && trimmed[len(clean)] == '/' && strings.HasPrefix(trimmed, clean) {
			return true
		}
	}
	return false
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
	return strings.ToLower(before), strings.TrimSpace(line[eqIdx+1:]), true
}

func parseDSLRuleToken(rawArg string, lineNum int) (DSLRule, *DSLIssue) {
	trimmed := strings.TrimSpace(rawArg)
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
		Raw:     rawArg,
		Pattern: trimmed,
		Negated: negated,
		Line:    lineNum,
	}, nil
}

func isNewProfileDirective(line string) bool {
	if len(line) < len(newProfileDirective) {
		return false
	}
	if !strings.EqualFold(line[:len(newProfileDirective)], newProfileDirective) {
		return false
	}
	if len(line) == len(newProfileDirective) {
		return true
	}
	next := line[len(newProfileDirective)]
	return next == ' ' || next == '\t'
}

func parseProfileHeader(line string) (rawName string, isHeader bool, errMsg string) {
	if strings.HasPrefix(line, "[") {
		if !strings.HasSuffix(line, "]") {
			return "", true, "unclosed profile header"
		}
		return strings.TrimSpace(line[1 : len(line)-1]), true, ""
	}
	if isNewProfileDirective(line) {
		rest := strings.TrimSpace(line[len(newProfileDirective):])
		if rest == "" {
			return "", true, "missing profile name after ##NEW"
		}
		if strings.ContainsAny(rest, " \t") {
			return "", true, fmt.Sprintf("invalid profile name %q", rest)
		}
		return rest, true, ""
	}
	return "", false, ""
}

// ParseRetaExport parses and validates a .retaexport DSL file.
func ParseRetaExport(raw string) (*RetaExportConfig, []DSLIssue) {
	cfg := &RetaExportConfig{
		Profiles: make(map[string]*RetaExportProfile),
	}
	var issues []DSLIssue
	var current *RetaExportProfile

	for idx, rawLine := range strings.Split(normalizeText(raw), "\n") {
		lineNum := idx + 1
		line := strings.TrimSpace(rawLine)
		if rawName, isHeader, errMsg := parseProfileHeader(line); isHeader {
			if errMsg != "" {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: errMsg})
				continue
			}
			name := strings.ToLower(rawName)
			if !isValidProfileName(name) {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("invalid profile name %q", name)})
				continue
			}
			if IsReservedProfileName(name) {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("profile name %q is reserved and cannot be used in %s", name, RetaExportFileName)})
				continue
			}
			if strings.HasSuffix(name, clipboardSuffix) {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: fmt.Sprintf("profile name %q cannot end with '%s' (reserved for clipboard suffix)", name, clipboardSuffix)})
				continue
			}
			if existing, ok := cfg.Profiles[name]; ok {
				issues = append(issues, DSLIssue{Line: lineNum, Severity: severityWarn, Message: fmt.Sprintf("duplicate profile section [%s] (first defined on line %d)", name, existing.DefinedLine)})
				current = existing
				continue
			}
			prof := &RetaExportProfile{Name: name, DefinedLine: lineNum}
			cfg.Profiles[name] = prof
			cfg.Order = append(cfg.Order, name)
			current = prof
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}

		if current == nil {
			issues = append(issues, DSLIssue{Line: lineNum, Severity: severityError, Message: "directive outside any [profile] section"})
			continue
		}

		if key, val, ok := parseDirectiveAssignment(line); ok {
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

		fields := strings.Fields(line)
		directive := strings.ToUpper(fields[0])
		arg := strings.TrimSpace(line[len(fields[0]):])
		switch directive {
		case "INCLUDE", "DETAILED", "HIDDEN":
			rule, issue := parseDSLRuleToken(arg, lineNum)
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
		prof = builtin
	}

	r.state[key] = 1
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

	var incRules, detRules, hidRules []DSLRule
	var incPatterns []string
	resolvedFormat := ""
	presetMode := ""

	for _, prof := range resolver.chain {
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
		for _, rule := range prof.Include {
			incRules = append(incRules, rule)
			if !rule.Negated {
				incPatterns = append(incPatterns, rule.Pattern)
			}
		}
		detRules = append(detRules, prof.Detailed...)
		hidRules = append(hidRules, prof.Hidden...)
	}

	if resolvedFormat == "" {
		resolvedFormat = formatFull
	}
	compInc, incIssues := compileDSLRules(incRules)
	compDet, detIssues := compileDSLRules(detRules)
	compHid, hidIssues := compileDSLRules(hidRules)
	issues := append(resolver.issues, incIssues...)
	issues = append(issues, detIssues...)
	issues = append(issues, hidIssues...)

	return ResolvedProfile{
		Name:            target,
		Format:          resolvedFormat,
		PresetMode:      presetMode,
		Include:         compInc,
		Detailed:        compDet,
		Hidden:          compHid,
		IncludePatterns: incPatterns,
	}, issues
}

// ValidateRetaExport validates all profile definitions and inheritance chains.
func ValidateRetaExport(cfg *RetaExportConfig) []DSLIssue {
	if cfg == nil {
		return nil
	}
	var all []DSLIssue
	for _, name := range cfg.Order {
		_, issues := ResolveProfile(cfg, name)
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

// ConvertExportIgnoreToRetaExport converts legacy .exportignore rules to .retaexport DSL.
func ConvertExportIgnoreToRetaExport(raw string) string {
	rules := parseExportIgnore(raw)
	var b strings.Builder
	b.WriteString("# .retaexport — migrated from .exportignore\n")
	fmt.Fprintf(&b, "%s%d\n\n", schemaVersionHeaderPrefix, CurrentConfigSchemaVersion)
	b.WriteString("[default]\n")
	for _, pat := range rules.Hidden {
		fmt.Fprintf(&b, "HIDDEN %s\n", pat)
	}
	for _, pat := range rules.Detailed {
		fmt.Fprintf(&b, "DETAILED %s\n", pat)
	}
	for _, pat := range rules.Include {
		fmt.Fprintf(&b, "INCLUDE %s\n", pat)
	}
	b.WriteString("\n[docs]\nextends = docs\n")
	b.WriteString("\n[test]\nextends = test\n")
	return b.String()
}
