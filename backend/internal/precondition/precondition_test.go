package precondition

import "testing"

func TestMatches(t *testing.T) {
	cases := []struct {
		name   string
		header string
		want   bool
	}{
		{"quoted", `"abc123"`, true},
		{"unquoted", `abc123`, true},
		{"weak", `W/"abc123"`, true},
		{"one of a list", `"other", "abc123"`, true},
		{"any is not a version", `*`, false},
		{"different", `"other"`, false},
		{"none of a list", `"other", "another"`, false},
		{"prefix only", `"abc"`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Matches(c.header, "abc123"); got != c.want {
				t.Errorf("Matches(%q, %q) = %v, want %v", c.header, "abc123", got, c.want)
			}
		})
	}
}
