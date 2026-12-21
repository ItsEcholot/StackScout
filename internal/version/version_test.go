package version

import (
	"slices"
	"testing"
)

func TestGetMatchingTags(t *testing.T) {
	cases := []struct {
		name      string
		current   string
		available []string
		want      []string
	}{
		{
			name:      "simple patch upgrade choose maximal greater",
			current:   "v1.35.0-scratch",
			available: []string{"latest", "v1.36.1-enterprise-scratch", "v1.36.1-enterprise", "v1.36.1-scratch", "v1.36.1", "v1.36.0-enterprise-scratch", "v1.36.0-enterprise", "v1.36.0-scratch", "v1.36.0"},
			want:      []string{"v1.36.1-scratch"},
		},
		{
			name:      "granularity mismatch ignored patch when current has 2 segments",
			current:   "1.36-alpine",
			available: []string{"latest", "alpine", "1.36.3-alpine", "1.36.3"},
			want:      nil,
		},
		{
			name:      "single segment upgrade choose maximal",
			current:   "7",
			available: []string{"6", "7", "8", "8-beta", "9"},
			want:      []string{"9"},
		},
		{
			name:      "single segment no upgrade",
			current:   "7",
			available: []string{"5", "6"},
			want:      nil,
		},
		{
			name:      "prefix without suffix maximal upgrade",
			current:   "release-7.2",
			available: []string{"release-7.2", "release-7.3", "release-7.4", "release-8.0"},
			want:      []string{"release-8.0"},
		},
		{
			name:      "suffix only maximal upgrade",
			current:   "1.2.0-rhel",
			available: []string{"1.2.1", "1.2.1-rhel", "1.3.0-rhel", "1.3.0-rhel-hotfix"},
			want:      []string{"1.3.0-rhel"},
		},
		{
			name:      "ignore different suffix choose maximal",
			current:   "v2.0.0-prod",
			available: []string{"v2.0.1", "v2.0.1-staging", "v2.0.1-prod", "v2.1.0-prod"},
			want:      []string{"v2.1.0-prod"},
		},
		{
			name:      "ignore different prefix choose maximal",
			current:   "v1.0.0",
			available: []string{"1.0.1", "v1.0.1", "vv1.0.1"},
			want:      []string{"v1.0.1"},
		},
		{
			name:      "choose maximal among greater",
			current:   "build-3.4.5-x86",
			available: []string{"build-3.4.6-x86", "build-3.5.0-x86", "build-4.0.0-x86"},
			want:      []string{"build-4.0.0-x86"},
		},
		{
			name:      "equal version no upgrade",
			current:   "v1.2.3-slim",
			available: []string{"v1.2.3-slim"},
			want:      nil,
		},
		{
			name:      "dual return order fewer segment then same segment",
			current:   "v1.2.3",
			available: []string{"v1.3.0", "v1.3", "v1.2.4"},
			want:      []string{"v1.3", "v1.3.0"},
		},
		{
			name:      "fewer segment candidates follow the maximal full candidate",
			current:   "v1.2.3",
			available: []string{"v1.3", "v1.4", "v2", "v1.2.5", "v3", "v3.1", "v3.0", "v3.1.4"},
			want:      []string{"v3", "v3.1", "v3.1.4"},
		},
		{
			name:      "unrelated short tags are ignored",
			current:   "4.0.9",
			available: []string{"176", "5.14", "20230811", "4.0.20", "4.0"},
			want:      []string{"4.0.20"},
		},
		{
			name:      "short tags alone are no upgrade",
			current:   "4.0.20",
			available: []string{"176", "5.14", "4.0.20"},
			want:      nil,
		},
		{
			name:      "candidate with more segments rejected maximal choice",
			current:   "v1.2",
			available: []string{"v1.2.1", "v1.2"},
			want:      nil,
		},
		{
			name:      "mixed invalid tags",
			current:   "v1.0.0",
			available: []string{"not-a-version", "v1.0.0", "v1.0.1-extra-part", "v1.0.1"},
			want:      []string{"v1.0.1"},
		},
		{
			name:      "long version",
			current:   "12.3.0-18209090404",
			available: []string{"latest", "main-ubuntu", "main", "nightly-ubuntu", "nightly", "12.3.0-18925857539-ubuntu", "12.3.0-18925857539"},
			want:      []string{"12.3.0-18925857539"},
		},
		{
			name:      "build number upgrade keeps matching variant suffix",
			current:   "12.3.0-18209090404-ubuntu",
			available: []string{"12.3.0-18925857539-ubuntu", "12.3.0-18925857539", "12.3.0-18209090404-ubuntu"},
			want:      []string{"12.3.0-18925857539-ubuntu"},
		},
		{
			name:      "lower build number is no upgrade",
			current:   "12.3.0-18925857539",
			available: []string{"12.3.0-18209090404", "12.3.0"},
			want:      nil,
		},
		{
			name:      "version upgrade wins over lower build number",
			current:   "12.3.0-18925857539",
			available: []string{"12.4.0-100", "12.3.1-18925857540"},
			want:      []string{"12.4.0-100"},
		},
		{
			name:      "abandoned date based tags do not outrank versions",
			current:   "v1.0.7",
			available: []string{"v2026.9.24", "v2026.9.7", "v1.0.8", "v1.0.8-desktop"},
			want:      []string{"v1.0.8"},
		},
		{
			name:      "date tags are no upgrade for a single segment version",
			current:   "3",
			available: []string{"20261128", "3", "4"},
			want:      []string{"4"},
		},
		{
			name:      "date based versions compare among themselves",
			current:   "v2026.9.7",
			available: []string{"v2026.9.24", "v1.0.8"},
			want:      []string{"v2026.9.24"},
		},
		{
			name:      "build number tags are not compared to plain tags",
			current:   "1.2.3",
			available: []string{"1.2.4-55"},
			want:      nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := GetMatchingTags(tc.current, tc.available); !slices.Equal(got, tc.want) {
				t.Errorf("GetMatchingTags(%q) = %v, want %v", tc.current, got, tc.want)
			}
		})
	}
}

func TestParseTag(t *testing.T) {
	cases := []struct {
		in    string
		want  parsedTag
		valid bool
	}{
		{in: "v1.2.3", want: parsedTag{prefix: "v", nums: []int{1, 2, 3}}, valid: true},
		{in: "1.2", want: parsedTag{nums: []int{1, 2}}, valid: true},
		{in: "release-7.2", want: parsedTag{prefix: "release-", nums: []int{7, 2}}, valid: true},
		{in: "build-3.4.5-x86", want: parsedTag{prefix: "build-", nums: []int{3, 4, 5}, suffix: "-x86"}, valid: true},
		{in: "42", want: parsedTag{nums: []int{42}}, valid: true},
		{in: "v", valid: false},
		{in: "alpha", valid: false},
		{in: "", valid: false},
		{in: "1.2.3.4", valid: false},
		{in: "v1.2.3-extra", want: parsedTag{prefix: "v", nums: []int{1, 2, 3}, suffix: "-extra"}, valid: true},
		{in: "12.3.0-18925857539", want: parsedTag{nums: []int{12, 3, 0}, build: 18925857539, hasBuild: true}, valid: true},
		{in: "12.3.0-18925857539-ubuntu", want: parsedTag{nums: []int{12, 3, 0}, build: 18925857539, hasBuild: true, suffix: "-ubuntu"}, valid: true},
		// digits glued to a word are part of the suffix, not a build number
		{in: "1.2.3-18209a", want: parsedTag{nums: []int{1, 2, 3}, suffix: "-18209a"}, valid: true},
		// a build number that overflows uint64 stays an opaque suffix
		{in: "1.2.3-99999999999999999999999", want: parsedTag{nums: []int{1, 2, 3}, suffix: "-99999999999999999999999"}, valid: true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, ok := parseTag(tc.in)
			if ok != tc.valid {
				t.Fatalf("parseTag(%q) ok = %v, want %v", tc.in, ok, tc.valid)
			}
			if !ok {
				return
			}
			if got.prefix != tc.want.prefix || got.suffix != tc.want.suffix ||
				got.build != tc.want.build || got.hasBuild != tc.want.hasBuild ||
				!slices.Equal(got.nums, tc.want.nums) {
				t.Errorf("parseTag(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

func TestSelectUpgradesAccept(t *testing.T) {
	available := []string{"v1.0.8", "v1.2.0", "v1.1.0", "v1.2", "v1.1", "v1.0.9", "v1.3.0", "v1.4.0"}
	cases := []struct {
		name     string
		rejected []string
		want     []string
		asked    []string
	}{
		{name: "best accepted", want: []string{"v1.4.0"}, asked: []string{"v1.4.0"}},
		{
			name:     "falls back to next highest version with its short tags",
			rejected: []string{"v1.4.0", "v1.3.0"},
			want:     []string{"v1.2", "v1.2.0"},
			asked:    []string{"v1.4.0", "v1.3.0", "v1.2.0"},
		},
		{
			name:     "gives up after maxRejected",
			rejected: []string{"v1.4.0", "v1.3.0", "v1.2.0"},
			want:     nil,
			asked:    []string{"v1.4.0", "v1.3.0", "v1.2.0"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var asked []string
			got := SelectUpgrades("v1.0.8", available, func(tag string) bool {
				asked = append(asked, tag)
				return !slices.Contains(tc.rejected, tag)
			})
			if !slices.Equal(got, tc.want) {
				t.Errorf("SelectUpgrades = %v, want %v", got, tc.want)
			}
			if !slices.Equal(asked, tc.asked) {
				t.Errorf("asked about %v, want %v", asked, tc.asked)
			}
		})
	}
}

func TestSelectUpgradesDoesNotAskWithoutCandidates(t *testing.T) {
	got := SelectUpgrades("v1.0.8", []string{"v1.0.7", "latest"}, func(tag string) bool {
		t.Errorf("asked about %q although there is no upgrade", tag)
		return true
	})
	if got != nil {
		t.Errorf("SelectUpgrades = %v, want nil", got)
	}
}
