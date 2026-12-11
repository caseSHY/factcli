package check

import "testing"

// TestMatchesPath 核查 --paths 的路径段边界语义：前缀不能误命中同前缀的文件名。
func TestMatchesPath(t *testing.T) {
	cases := []struct {
		file    string
		prefix  string
		matches bool
	}{
		{"app/package.json", "app", true},
		{"app/package.json", "app/", true},
		{"app/package.json", "./app", true},
		{"app/package.json", "app/package.json", true},
		{"application/package.json", "app", false},
		{"application.json", "app", false},
		{"app.json", "app", false},
		{"a/b.json", "a/b", false},
		{"a/b.json", "a/b.json", true},
		{"a/b.json", ".", true},
	}
	for _, tc := range cases {
		if got := matchesPath(tc.file, []string{tc.prefix}); got != tc.matches {
			t.Fatalf("matchesPath(%q, %q) = %v，期望 %v", tc.file, tc.prefix, got, tc.matches)
		}
	}
	if !matchesPath("anything", nil) {
		t.Fatal("空前缀列表应匹配全部")
	}
}
