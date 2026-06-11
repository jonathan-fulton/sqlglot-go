package timefmt

import "testing"

func TestFormatTime(t *testing.T) {
	cases := []struct {
		s       string
		mapping map[string]string
		want    string
	}{
		{"%Y", map[string]string{"%Y": "YYYY"}, "YYYY"},
		{"%Y-%m-%d", map[string]string{"%Y": "yyyy", "%m": "MM", "%d": "dd"}, "yyyy-MM-dd"},
		{"", map[string]string{"%Y": "YYYY"}, ""},
		// trailing PREFIX chunk is kept verbatim, matching Python
		{"abc", map[string]string{"a": "x", "ab": "y", "abcd": "z"}, "abc"},
	}
	for _, c := range cases {
		if got := FormatTime(c.s, c.mapping); got != c.want {
			t.Errorf("FormatTime(%q) = %q, want %q", c.s, got, c.want)
		}
	}
}

func TestSubsecondPrecision(t *testing.T) {
	cases := map[string]int{
		"2023-01-01 12:13:14.123456+00:00": 6,
		"2023-01-01 12:13:14.123":          3,
		"2023-01-01 12:13:14":              0,
		"not a timestamp":                  0,
	}
	for in, want := range cases {
		if got := SubsecondPrecision(in); got != want {
			t.Errorf("SubsecondPrecision(%q) = %d, want %d", in, got, want)
		}
	}
}
