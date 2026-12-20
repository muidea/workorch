package web

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

func boundedInt(value int, fallback int, max int) int {
	if value <= 0 {
		value = fallback
	}
	if max > 0 && value > max {
		value = max
	}
	return value
}

func boundedInt64(value int64, fallback int64, max int64) int64 {
	if value <= 0 {
		value = fallback
	}
	if max > 0 && value > max {
		value = max
	}
	return value
}

func minPositive(value int, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func minPositive64(value int64, fallback int64) int64 {
	if value > 0 {
		return value
	}
	return fallback
}

func stableHash(parts ...string) string {
	hash := sha256.New()
	for _, part := range parts {
		_, _ = hash.Write([]byte(part))
		_, _ = hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func uniqueStrings(input []string) []string {
	seen := map[string]struct{}{}
	ret := make([]string, 0, len(input))
	for _, item := range input {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		ret = append(ret, item)
	}
	return ret
}
