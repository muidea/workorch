package modules

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

var componentContractVerifiedPattern = regexp.MustCompile(`(?m)^Last Verified: \d{4}-\d{2}-\d{2}$`)
var componentContractHeadingPattern = regexp.MustCompile(`(?m)^## [^\r\n]+$`)
var componentContractTestNamePattern = regexp.MustCompile(`(?:^|[^\p{L}\p{Nd}_])(Test[\p{L}\p{Nd}_]+)`)
var componentContractLinkPattern = regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)

var componentContractHeadings = []string{
	"## 功能范围与边界",
	"## 组件交互及合同",
	"## 不变量与非职责",
	"## 能力验收",
}

// The executable registration baseline must be available in a clean checkout.
// Local design documents under docs/ are deliberately not versioned inputs.
var componentContractInventory = []string{
	"internal/initiators/workorchruntime",
	"internal/modules/application/workorchd",
	"internal/modules/blocks/catalog",
	"internal/modules/blocks/eventstream",
	"internal/modules/blocks/file",
	"internal/modules/blocks/git",
	"internal/modules/blocks/llm",
	"internal/modules/blocks/mcp",
	"internal/modules/blocks/result",
	"internal/modules/blocks/run",
	"internal/modules/blocks/shell",
	"internal/modules/blocks/ssh",
	"internal/modules/blocks/web",
	"internal/modules/kernel/governance",
	"internal/modules/kernel/orchestrator",
	"internal/modules/kernel/workspace",
}

func TestComponentContractMatrixCoversRegisteredComponents(t *testing.T) {
	root := findRepoRoot(t)
	testSymbols := repositoryTestSymbols(t, root)

	registered := registeredComponentDirs(t, root)
	if !slices.Equal(registered, componentContractInventory) {
		t.Fatalf("registered components = %q, want executable baseline %q", registered, componentContractInventory)
	}
	if len(registered) != 16 {
		t.Fatalf("registered component count = %d, want current 16-unit baseline", len(registered))
	}
	var initiators, modules, blocks int
	for _, rel := range registered {
		switch {
		case strings.HasPrefix(rel, "internal/initiators/"):
			initiators++
		case strings.HasPrefix(rel, "internal/modules/blocks/"):
			blocks++
		default:
			modules++
		}
		readmeRel := rel + "/readme.md"
		readmePath := filepath.Join(root, filepath.FromSlash(readmeRel))
		readmeBytes, err := os.ReadFile(readmePath)
		if err != nil {
			t.Fatalf("registered component %s has no readable contract: %v", rel, err)
		}
		assertComponentContractShape(t, root, readmeRel, string(readmeBytes), testSymbols)
	}
	if initiators != 1 || modules != 4 || blocks != 11 {
		t.Fatalf("registered unit classification = %d initiator, %d modules, %d blocks; want 1/4/11", initiators, modules, blocks)
	}
}

func assertComponentContractShape(t *testing.T, root, readmeRel, contract string, testSymbols map[string]struct{}) {
	t.Helper()
	for _, metadata := range []string{"Status: active", "Type:"} {
		if !strings.Contains(contract, metadata) {
			t.Errorf("component contract %s is missing metadata %q", readmeRel, metadata)
		}
	}
	if !componentContractVerifiedPattern.MatchString(contract) {
		t.Errorf("component contract %s has no canonical Last Verified date", readmeRel)
	}
	for _, heading := range componentContractHeadings {
		if count := strings.Count(contract, heading); count != 1 {
			t.Errorf("component contract %s heading %q count = %d, want 1", readmeRel, heading, count)
		}
	}
	headings := componentContractHeadingPattern.FindAllString(contract, -1)
	if len(headings) != len(componentContractHeadings) {
		t.Errorf("component contract %s top-level headings = %q, want only canonical four", readmeRel, headings)
	} else {
		for index, heading := range componentContractHeadings {
			if headings[index] != heading {
				t.Errorf("component contract %s heading[%d] = %q, want %q", readmeRel, index, headings[index], heading)
			}
		}
	}
	for _, noise := range []string{
		"## 收口结论",
		"## 当前验证结论",
		"## 扩展准入条件",
		"当前没有已知的本地可执行合同或测试缺口",
		"当前没有与本合同对应的已知可执行缺口",
		"- [x]",
	} {
		if strings.Contains(contract, noise) {
			t.Errorf("component contract %s retains non-normative progress noise %q", readmeRel, noise)
		}
	}
	testNames := componentContractTestReferences(contract)
	if !strings.Contains(contract, "_test.go") && !strings.Contains(contract, "make verify-") && len(testNames) == 0 {
		t.Errorf("component contract %s does not map acceptance to executable evidence", readmeRel)
	}
	for _, testName := range testNames {
		if _, found := testSymbols[testName]; !found {
			t.Errorf("component contract %s cites missing test %s", readmeRel, testName)
		}
	}
	for _, match := range componentContractLinkPattern.FindAllStringSubmatch(contract, -1) {
		target := strings.TrimSpace(strings.SplitN(match[1], "#", 2)[0])
		if target == "" || strings.Contains(target, "://") {
			continue
		}
		resolved := filepath.Clean(filepath.Join(root, filepath.Dir(readmeRel), filepath.FromSlash(target)))
		if componentContractLocalDocsUnavailable(root, resolved) {
			continue // Local docs are optional; source/test links remain required.
		}
		if _, err := os.Stat(resolved); err != nil {
			t.Errorf("component contract %s links missing local target %q: %v", readmeRel, target, err)
		}
	}
}

// Match Go's test-name rule: the first rune after Test must not be lowercase.
// The standalone word Test in prose is not a reference to a named regression.
func componentContractNativeTestName(name string) bool {
	if !strings.HasPrefix(name, "Test") {
		return false
	}
	if name == "Test" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(name[len("Test"):])
	return !unicode.IsLower(r)
}

func componentContractTestReferences(contract string) []string {
	var names []string
	for _, match := range componentContractTestNamePattern.FindAllStringSubmatch(contract, -1) {
		if componentContractNativeTestName(match[1]) {
			names = append(names, match[1])
		}
	}
	return names
}

func componentContractLocalDocsUnavailable(root, resolved string) bool {
	docs := filepath.Join(root, "docs")
	relative, err := filepath.Rel(docs, resolved)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false
	}
	_, err = os.Stat(docs)
	return os.IsNotExist(err)
}

func TestComponentContractLocalDocsAreOptionalOnlyOutsideSource(t *testing.T) {
	root := t.TempDir()
	doc := filepath.Join(root, "docs", "design.md")
	if !componentContractLocalDocsUnavailable(root, doc) {
		t.Fatal("clean checkout without local docs must retain executable checks")
	}
	for _, path := range []string{filepath.Join(root, "internal", "owner.go"), filepath.Join(root, "docs-other", "design.md")} {
		if componentContractLocalDocsUnavailable(root, path) {
			t.Fatal("missing source or adjacent path was treated as optional documentation")
		}
	}
	if err := os.Mkdir(filepath.Join(root, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	if componentContractLocalDocsUnavailable(root, doc) {
		t.Fatal("present local documentation must still have its links checked")
	}
}

func TestComponentContractTestReferencesUseNativeNamesAndDeclarations(t *testing.T) {
	contract := "native Test and Testhelper/Testδ are examples; TestCurrent, Test_Regression, Test42, TestΔ, TestMissing_Symbol; prefixTestHidden"
	want := []string{"TestCurrent", "Test_Regression", "Test42", "TestΔ", "TestMissing_Symbol"}
	if got := componentContractTestReferences(contract); !slices.Equal(got, want) {
		t.Fatalf("native test references = %q, want %q", got, want)
	}
	root := t.TempDir()
	directory := filepath.Join(root, "internal", "fixture")
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	// Comments, string examples, helper names and methods must not manufacture
	// executable evidence for a component contract. Unknown native references
	// remain references and must still fail the existing membership gate.
	const source = `package fixture
import "testing"
// func TestCommented(t *testing.T) {}
const example = "func TestQuoted(t *testing.T) {}"
func Test(t *testing.T) {}
func TestCurrent(t *testing.T) {}
func Test_Regression(t *testing.T) {}
func Test42(t *testing.T) {}
func TestΔ(t *testing.T) {}
func Testhelper(t *testing.T) {}
func Testδ(t *testing.T) {}
type receiver struct{}
func (receiver) TestMethod(t *testing.T) {}
`
	if err := os.WriteFile(filepath.Join(directory, "fixture_test.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"testdata", ".hidden", "_hidden"} {
		ignored := filepath.Join(directory, name)
		if err := os.Mkdir(ignored, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ignored, "example_test.go"), []byte("invalid Go fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{".ignored_test.go", "_ignored_test.go"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("invalid Go fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	symbols := repositoryTestSymbols(t, root)
	var actual []string
	for name := range symbols {
		actual = append(actual, name)
	}
	sort.Strings(actual)
	expected := []string{"Test", "Test42", "TestCurrent", "Test_Regression", "TestΔ"}
	if !slices.Equal(actual, expected) {
		t.Fatalf("declared native tests = %q, want %q", actual, expected)
	}
	if _, found := symbols[want[len(want)-1]]; found {
		t.Fatal("missing native test reference gained executable evidence")
	}
}

func repositoryTestSymbols(t *testing.T, root string) map[string]struct{} {
	t.Helper()
	ret := map[string]struct{}{}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := entry.Name()
		if entry.IsDir() {
			if name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || !strings.HasSuffix(name, "_test.go") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, content, 0)
		if err != nil {
			return err
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if ok && function.Recv == nil && componentContractNativeTestName(function.Name.Name) {
				ret[function.Name.Name] = struct{}{}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("inventory repository test symbols: %v", err)
	}
	return ret
}

func registeredComponentDirs(t *testing.T, root string) []string {
	t.Helper()

	var dirs []string
	for _, base := range []string{"internal/initiators", "internal/modules"} {
		err := filepath.WalkDir(filepath.Join(root, base), func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			if entry.Name() != "module.go" {
				return nil
			}
			rel, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return err
			}
			dirs = append(dirs, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", base, err)
		}
	}

	sort.Strings(dirs)
	return dirs
}

func findRepoRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		next := filepath.Dir(dir)
		if next == dir {
			t.Fatalf("go.mod not found from %s", dir)
		}
		dir = next
	}
}

func TestReadViewContractsAndIsolation(t *testing.T) {
	root := findRepoRoot(t)
	readViewsPath := filepath.Join(root, filepath.FromSlash("internal/pkg/workorchprojectioncontract/read_views.go"))
	readViewFile, err := parser.ParseFile(token.NewFileSet(), readViewsPath, nil, 0)
	if err != nil {
		t.Fatalf("parse read_views.go: %v", err)
	}
	expectedReadViews := []string{
		"EventStreamReadView",
		"ResultReadView",
		"RunReadView",
		"CatalogReadView",
		"GovernanceReadView",
		"OrchestratorReadView",
		"WorkspaceReadView",
		"ApplicationReadView",
	}
	var foundReadViews []string
	for _, decl := range readViewFile.Decls {
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range genDecl.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok || !strings.HasSuffix(typeSpec.Name.Name, "ReadView") {
				continue
			}
			iface, ok := typeSpec.Type.(*ast.InterfaceType)
			if !ok {
				t.Fatalf("%s must be an interface", typeSpec.Name.Name)
			}
			foundReadViews = append(foundReadViews, typeSpec.Name.Name)
			for _, field := range iface.Methods.List {
				fnType, ok := field.Type.(*ast.FuncType)
				if !ok {
					t.Fatalf("%s embeds non-method field %v", typeSpec.Name.Name, field.Type)
				}
				for _, methodIdent := range field.Names {
					name := methodIdent.Name
					if !hasAllowedReadViewMethodPrefix(name) {
						t.Fatalf("%s.%s must be read-only (Get/List/Search/Read prefix)", typeSpec.Name.Name, name)
					}
					assertTypedReadViewFieldList(t, typeSpec.Name.Name+"."+name+".params", fnType.Params)
					assertTypedReadViewFieldList(t, typeSpec.Name.Name+"."+name+".results", fnType.Results)
				}
			}
		}
	}
	sort.Strings(foundReadViews)
	wantSorted := slices.Clone(expectedReadViews)
	sort.Strings(wantSorted)
	if !slices.Equal(foundReadViews, wantSorted) {
		t.Fatalf("*ReadView interfaces = %q, want %q", foundReadViews, wantSorted)
	}

	const depsImportPath = "github.com/muidea/workorch/internal/pkg/workorchdeps"
	err = filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := entry.Name()
		if entry.IsDir() {
			if name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || !strings.HasSuffix(name, ".go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		relSlash := filepath.ToSlash(rel)
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if parseErr != nil {
			return parseErr
		}
		isTestFile := strings.HasSuffix(name, "_test.go")
		inProjectionOrDeps := !isTestFile && (strings.HasPrefix(relSlash, "internal/pkg/workorchprojectioncontract/") ||
			strings.HasPrefix(relSlash, "internal/pkg/workorchdeps/"))
		var depsAliases []string
		for _, imp := range parsed.Imports {
			importPath := strings.Trim(imp.Path.Value, `"`)
			if inProjectionOrDeps && strings.Contains(importPath, "/internal/modules/") {
				t.Errorf("%s imports internal/modules package %s", relSlash, importPath)
			}
			if importPath == depsImportPath {
				alias := "workorchdeps"
				if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
					alias = imp.Name.Name
				}
				depsAliases = append(depsAliases, alias)
			}
		}
		if isTestFile || len(depsAliases) == 0 || strings.HasPrefix(relSlash, "internal/pkg/workorchdeps/") {
			return nil
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			sel, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			recv, ok := sel.X.(*ast.Ident)
			if !ok || !slices.Contains(depsAliases, recv.Name) {
				return true
			}
			symbol := sel.Sel.Name
			if symbol == "ResolveApplicationReadView" {
				if !strings.HasPrefix(relSlash, "internal/services/workorch/") {
					t.Errorf("%s resolves ApplicationReadView outside internal/services/workorch/", relSlash)
				}
				return true
			}
			if symbol == "ResolveDisplayReadViews" || (strings.HasPrefix(symbol, "Resolve") && strings.HasSuffix(symbol, "ReadView")) {
				if !strings.HasPrefix(relSlash, "internal/modules/application/workorchd/") {
					t.Errorf("%s resolves %s outside internal/modules/application/workorchd/", relSlash, symbol)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal for ReadView isolation: %v", err)
	}
}

func hasAllowedReadViewMethodPrefix(name string) bool {
	for _, prefix := range []string{"Get", "List", "Search", "Read"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func assertTypedReadViewFieldList(t *testing.T, label string, fields *ast.FieldList) {
	t.Helper()
	if fields == nil {
		return
	}
	for _, field := range fields.List {
		ast.Inspect(field.Type, func(node ast.Node) bool {
			switch typed := node.(type) {
			case *ast.Ident:
				if typed.Name == "any" {
					t.Errorf("%s contains untyped any", label)
				}
			case *ast.InterfaceType:
				t.Errorf("%s contains interface{}", label)
			case *ast.MapType:
				keyIdent, ok := typed.Key.(*ast.Ident)
				valIdent, valOK := typed.Value.(*ast.Ident)
				if ok && keyIdent.Name == "string" && valOK && valIdent.Name == "any" {
					t.Errorf("%s contains map[string]any", label)
				}
			}
			return true
		})
	}
}
