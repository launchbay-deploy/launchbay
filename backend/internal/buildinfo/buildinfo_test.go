package buildinfo

import "testing"

func TestVersion(t *testing.T) {
	cases := []struct {
		name     string
		stamp    string
		override string
		want     string
	}{
		{name: "an operator's override wins over the build stamp", stamp: "1.4.0", override: "1.4.0-hotfix", want: "1.4.0-hotfix"},
		{name: "the build stamp when nothing overrides it", stamp: "1.4.0", override: "", want: "1.4.0"},
		{name: "dev for an unstamped build", stamp: "", override: "", want: "dev"},
		{name: "an override on an unstamped build", stamp: "", override: "custom", want: "custom"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			saved := stamp
			stamp = tc.stamp
			t.Cleanup(func() { stamp = saved })

			if got := Version(tc.override); got != tc.want {
				t.Errorf("Version(%q) with stamp %q = %q, want %q", tc.override, tc.stamp, got, tc.want)
			}
		})
	}
}
