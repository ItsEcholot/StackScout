package version

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// parsedTag is the decomposition of an image tag such as "v1.2.3-18925857539-alpine"
// into the parts that matter when comparing it to another tag of the same shape.
type parsedTag struct {
	// prefix is everything before the first digit, e.g. "v" or "release-".
	prefix string
	// nums are the dot separated numeric segments, e.g. [1 2 3].
	nums []int
	// build is an optional numeric segment appended with '-', e.g. a CI build
	// number in "12.3.0-18925857539". Zero when hasBuild is false.
	build uint64
	// hasBuild reports whether a numeric build segment was present. Tags with
	// and without one are considered different shapes and never compared.
	hasBuild bool
	// suffix is the remaining non numeric tail, e.g. "-alpine".
	suffix string
}

// maxRejected is how many candidates SelectUpgrades offers to accept before giving up,
// which bounds the lookups an accept function makes for one workload.
const maxRejected = 3

// GetMatchingTags is SelectUpgrades without an accept function.
func GetMatchingTags(currentTag string, available []string) []string {
	return SelectUpgrades(currentTag, available, nil)
}

// SelectUpgrades returns the best upgrade candidates for currentTag among the available
// tags sharing its naming scheme: tags with fewer version segments first, ending with
// the best candidate with as many segments as currentTag.
//
// Tags with fewer segments are only returned if they are a truncation of that best
// candidate: "1.31" is accepted alongside "1.31.11", while an unrelated build number or
// date such as "20230811" is not.
//
// If accept is not nil, it is asked about full length candidates from the highest
// version down, and the first one it accepts becomes the best candidate. After
// maxRejected rejections there is assumed to be no upgrade.
func SelectUpgrades(currentTag string, available []string, accept func(tag string) bool) []string {
	cur, ok := parseTag(currentTag)
	if !ok {
		return nil
	}
	type candidate struct {
		name string
		parsedTag
	}
	var upgrades, full []candidate
	for _, name := range available {
		cand, ok := parseTag(name)
		if !ok || !sameShape(cand, cur) || len(cand.nums) > len(cur.nums) || !isUpgrade(cand, cur) {
			continue
		}
		upgrades = append(upgrades, candidate{name, cand})
		if len(cand.nums) == len(cur.nums) {
			full = append(full, candidate{name, cand})
		}
	}
	// Highest version first; equal versions keep their order.
	slices.SortStableFunc(full, func(a, b candidate) int {
		switch {
		case isUpgrade(a.parsedTag, b.parsedTag):
			return -1
		case isUpgrade(b.parsedTag, a.parsedTag):
			return 1
		}
		return 0
	})

	var best candidate
	for i, cand := range full {
		if i == maxRejected {
			return nil
		}
		if accept == nil || accept(cand.name) {
			best = cand
			break
		}
	}
	if best.name == "" {
		return nil
	}

	var out []string
	for segments := 1; segments < len(cur.nums); segments++ {
		var short candidate
		for _, u := range upgrades {
			if slices.Equal(u.nums, best.nums[:segments]) && (short.name == "" || isUpgrade(u.parsedTag, short.parsedTag)) {
				short = u
			}
		}
		if short.name != "" {
			out = append(out, short.name)
		}
	}
	return append(out, best.name)
}

// sameShape reports whether two tags follow the same naming scheme and may therefore
// be compared, e.g. "v1.2.3-alpine" and "v1.3.0-alpine" but not "v1.2.3" and "1.2.3".
func sameShape(a, b parsedTag) bool {
	return a.prefix == b.prefix && a.suffix == b.suffix && a.hasBuild == b.hasBuild &&
		isDateLike(a) == isDateLike(b)
}

// isDateLike reports whether a tag's leading number is a year or date ("2026.9.24",
// "20261128") rather than a major version. Registries keep the tags of an abandoned
// date-based scheme, which would otherwise always outrank a regular version.
func isDateLike(t parsedTag) bool {
	return t.nums[0] >= 1000
}

// isUpgrade reports whether cand is a strictly higher version than base.
// Callers must have established that both tags have the same shape.
func isUpgrade(cand, base parsedTag) bool {
	if cmp := slices.Compare(cand.nums, base.nums); cmp != 0 {
		return cmp > 0
	}
	return cand.build > base.build
}

// parseTag extracts prefix, numeric version segments, an optional numeric build
// segment and the remaining suffix. Returns ok=false if the tag does not conform.
func parseTag(tag string) (parsedTag, bool) {
	if tag == "" {
		return parsedTag{}, false
	}
	start := strings.IndexFunc(tag, func(r rune) bool { return unicode.IsDigit(r) })
	if start < 0 {
		return parsedTag{}, false
	}
	end := start
	for end < len(tag) {
		c := tag[end]
		if isDigit(c) || c == '.' {
			end++
			continue
		}
		break
	}
	parts := strings.Split(tag[start:end], ".")
	if len(parts) == 0 || len(parts) > 3 {
		return parsedTag{}, false
	}
	nums := make([]int, len(parts))
	for i, p := range parts {
		if p == "" {
			return parsedTag{}, false
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			return parsedTag{}, false
		}
		nums[i] = v
	}

	out := parsedTag{prefix: tag[:start], nums: nums, suffix: tag[end:]}
	if build, rest, ok := splitBuild(out.suffix); ok {
		out.build = build
		out.hasBuild = true
		out.suffix = rest
	}
	return out, true
}

// splitBuild peels a "-<digits>" build segment off the front of a tag suffix,
// as used by tags like "12.3.0-18925857539-ubuntu". It returns the build number
// and the suffix that follows it. Digits that are part of a larger word (for
// example "-18209a") are left alone, so they stay part of the suffix.
func splitBuild(suffix string) (build uint64, rest string, ok bool) {
	if len(suffix) < 2 || suffix[0] != '-' {
		return 0, suffix, false
	}
	end := 1
	for end < len(suffix) && isDigit(suffix[end]) {
		end++
	}
	if end == 1 {
		return 0, suffix, false
	}
	if end < len(suffix) && suffix[end] != '-' {
		return 0, suffix, false
	}
	parsed, err := strconv.ParseUint(suffix[1:end], 10, 64)
	if err != nil { // out of range: treat it as an opaque suffix
		return 0, suffix, false
	}
	return parsed, suffix[end:], true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
