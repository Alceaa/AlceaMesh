package naming

import (
	"path/filepath"
	"strings"
)

func TunnelFromPath(path string) string {
	base := filepath.Base(path)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	base = tidy(strings.Map(sanitize, base))
	if base == "" {
		return "AlceaMesh"
	}
	return base
}

func tidy(value string) string {
	var builder strings.Builder
	previousDash := false
	for _, symbol := range value {
		if symbol == '-' {
			if previousDash || builder.Len() == 0 {
				continue
			}
			previousDash = true
			builder.WriteRune(symbol)
			continue
		}
		previousDash = false
		builder.WriteRune(symbol)
	}
	return strings.TrimRight(builder.String(), "-_")
}

func sanitize(r rune) rune {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		return r
	default:
		return '-'
	}
}
