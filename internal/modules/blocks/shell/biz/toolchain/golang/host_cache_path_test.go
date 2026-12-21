package golang

import (
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedValidationHostCachePathFallbackAndOptOut(t *testing.T) {
	if got := hostCachePath("off", "/host/home", filepath.Join(".cache", "go-build")); got != "" {
		t.Fatalf("hostCachePath(off) = %q, want empty", got)
	}
	if got := hostCachePath("", "/host/home", filepath.Join(".cache", "go-build")); got != filepath.Join("/host/home", ".cache", "go-build") {
		t.Fatalf("hostCachePath(hostHome) = %q", got)
	}
	if got := hostCachePath("/custom/go-build", "/host/home", filepath.Join(".cache", "go-build")); got != "/custom/go-build" {
		t.Fatalf("hostCachePath(explicit) = %q", got)
	}
	if current, err := user.Current(); err == nil && strings.TrimSpace(current.HomeDir) != "" {
		want := filepath.Join(strings.TrimSpace(current.HomeDir), ".cache", "go-build")
		if got := hostCachePath("", "", filepath.Join(".cache", "go-build")); got != want {
			t.Fatalf("hostCachePath(empty) = %q, want %q", got, want)
		}
	}
}
