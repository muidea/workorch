package shell

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go/ast"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const shellGoConjunctiveEntrypointObservationProtocolRef = "shell/go-test-json/conjunctive-package-behavior"
const shellConjunctiveInputContentContractRef = "shell/go-test-input/conjunctive-entrypoint/v1"
const shellConjunctiveReviewScopeContractRef = "shell/go-test-input/conjunctive-package-review/v1"
const shellConjunctiveReviewScopeRequirements = "The supplied files are the complete current requirement input package, including every required native check, all helpers/fixtures and present root module/workspace definitions. Shell runs in this package directory with GOFLAGS=-trimpath and GOWORK=off (locate go.mod via os.Getwd(), never runtime.Caller/CallersFrames; write temp/build outputs only to t.TempDir()) and executes every exact original and supplemental native check in this package conjunctively. A missing, failed, skipped or incomplete member cannot satisfy the requirement. " + shellIsolatedReviewScopeRequirements
const shellConjunctiveInputContentRequirements = "Create exactly targetRef as one Go test file declaring every listed nativeCheckRef with signature func(t *testing.T), once each. All members belong to the same immutable requirement package; do not omit or alias any member. Each source obligation check must assert its own exact criterion and declaration, not substitute the shared CWI criterion or another obligation. Named same-package helpers, types, constants and data-only variables are allowed; no init, TestMain, os.Exit/syscall.Exit, //nolint/#nosec directives, unlisted native Test functions, global initializer calls or closures, nested modules, cgo, imports of other validation packages, or runtime.Caller/CallersFrames. Keep every helper and fixture within this package and the complete review within 16 files and 64 KiB. Tests run from this package directory with GOFLAGS=-trimpath and GOWORK=off: locate go.mod via os.Getwd() and write temp/build files only to t.TempDir(). Exercise actual workspace implementation in-process or run freshly go-built executables inheriting owner GOFLAGS/GOCOVERDIR (owner GOCOVERDIR observes in-process calls or executed built binaries, not build-only or nested go test). Missing dependencies, skips, source markers, test-local substitutes and instrumentation overrides cannot supply proof. Package execution is not full-project build/test proof or an OS sandbox; original full-suite criteria require explicit execution and assertions. Creation, readiness and consistency review grant no execution or acceptance credit."

var shellConjunctiveNativeIdentity = regexp.MustCompile(`^TestWorkOrchCWI_([A-F0-9]{64})_Check_[A-Z0-9_]+_ConjunctiveInput$`)

func shellConjunctiveRequirementIdentity(requirement runtimecontract.RuntimeValidationProofRequirement) string {
	body, _ := json.Marshal(requirement.Normalized())
	digest := sha256.Sum256(append([]byte("shell-conjunctive-requirement/v1\x00"), body...))
	return hex.EncodeToString(digest[:])
}

func shellConjunctiveNativePackage(native string) string {
	match := shellConjunctiveNativeIdentity.FindStringSubmatch(strings.TrimSuffix(native, "_Behavior"))
	if len(match) != 2 {
		return ""
	}
	return "workorch_validation/conjunctive/" + strings.ToLower(match[1])
}

// Required native checks remain exact. Extra native tests are admissible only
// when the selected protocol independently inventories/reviews and executes all
// project sources. Methods are ordinary helpers; init/TestMain can bypass the
// owner runner and remain excluded.
func shellConjunctiveInputDeclarations(file *ast.File, checks []runtimecontract.RuntimeValidationCheckAttestationBinding) bool {
	if shellValidationInputHasBypassDirectiveOrExit(file) {
		return false
	}
	allowAdditionalTests := len(checks) != 0
	for _, check := range checks {
		allowAdditionalTests = allowAdditionalTests && shellProjectMultiFailureProtocol(check.ObservationProtocolRef)
	}
	allowed := make(map[string]bool)
	for _, check := range checks {
		for _, native := range check.NativeCheckRefs() {
			allowed[native] = true
		}
	}
	for _, item := range file.Imports {
		value, err := strconv.Unquote(item.Path.Value)
		if err != nil || value == "C" || strings.HasPrefix(value, ".") || strings.Contains("/"+value+"/", "/workorch_validation/") {
			return false
		}
	}
	for _, declaration := range file.Decls {
		switch item := declaration.(type) {
		case *ast.GenDecl:
			switch item.Tok {
			case token.IMPORT, token.TYPE, token.CONST:
				continue
			case token.VAR:
				pure := true
				ast.Inspect(item, func(node ast.Node) bool {
					switch node.(type) {
					case *ast.CallExpr, *ast.FuncLit:
						pure = false
					}
					return pure
				})
				if pure {
					continue
				}
			}
		case *ast.FuncDecl:
			if item.Recv != nil || (item.Name.Name != "init" && item.Name.Name != "TestMain" &&
				(!shellGoTestName(item.Name.Name) || allowed[item.Name.Name] || allowAdditionalTests)) {
				continue
			}
		}
		return false
	}
	return true
}

// Matches cmd/go native test discovery, including Unicode names. A method or
// Testhelper is not a native test and must not enter the diagnostic inventory.
func shellGoTestName(name string) bool {
	if !strings.HasPrefix(name, "Test") {
		return false
	}
	suffix := strings.TrimPrefix(name, "Test")
	return suffix == "" || !unicode.IsLower([]rune(suffix)[0])
}

func shellValidationInputHasBypassDirectiveOrExit(file *ast.File) bool {
	if file == nil {
		return false
	}
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if shellCommentHasBypassDirective(comment.Text) {
				return true
			}
		}
	}
	aliases, dotPkg := shellValidationInputExitAliases(file)
	if len(aliases) == 0 && dotPkg == "" {
		return false
	}
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		if _, hit := shellNodeExitPackage(node, aliases, dotPkg); hit {
			found = true
		}
		return !found
	})
	return found
}

func shellCommentHasBypassDirective(text string) bool {
	var bodies []string
	trimmed := strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(trimmed, "//"):
		bodies = append(bodies, strings.TrimSpace(strings.TrimPrefix(trimmed, "//")))
	case strings.HasPrefix(trimmed, "/*"):
		inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, "/*"), "*/")
		for _, line := range strings.Split(inner, "\n") {
			bodies = append(bodies, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "*")))
		}
	default:
		return false
	}
	for _, body := range bodies {
		lower := strings.ToLower(body)
		if lower == "nolint" ||
			strings.HasPrefix(lower, "nolint:") ||
			strings.HasPrefix(lower, "nolint ") ||
			strings.HasPrefix(lower, "nolint\t") ||
			shellContainsNosecDirective(lower) {
			return true
		}
	}
	return false
}

func shellContainsNosecDirective(lower string) bool {
	for offset := 0; offset < len(lower); {
		idx := strings.Index(lower[offset:], "#nosec")
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len("#nosec")
		beforeOK := start == 0 || !isShellDirectiveIdentChar(lower[start-1])
		afterOK := end == len(lower) || !isShellDirectiveIdentChar(lower[end])
		if beforeOK && afterOK {
			return true
		}
		offset = end
	}
	return false
}

func isShellDirectiveIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_'
}

func shellValidationInputExitAliases(file *ast.File) (aliases map[string]string, dotPkg string) {
	if file == nil {
		return nil, ""
	}
	aliases = map[string]string{}
	for _, item := range file.Imports {
		importPath, err := strconv.Unquote(item.Path.Value)
		if err != nil || (importPath != "os" && importPath != "syscall") {
			continue
		}
		if item.Name == nil {
			aliases[importPath] = importPath
		} else if item.Name.Name == "." {
			dotPkg = importPath
		} else if item.Name.Name != "_" {
			aliases[item.Name.Name] = importPath
		}
	}
	return aliases, dotPkg
}

func shellNodeExitPackage(node ast.Node, aliases map[string]string, dotPkg string) (string, bool) {
	if node == nil {
		return "", false
	}
	switch fn := node.(type) {
	case *ast.SelectorExpr:
		if fn.Sel != nil && fn.Sel.Name == "Exit" {
			if base, ok := fn.X.(*ast.Ident); ok && base.Obj == nil {
				if pkgName, ok := aliases[base.Name]; ok {
					return pkgName, true
				}
			}
		}
	case *ast.Ident:
		if dotPkg != "" && fn.Obj == nil && fn.Name == "Exit" {
			return dotPkg, true
		}
	}
	return "", false
}

func shellCallExprExitPackage(call *ast.CallExpr, aliases map[string]string, dotPkg string) (string, bool) {
	if call == nil {
		return "", false
	}
	return shellNodeExitPackage(call.Fun, aliases, dotPkg)
}
