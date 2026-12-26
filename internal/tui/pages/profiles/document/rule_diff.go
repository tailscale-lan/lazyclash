package document

import (
	"slices"
	"strings"
)

const (
	ruleDiffMaxDistance = 256
	ruleDiffWorkBudget  = 1 << 20
)

// appendRuleDiff compares the two parsed rule lists, not their YAML spelling.
// Only ordered, string-valued rules use this path. Other fields and structural
// changes (adding or removing the rules key) still use the ordinary field diff.
func appendRuleDiff(out *strings.Builder, before, after any, limitNotice string) (int, bool) {
	oldRules, oldOK := diffRuleList(before)
	newRules, newOK := diffRuleList(after)
	if !oldOK || !newOK {
		return 0, false
	}
	removed, added, aligned := alignRules(oldRules, newRules)
	if aligned && len(removed)+len(added) == 0 {
		return 0, true
	}
	out.WriteString("@@ rules @@\n")
	if !aligned {
		out.WriteString("  " + limitNotice + "\n")
		return 2, true
	}
	// Encode each side together so duplicate rows stay in their original
	// relative order and large pure insertion/deletion sets need only one encode.
	removedLines := appendRuleDiffLines(out, "- ", removed)
	addedLines := appendRuleDiffLines(out, "+ ", added)
	return 1 + removedLines + addedLines, true
}

func diffRuleList(value any) ([]string, bool) {
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	rules := make([]string, len(items))
	for i, item := range items {
		rule, ok := item.(string)
		if !ok {
			return nil, false
		}
		rules[i] = rule
	}
	return rules, true
}

func appendRuleDiffLines(out *strings.Builder, prefix string, rules []string) int {
	if len(rules) == 0 {
		return 0
	}
	count := 0
	for line := range strings.SplitSeq(yamlDocument(rules), "\n") {
		out.WriteString(prefix + "  " + line + "\n")
		count++
	}
	return count
}

func alignRules(before, after []string) (removed, added []string, aligned bool) {
	for len(before) > 0 && len(after) > 0 && before[0] == after[0] {
		before, after = before[1:], after[1:]
	}
	for len(before) > 0 && len(after) > 0 && before[len(before)-1] == after[len(after)-1] {
		before, after = before[:len(before)-1], after[:len(after)-1]
	}
	switch {
	case len(before) > len(after):
		if deleted, ok := unmatchedRules(after, before); ok {
			return deleted, nil, true
		}
	case len(before) < len(after):
		if inserted, ok := unmatchedRules(before, after); ok {
			return nil, inserted, true
		}
	case len(before) == 0:
		return nil, nil, true
	}
	return alignMixedRules(before, after)
}

// If kept is an ordered subsequence of candidate, this linear walk picks
// occurrences one by one; never confuse two identical strings for one rule.
func unmatchedRules(kept, candidate []string) ([]string, bool) {
	extraCount := len(candidate) - len(kept)
	if len(kept) == 0 {
		return candidate, true
	}
	var extra []string
	next := 0
	for _, rule := range candidate {
		if next < len(kept) && rule == kept[next] {
			next++
		} else if len(extra) == extraCount {
			return nil, false
		} else {
			extra = append(extra, rule)
		}
	}
	return extra, true
}

// Myers searches edit distances in increasing order. Each frontier stores
// the farthest reachable old-list index for each (old minus new) diagonal.
// Bound both the frontier history and the work spent comparing rules.
func alignMixedRules(before, after []string) (removed, added []string, aligned bool) {
	limit := min(ruleDiffMaxDistance, len(before)+len(after))
	if len(before)-len(after) > limit || len(after)-len(before) > limit {
		return nil, nil, false
	}
	offset := limit + 1
	frontier := make([]int, 2*limit+3)
	history := make([][]int, 0, limit)
	budget := ruleDiffWorkBudget
	for distance := 0; distance <= limit; distance++ {
		for k := -distance; k <= distance; k += 2 {
			budget--
			if budget < 0 {
				return nil, nil, false
			}
			prev := previousRuleDiagonal(frontier, offset, distance, k)
			x := frontier[offset+prev]
			if prev < k {
				x++ // Took an old item out.
			}
			y := x - k
			for x < len(before) && y < len(after) {
				budget--
				if budget < 0 {
					return nil, nil, false
				}
				if before[x] != after[y] {
					break
				}
				x, y = x+1, y+1
			}
			frontier[offset+k] = x
			if x == len(before) && y == len(after) {
				removed, added := backtrackRuleDiff(before, after, history, offset)
				return removed, added, true
			}
		}
		history = append(history, slices.Clone(frontier))
	}
	return nil, nil, false
}

func previousRuleDiagonal(frontier []int, offset, distance, k int) int {
	if k == -distance || k != distance && frontier[offset+k-1] < frontier[offset+k+1] {
		return k + 1 // Took a new item in.
	}
	return k - 1
}

func backtrackRuleDiff(before, after []string, history [][]int, offset int) (removed, added []string) {
	x, y := len(before), len(after)
	for d := len(history); d > 0; d-- {
		k := x - y
		prev := previousRuleDiagonal(history[d-1], offset, d, k)
		prevX := history[d-1][offset+prev]
		prevY := prevX - prev
		if prev > k {
			added = append(added, after[prevY])
		} else {
			removed = append(removed, before[prevX])
		}
		x, y = prevX, prevY
	}
	slices.Reverse(removed)
	slices.Reverse(added)
	return removed, added
}
