package textutil

import "testing"

func TestPad(t *testing.T) {
	cases := []struct {
		in    string
		width int
		want  string
	}{
		{"ab", 4, "ab  "},
		{"abcd", 4, "abcd"},
		{"abcdef", 4, "abcdef"}, // longer text is returned as is, never cut
		{"héllo", 7, "héllo  "}, // multi-byte text pads by runes, not bytes
		{"", 3, "   "},
	}
	for _, c := range cases {
		if got := Pad(c.in, c.width); got != c.want {
			t.Errorf("Pad(%q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}
	}
}

func TestRuneLen(t *testing.T) {
	if got := RuneLen("hello"); got != 5 {
		t.Errorf("RuneLen(ascii) = %d, want 5", got)
	}
	// Runes are counted, not bytes.
	if got := RuneLen("héllo"); got != 5 {
		t.Errorf("RuneLen(multi-byte) = %d, want 5", got)
	}
	if got := RuneLen(""); got != 0 {
		t.Errorf("RuneLen(empty) = %d, want 0", got)
	}
}

func TestHumanBytes(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0B"},
		{512, "512B"},
		{1023, "1023B"},
		{1024, "1K"},
		{1536, "1.5K"},
		{84 * 1024, "84K"},
		{1.2 * 1024 * 1024, "1.2M"},
		{40 * 1024 * 1024 * 1024, "40G"},
		{-5, "0B"}, // a negative count reads as zero
	}
	for _, c := range cases {
		if got := HumanBytes(c.in); got != c.want {
			t.Errorf("HumanBytes(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}
