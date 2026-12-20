package contextregistrycore

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

func GenerateContextID(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err == nil {
		if prefix == "" {
			return hex.EncodeToString(raw[:])
		}
		return prefix + "-" + hex.EncodeToString(raw[:])
	}
	if prefix == "" {
		return fmt.Sprintf("%d", time.Now().UTC().UnixNano())
	}
	return fmt.Sprintf("%s-%d", prefix, time.Now().UTC().UnixNano())
}

func CloneStrings(input []string) []string {
	return slices.Clone(input)
}

func CloneMap(input map[string]any) map[string]any {
	return maps.Clone(input)
}

func CloneFloats(input []float64) []float64 {
	return slices.Clone(input)
}

func CloneStringMap(input map[string]string) map[string]string {
	return maps.Clone(input)
}
