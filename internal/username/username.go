package username

import (
	"crypto/rand"
	"strings"
)

const maxBaseLength = 32

// FromName normalizes an employee name into a lowercase dot-separated username
// with a short random suffix to avoid sys_users.username collisions.
// shortcut: appends 6 random base32 chars instead of querying DB for collisions; switch to DB suffix check if sequential numbers are required.
func FromName(name string) string {
	var b strings.Builder
	prevDot := false

	for _, r := range strings.ToLower(name) {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlphaNum {
			b.WriteRune(r)
			prevDot = false
			continue
		}
		if b.Len() > 0 && !prevDot {
			b.WriteByte('.')
			prevDot = true
		}
	}

	base := strings.TrimRight(b.String(), ".")
	if len(base) > maxBaseLength {
		base = strings.TrimRight(base[:maxBaseLength], ".")
	}
	if base == "" {
		base = "user"
	}

	return base + "." + strings.ToLower(rand.Text()[:6])
}
