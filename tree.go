package retaexport

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maxInlineTreeExts = 2

type treeFileLeaf struct {
	name       string
	isDetailed bool
	size       int64
}

type treeExcludedSummary struct {
	extCounts  map[string]int
	noExtCount int
	totalCount int
	totalBytes int64
}

type treeDirNode struct {
	name     string
	relPosix string
	dirs     []*treeDirNode
	files    []treeFileLeaf
	excluded treeExcludedSummary
	summary  bool
	size     int64
}

type treeRenderResult struct {
	treeText string
	entries  int
	bytes    int64
}

func (s *treeExcludedSummary) add(name string, size int64) {
	if s.extCounts == nil {
		s.extCounts = make(map[string]int)
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" {
		s.noExtCount++
	} else {
		s.extCounts[ext]++
	}
	s.totalCount++
	s.totalBytes += size
}

func (s treeExcludedSummary) formatInline() string {
	if s.totalCount == 0 {
		return ""
	}
	type extEntry struct {
		ext   string
		count int
	}
	items := make([]extEntry, 0, len(s.extCounts))
	for ext, cnt := range s.extCounts {
		items = append(items, extEntry{ext: ext, count: cnt})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].count != items[j].count {
			return items[i].count > items[j].count
		}
		return items[i].ext < items[j].ext
	})

	if len(items) == 0 {
		unit := "files"
		if s.totalCount == 1 {
			unit = "file"
		}
		return fmt.Sprintf("%d %s · %d bytes", s.totalCount, unit, s.totalBytes)
	}

	limit := len(items)
	if limit > maxInlineTreeExts && (len(items) > 3 || s.noExtCount > 0) {
		limit = maxInlineTreeExts
	} else if limit > 3 {
		limit = 3
	}

	parts := make([]string, 0, limit+1)
	shownCount := 0
	for _, it := range items[:limit] {
		parts = append(parts, fmt.Sprintf("%d %s", it.count, it.ext))
		shownCount += it.count
	}
	rest := s.totalCount - shownCount
	if rest > 0 {
		parts = append(parts, fmt.Sprintf("+%d", rest))
	}
	return fmt.Sprintf("%s · %d bytes", strings.Join(parts, ", "), s.totalBytes)
}

func isBinaryFileHead(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var buf [binaryProbeLimit]byte
	n, err := f.Read(buf[:])
	if n <= 0 {
		return false
	}
	return isBinaryBytes(buf[:n])
}

func hasNonDirTargetGlob(targets []compiledDSLRule) bool {
	for _, rule := range targets {
		if !rule.negated && !rule.dirOnly && (!rule.hasSlash || strings.Contains(rule.pattern, "**")) {
			return true
		}
	}
	return false
}

func isExcludedByTargets(relPosix string, isDir bool, targets []compiledDSLRule) bool {
	relClean := strings.TrimRight(relPosix, "/")
	baseName := filepath.Base(filepath.FromSlash(relClean))
	lastNegated := false
	for _, rule := range targets {
		if dslRuleMatches(relClean, baseName, isDir, rule) {
			lastNegated = rule.negated
		}
	}
	return lastNegated
}

func isTreeTargetDir(relPosix string, targets []compiledDSLRule) bool {
	if len(targets) == 0 {
		return false
	}
	if matchesDSLPatterns(relPosix, true, targets) || matchesDSLForceIncludeFile(relPosix+"/placeholder", targets) {
		return true
	}
	return hasDSLIncludeSubpath(relPosix, targets)
}

func isInsideTreeTargetDir(relPosix string, targets []compiledDSLRule) bool {
	if len(targets) == 0 {
		return true
	}
	return matchesDSLPatterns(relPosix, true, targets) || matchesDSLForceIncludeFile(relPosix+"/placeholder", targets)
}

func isDirectTreeTargetDir(relPosix string, targets []compiledDSLRule) bool {
	if len(targets) == 0 {
		return false
	}
	relClean := strings.TrimRight(relPosix, "/")
	baseName := filepath.Base(filepath.FromSlash(relClean))
	matched := false
	for _, rule := range targets {
		if rule.dirOnly {
			var hit bool
			if rule.re != nil {
				if rule.hasSlash {
					hit = rule.re.MatchString(relClean)
				} else {
					hit = rule.re.MatchString(baseName)
				}
			} else if rule.hasSlash {
				hit = relClean == rule.base
			} else {
				hit = baseName == rule.base
			}
			if hit {
				matched = !rule.negated
			}
			continue
		}
		if dslRuleMatches(relClean, baseName, true, rule) {
			matched = !rule.negated
		}
	}
	return matched || hasDSLIncludeSubpath(relPosix, targets)
}

func hasTreeForceIncludeDescendant(root, dirAbs string, prof ResolvedProfile, skipAbs string) bool {
	if len(prof.Include) == 0 {
		return false
	}
	skipBase := filepath.Base(skipAbs)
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
			rel, relErr := filepath.Rel(root, full)
			if relErr != nil {
				continue
			}
			relPosix := filepath.ToSlash(rel)
			if entry.IsDir() {
				if name == ".git" {
					continue
				}
				if hid, checkKids := matchesDSLDirDecision(relPosix, prof.Hidden); hid && !checkKids {
					continue
				}
				if det, checkKids := matchesDSLDirDecision(relPosix, prof.Detailed); det && !checkKids {
					continue
				}
				forceSub := matchesDSLPatterns(relPosix, true, prof.Include) || hasDSLIncludeSubpath(relPosix, prof.Include)
				if !forceSub && name != ".github" && (isIgnoredVCSOrBuildDir(name) || hiddenDirs[name] || strings.HasPrefix(name, ".")) {
					continue
				}
				stack = append(stack, full)
				continue
			}
			if !entry.Type().IsRegular() || (equalFoldOS(name, skipBase) && equalFoldOS(resolveAbs(full), skipAbs)) {
				continue
			}
			if !isForceIncludedFileAllowed(name) {
				continue
			}
			if matchesDSLPatterns(relPosix, false, prof.Hidden) || matchesDSLPatterns(relPosix, false, prof.Detailed) {
				continue
			}
			if matchesDSLForceIncludeFile(relPosix, prof.Include) {
				return true
			}
		}
	}
	return false
}

func buildTreeDirNode(root, curDir, relDir string, prof ResolvedProfile, skipAbs string, inMatchedDir bool) (*treeDirNode, int, int64) {
	entries, err := os.ReadDir(curDir)
	if err != nil {
		return nil, 0, 0
	}

	hasTargets := len(prof.TreeTargets) > 0
	allowAnyDirGlob := hasTargets && hasNonDirTargetGlob(prof.TreeTargets)
	skipBase := filepath.Base(skipAbs)

	node := &treeDirNode{
		name:     filepath.Base(curDir),
		relPosix: relDir,
	}
	if relDir == "" {
		node.name = filepath.Base(root)
	}

	totalEntries := 0
	var totalBytes int64

	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := entry.Name()
		full := filepath.Join(curDir, name)
		rel, relErr := filepath.Rel(root, full)
		if relErr != nil {
			continue
		}
		relPosix := filepath.ToSlash(rel)

		if entry.IsDir() {
			if name == ".git" {
				continue
			}
			if hid, checkKids := matchesDSLDirDecision(relPosix, prof.Hidden); hid && !checkKids {
				continue
			}
			explicitIncludeDir := matchesDSLPatterns(relPosix, true, prof.Include) || hasDSLIncludeSubpath(relPosix, prof.Include)
			forceSummary := explicitIncludeDir
			forceHidden := explicitIncludeDir
			childInMatchedDir := inMatchedDir
			if hasTargets {
				if inMatchedDir {
					if isExcludedByTargets(relPosix, true, prof.TreeTargets) {
						childInMatchedDir = false
					}
				} else if isDirectTreeTargetDir(relPosix, prof.TreeTargets) && !hasDSLIncludeSubpath(relPosix, prof.TreeTargets) {
					if matchesDSLPatterns(relPosix, true, prof.TreeTargets) {
						childInMatchedDir = true
					}
				}
				if !inMatchedDir && !isTreeTargetDir(relPosix, prof.TreeTargets) && !allowAnyDirGlob {
					continue
				}
				if inMatchedDir && !childInMatchedDir && !hasDSLIncludeSubpath(relPosix, prof.TreeTargets) {
					continue
				}
				if isDirectTreeTargetDir(relPosix, prof.TreeTargets) {
					forceSummary = true
					forceHidden = true
				}
			}

			inCurrentTarget := !hasTargets || childInMatchedDir || isInsideTreeTargetDir(relPosix, prof.TreeTargets)
			if det, checkKids := matchesDSLDirDecision(relPosix, prof.Detailed); det && !checkKids {
				if !inCurrentTarget {
					continue
				}
				sz := dirTotalSize(full)
				node.dirs = append(node.dirs, &treeDirNode{
					name:     name,
					relPosix: relPosix,
					summary:  true,
					size:     sz,
				})
				totalEntries++
				totalBytes += sz
				continue
			}

			if !forceHidden && name != ".github" {
				if isIgnoredVCSOrBuildDir(name) || hiddenDirs[name] || strings.HasPrefix(name, ".") {
					continue
				}
			}
			if !forceSummary && name != ".github" && summaryDirs[name] {
				if hasTargets && !inCurrentTarget {
					if isExportsDirName(name) {
						continue
					}
				} else if !hasTreeForceIncludeDescendant(root, full, prof, skipAbs) {
					sz := dirTotalSize(full)
					node.dirs = append(node.dirs, &treeDirNode{
						name:     name,
						relPosix: relPosix,
						summary:  true,
						size:     sz,
					})
					totalEntries++
					totalBytes += sz
					continue
				}
			}

			child, childEntries, childBytes := buildTreeDirNode(root, full, relPosix, prof, skipAbs, childInMatchedDir)
			if child == nil {
				continue
			}
			if hasTargets && len(child.dirs) == 0 && len(child.files) == 0 && child.excluded.totalCount == 0 {
				continue
			}
			node.dirs = append(node.dirs, child)
			totalEntries += childEntries
			totalBytes += childBytes
			continue
		}

		if !entry.Type().IsRegular() || (equalFoldOS(name, skipBase) && equalFoldOS(resolveAbs(full), skipAbs)) {
			continue
		}
		if isEnvSecretFile(name) || isOSJunkFile(name) || isExportArtifactFile(name) {
			continue
		}
		if matchesDSLPatterns(relPosix, false, prof.Hidden) {
			continue
		}
		if hasTargets {
			if inMatchedDir {
				if isExcludedByTargets(relPosix, false, prof.TreeTargets) {
					continue
				}
			} else if !matchesDSLForceIncludeFile(relPosix, prof.TreeTargets) {
				continue
			}
		}

		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		sz := info.Size()

		if matchesDSLPatterns(relPosix, false, prof.Detailed) {
			node.files = append(node.files, treeFileLeaf{name: name, isDetailed: true, size: sz})
			totalEntries++
			totalBytes += sz
			continue
		}

		explicitInclude := isForceIncludedFileAllowed(name) && matchesDSLForceIncludeFile(relPosix, prof.Include)
		if explicitInclude {
			node.files = append(node.files, treeFileLeaf{name: name, size: sz})
			totalEntries++
			totalBytes += sz
			continue
		}

		if isExcludedFile(full) || !shouldIncludeNonExcludedFile(full, name) || isBinaryFileHead(full) {
			node.excluded.add(name, sz)
			totalEntries++
			totalBytes += sz
			continue
		}

		node.files = append(node.files, treeFileLeaf{name: name, size: sz})
		totalEntries++
		totalBytes += sz
	}

	sort.Slice(node.dirs, func(i, j int) bool {
		return lessFold(node.dirs[i].name, node.dirs[j].name)
	})
	sort.Slice(node.files, func(i, j int) bool {
		return lessFold(node.files[i].name, node.files[j].name)
	})
	return node, totalEntries, totalBytes
}

func writeTreeChildren(out *bytes.Buffer, node *treeDirNode, prefix string) {
	type childItem struct {
		dir     *treeDirNode
		file    *treeFileLeaf
		summary string
	}
	items := make([]childItem, 0, len(node.dirs)+len(node.files)+1)
	for _, d := range node.dirs {
		items = append(items, childItem{dir: d})
	}
	for i := range node.files {
		items = append(items, childItem{file: &node.files[i]})
	}
	if sum := node.excluded.formatInline(); sum != "" {
		items = append(items, childItem{summary: sum})
	}

	for idx, it := range items {
		isLast := idx == len(items)-1
		connector := "├── "
		nextPrefix := prefix + "│   "
		if isLast {
			connector = "└── "
			nextPrefix = prefix + "    "
		}
		switch {
		case it.dir != nil:
			if it.dir.summary {
				fmt.Fprintf(out, "%s%s%s/ (%s, omitted)\n", prefix, connector, it.dir.name, humanSize(float64(it.dir.size)))
			} else {
				fmt.Fprintf(out, "%s%s%s/\n", prefix, connector, it.dir.name)
				writeTreeChildren(out, it.dir, nextPrefix)
			}
		case it.file != nil:
			if it.file.isDetailed {
				fmt.Fprintf(out, "%s%s%s (%s, omitted)\n", prefix, connector, it.file.name, humanSize(float64(it.file.size)))
			} else {
				fmt.Fprintf(out, "%s%s%s\n", prefix, connector, it.file.name)
			}
		default:
			fmt.Fprintf(out, "%s%s[%s]\n", prefix, connector, it.summary)
		}
	}
}

func renderTreeData(root string, prof ResolvedProfile, skipAbs string) treeRenderResult {
	prof = resolveProfileForRoot(root, prof)
	rootNode, entries, totalBytes := buildTreeDirNode(root, root, "", prof, skipAbs, false)
	if rootNode == nil {
		return treeRenderResult{}
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "%s/\n", rootNode.name)
	writeTreeChildren(&out, rootNode, "")
	return treeRenderResult{
		treeText: out.String(),
		entries:  entries,
		bytes:    totalBytes,
	}
}

func renderTreeDocument(root, treeName string, prof ResolvedProfile, skipAbs string) ([]byte, int, int64) {
	res := renderTreeData(root, prof, skipAbs)
	var out bytes.Buffer
	fmt.Fprintf(&out, "# Project Tree — %s (`%s`)\n\n", filepath.Base(root), treeName)
	fmt.Fprintf(&out, "**Root:** `%s`\n\n", root)
	fmt.Fprintf(&out, "**Entries:** %d\n\n", res.entries)
	out.WriteString("---\n\n")
	out.WriteString("```text\n")
	out.WriteString(res.treeText)
	if !strings.HasSuffix(res.treeText, "\n") {
		out.WriteByte('\n')
	}
	out.WriteString("```\n")
	return out.Bytes(), res.entries, res.bytes
}
