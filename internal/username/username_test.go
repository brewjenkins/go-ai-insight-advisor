package username

import (
	"regexp"
	"strings"
	"testing"
)

var validUsernamePattern = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9]+)*\.[a-z2-7]{6}$`)

func TestFromName(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		wantPrefix string
	}{
		{
			name:       "two words",
			input:      "Erwin Susanto",
			wantPrefix: "erwin.susanto.",
		},
		{
			name:       "punctuation and extra spaces",
			input:      "  Budi   Santoso, S.Kom!  ",
			wantPrefix: "budi.santoso.s.kom.",
		},
		{
			name:       "empty input falls back to user",
			input:      "",
			wantPrefix: "user.",
		},
		{
			name:       "symbols only falls back to user",
			input:      "--- !@# ---",
			wantPrefix: "user.",
		},
		{
			name:       "long name truncates base cleanly",
			input:      "abcdefghijklmnopqrstuvwxyz abcdefghijklmnopqrstuvwxyz",
			wantPrefix: "abcdefghijklmnopqrstuvwxyz.abcde.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FromName(tc.input)
			if !strings.HasPrefix(got, tc.wantPrefix) {
				t.Fatalf("FromName(%q) = %q, want prefix %q", tc.input, got, tc.wantPrefix)
			}
			if !validUsernamePattern.MatchString(got) {
				t.Fatalf("FromName(%q) = %q, does not match pattern %s", tc.input, got, validUsernamePattern)
			}
		})
	}
}

func TestFromNameUniqueSuffix(t *testing.T) {
	first := FromName("Budi Santoso")
	second := FromName("Budi Santoso")
	if first == second {
		t.Fatalf("expected distinct generated usernames for duplicate names, got %q twice", first)
	}
}
