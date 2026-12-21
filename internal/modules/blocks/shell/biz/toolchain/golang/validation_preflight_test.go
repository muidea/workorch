package golang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateGoTestValidationPreflightMissingTests(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/test\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := validateGoTestValidationPreflight(dir, []string{"test", "./...", "-run", "TestHealthz"})
	if err == nil || !strings.Contains(err.Error(), "no *_test.go files found") {
		t.Fatalf("expected missing test preflight error, got %v", err)
	}
}

func TestValidateGoTestValidationPreflightWithTests(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/test\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte("package main\nimport \"testing\"\nfunc TestHealthz(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateGoTestValidationPreflight(dir, []string{"test", "./...", "-run", "TestHealthz"}); err != nil {
		t.Fatalf("expected preflight pass, got %v", err)
	}
}

func TestValidateGoTestValidationPreflightRejectsTestsWithoutGoModule(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte("package main\nimport \"testing\"\nfunc TestHealthz(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := validateGoTestValidationPreflight(dir, []string{"test", "-v", "./..."})
	if err == nil || !strings.Contains(err.Error(), "root go.mod not found") {
		t.Fatalf("expected missing go.mod preflight error, got %v", err)
	}
}

func TestValidateGoTestPackageTargetsAcceptsExistingNestedRecursivePattern(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "lsp-mcp-server"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := validateGoTestPackageTargets(dir, []string{"test", "./lsp-mcp-server/..."}); err != nil {
		t.Fatalf("existing nested recursive package pattern rejected: %v", err)
	}
	if err := validateGoTestPackageTargets(dir, []string{"test", "./lsp-mcp-server/.../adapter"}); err != nil {
		t.Fatalf("existing nested wildcard package pattern rejected: %v", err)
	}
}

func TestValidateGoTestPackageTargetsRejectsMissingNestedRecursivePattern(t *testing.T) {
	dir := t.TempDir()
	err := validateGoTestPackageTargets(dir, []string{"test", "./missing/..."})
	if err == nil || !strings.Contains(err.Error(), `package target "./missing/..." does not exist`) {
		t.Fatalf("expected missing nested recursive package pattern, got %v", err)
	}
}
