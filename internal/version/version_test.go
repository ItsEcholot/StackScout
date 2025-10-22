package version

import "testing"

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
			available: []string{"v1.3", "v1.2.4"},
			want:      []string{"v1.3", "v1.2.4"},
		},
		{
			name:      "multiple fewer segment candidates picks maximal fewer and maximal same",
			current:   "v1.2.3",
			available: []string{"v1.3", "v1.4", "v2", "v1.2.4", "v1.2.5", "v3"},
			want:      []string{"v3", "v1.4", "v1.2.5"},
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
	}

	for _, tc := range cases {
		got := GetMatchingTags(tc.current, tc.available)
		if len(got) != len(tc.want) {
			if !(len(got) == 0 && len(tc.want) == 0) {
				t.Errorf("%s: length mismatch got=%v want=%v", tc.name, got, tc.want)
			}
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				// report index and values
				t.Errorf("%s: element %d mismatch got=%s want=%s", tc.name, i, got[i], tc.want[i])
			}
		}
	}
}

func TestParseTag(t *testing.T) {
	cases := []struct {
		in       string
		prefix   string
		segments []int
		suffix   string
		valid    bool
	}{
		{"v1.2.3", "v", []int{1, 2, 3}, "", true},
		{"1.2", "", []int{1, 2}, "", true},
		{"release-7.2", "release-", []int{7, 2}, "", true},
		{"build-3.4.5-x86", "build-", []int{3, 4, 5}, "-x86", true},
		{"42", "", []int{42}, "", true},
		{"v", "", nil, "", false},
		{"alpha", "alpha", nil, "", false},
		{"v1.2.3-extra", "v", []int{1, 2, 3}, "-extra", true},
	}
	for _, tc := range cases {
		p, nums, sfx, ok := parseTag(tc.in)
		if ok != tc.valid {
			if tc.valid {
				t.Errorf("%s expected valid", tc.in)
			} else {
				t.Errorf("%s expected invalid", tc.in)
			}
			continue
		}
		if !ok { // invalid, skip further checks
			continue
		}
		if p != tc.prefix || sfx != tc.suffix {
			t.Errorf("%s prefix/suffix mismatch got p=%q s=%q want p=%q s=%q", tc.in, p, sfx, tc.prefix, tc.suffix)
		}
		if len(nums) != len(tc.segments) {
			// allow nil segments for invalid case already handled
			if !(len(nums) == 0 && tc.segments == nil) {
				t.Errorf("%s segment length mismatch got=%v want=%v", tc.in, nums, tc.segments)
			}
			continue
		}
		for i := range nums {
			if nums[i] != tc.segments[i] {
				t.Errorf("%s segment %d mismatch got=%d want=%d", tc.in, i, nums[i], tc.segments[i])
			}
		}
	}
}
