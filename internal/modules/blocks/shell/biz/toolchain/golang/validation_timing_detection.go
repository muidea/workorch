package golang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const (
	maxTimingDetectionFiles = 32
	maxTimingDetectionBytes = 1 << 20
)

// shellGoSourcesMeasureLatencyDistribution performs deterministic Go AST
// inspection across direct package source files to detect whether the package
// measures elapsed latency distributions in []time.Duration using sub-second
// units (Millisecond/Microsecond/Nanosecond). Fail-closed (false) on any parse
// error or dot-import ambiguity.
func shellGoSourcesMeasureLatencyDistribution(files map[string][]byte) bool {
	if len(files) == 0 || len(files) > maxTimingDetectionFiles {
		return false
	}
	fset := token.NewFileSet()
	var (
		importedTime   bool
		hasDurSlice    bool
		hasElapsedCall bool
		hasSubSecUnit  bool
	)
	for name, src := range files {
		parsed, err := parser.ParseFile(fset, name, src, 0)
		if err != nil || parsed == nil {
			return false
		}
		timeAliases := map[string]bool{}
		for _, imp := range parsed.Imports {
			importPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return false
			}
			if importPath != "time" {
				continue
			}
			alias := "time"
			if imp.Name != nil {
				if imp.Name.Name == "." {
					return false
				}
				if imp.Name.Name == "_" {
					continue
				}
				alias = imp.Name.Name
			}
			timeAliases[alias] = true
			importedTime = true
		}
		if len(timeAliases) == 0 {
			// Check for .Sub(...) calls even if this single file didn't import "time" directly.
			ast.Inspect(parsed, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sub" && len(call.Args) == 1 {
						hasElapsedCall = true
					}
				}
				return true
			})
			continue
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			if n == nil {
				return false
			}
			switch node := n.(type) {
			case *ast.ArrayType:
				if node.Len == nil {
					if sel, ok := node.Elt.(*ast.SelectorExpr); ok {
						if ident, ok := sel.X.(*ast.Ident); ok && timeAliases[ident.Name] && sel.Sel.Name == "Duration" {
							hasDurSlice = true
						}
					}
				}
			case *ast.SelectorExpr:
				if ident, ok := node.X.(*ast.Ident); ok && timeAliases[ident.Name] {
					switch node.Sel.Name {
					case "Millisecond", "Microsecond", "Nanosecond":
						hasSubSecUnit = true
					}
				}
			case *ast.CallExpr:
				if sel, ok := node.Fun.(*ast.SelectorExpr); ok {
					if ident, ok := sel.X.(*ast.Ident); ok && timeAliases[ident.Name] && sel.Sel.Name == "Since" && len(node.Args) == 1 {
						hasElapsedCall = true
					} else if sel.Sel.Name == "Sub" && len(node.Args) == 1 {
						hasElapsedCall = true
					}
				}
			}
			return true
		})
	}
	return importedTime && hasDurSlice && hasElapsedCall && hasSubSecUnit
}

func shellIsolatedPackageMeasuresLatencyDistribution(directory, pkg string) bool {
	pkg = path.Clean(strings.TrimSpace(filepath.ToSlash(pkg)))
	if directory == "" || pkg == "" || pkg == "." || !filepath.IsLocal(pkg) {
		return false
	}
	targetDir := filepath.Join(directory, filepath.FromSlash(pkg))
	info, err := os.Lstat(targetDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return false
	}
	files := make(map[string][]byte)
	var totalBytes int64
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		if len(files) >= maxTimingDetectionFiles {
			return false
		}
		entryInfo, infoErr := entry.Info()
		if infoErr != nil || totalBytes+entryInfo.Size() > maxTimingDetectionBytes {
			return false
		}
		body, readErr := os.ReadFile(filepath.Join(targetDir, entry.Name()))
		if readErr != nil {
			return false
		}
		totalBytes += int64(len(body))
		files[entry.Name()] = body
	}
	return shellGoSourcesMeasureLatencyDistribution(files)
}

func shellReviewSubjectMeasuresLatencyDistribution(subject *rc.RuntimeValidationInputReviewSubject, pkg string) bool {
	pkg = path.Clean(strings.TrimSpace(filepath.ToSlash(pkg)))
	if subject == nil || pkg == "" || pkg == "." || !filepath.IsLocal(pkg) {
		return false
	}
	files := make(map[string][]byte)
	var totalBytes int64
	for _, f := range subject.Files {
		ref := path.Clean(strings.TrimSpace(filepath.ToSlash(f.TargetRef)))
		if path.Dir(ref) != pkg || !strings.HasSuffix(ref, ".go") || f.Content == "" {
			continue
		}
		if len(files) >= maxTimingDetectionFiles || totalBytes+int64(len(f.Content)) > maxTimingDetectionBytes {
			return false
		}
		totalBytes += int64(len(f.Content))
		files[path.Base(ref)] = []byte(f.Content)
	}
	return shellGoSourcesMeasureLatencyDistribution(files)
}
