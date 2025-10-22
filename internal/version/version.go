package version

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Returns maximal upgrade candidates grouped by version segment length
// (fewer segments first, then same segment count) for tags sharing prefix/suffix with currentTag.
func GetMatchingTags(currentTag string, available []string) []string {
	pfx, base, sfx, ok := parseTag(currentTag)
	if !ok {
		return nil
	}
	bestTags := make([]string, len(base))
	bestNums := make([][]int, len(base))
	for _, cand := range available {
		if cand == "latest" {
			continue
		}
		cpfx, nums, csfx, ok := parseTag(cand)
		if !ok || cpfx != pfx || csfx != sfx {
			continue
		}
		if slices.Compare(nums, base) <= 0 {
			continue
		}
		ln := len(nums)
		if ln > len(base) {
			continue
		}
		idx := ln - 1
		if bestTags[idx] == "" || slices.Compare(nums, bestNums[idx]) > 0 {
			bestTags[idx] = cand
			bestNums[idx] = nums
		}
	}
	var out []string
	for _, t := range bestTags {
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// Extracts prefix , numeric version segments, and suffix (starting with '-').
// Returns ok=false if the tag does not conform.
func parseTag(tag string) (prefix string, nums []int, suffix string, ok bool) {
	if tag == "" {
		return "", nil, "", false
	}
	start := strings.IndexFunc(tag, func(r rune) bool { return unicode.IsDigit(r) })
	if start < 0 {
		return "", nil, "", false
	}
	prefix = tag[:start]
	end := start
	for end < len(tag) {
		c := tag[end]
		if unicode.IsDigit(rune(c)) || c == '.' {
			end++
			continue
		}
		break
	}
	parts := strings.Split(tag[start:end], ".")
	if len(parts) == 0 || len(parts) > 3 {
		return "", nil, "", false
	}
	nums = make([]int, len(parts))
	for i, p := range parts {
		if p == "" {
			return "", nil, "", false
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			return "", nil, "", false
		}
		nums[i] = v
	}
	suffix = tag[end:]
	return prefix, nums, suffix, true
}
