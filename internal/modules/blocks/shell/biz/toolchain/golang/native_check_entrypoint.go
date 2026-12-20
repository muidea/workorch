package golang

import (
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
)

// A native test may execute delivery binaries. Re-entering its own test binary
// must go through the owner channel: shared stdout has no recoverable native
// source identity. This is a method/structure constraint, not a semantic
// judgment about the original criterion or an execution failure.
func shellNativeUnmanagedSelfExecution(file *ast.File) bool {
	aliases := map[string]bool{}
	for _, im := range file.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if p == "os" {
			name := "os"
			if im.Name != nil {
				name = im.Name.Name
			}
			aliases[name] = true
		}
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Executable" {
				if base, ok := sel.X.(*ast.Ident); ok && base.Obj == nil && aliases[base.Name] {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// Shell executes managed Go checks with GOFLAGS=-trimpath from the package
// working directory; runtime.Caller/CallersFrames resolve module-relative paths
// rather than workspace filesystem locations. This guards validation harness
// inputs only and is not a semantic judgment about user assertions or failures.
func shellNativeTrimpathCallerPath(file *ast.File) bool {
	aliases := map[string]bool{}
	dotImport := false
	for _, im := range file.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if p != "runtime" {
			continue
		}
		if im.Name == nil {
			aliases["runtime"] = true
		} else if im.Name.Name == "." {
			dotImport = true
		} else if im.Name.Name != "_" {
			aliases[im.Name.Name] = true
		}
	}
	if len(aliases) == 0 && !dotImport {
		return false
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return !found
		}
		switch fn := call.Fun.(type) {
		case *ast.SelectorExpr:
			if fn.Sel.Name == "Caller" || fn.Sel.Name == "CallersFrames" {
				if base, ok := fn.X.(*ast.Ident); ok && base.Obj == nil && aliases[base.Name] {
					found = true
				}
			}
		case *ast.Ident:
			if dotImport && fn.Obj == nil && (fn.Name == "Caller" || fn.Name == "CallersFrames") {
				found = true
			}
		}
		return !found
	})
	return found
}

// Entrypoint review observes existing input bytes under the declared scope;
// it does not rewrite them or infer assertion semantics.
// Reachable testing.T assertions still use the shared bounded native walker.
func shellEntrypointSupplementDeclarations(file *ast.File, native string) bool {
	if shellValidationInputHasBypassDirectiveOrExit(file) {
		return false
	}
	for _, decl := range file.Decls {
		switch item := decl.(type) {
		case *ast.GenDecl:
			switch item.Tok {
			case token.IMPORT, token.TYPE, token.CONST:
				continue
			case token.VAR:
				pure := true
				ast.Inspect(item, func(n ast.Node) bool {
					switch n.(type) {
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
			if item.Recv == nil && item.Name.Name != "init" && item.Name.Name != "TestMain" &&
				(!strings.HasPrefix(item.Name.Name, "Test") || item.Name.Name == native) {
				continue
			}
		}
		return false
	}
	return true
}

func shellNativeRunnerOverride(file *ast.File) bool {
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && (fn.Name.Name == "init" || fn.Name.Name == "TestMain") {
			return true
		}
	}
	return false
}

// A test function may isolate a top-level Test* through WORKORCH_NATIVE_SOURCE_RUNNER,
// but calling or checking the native source channel inside t.Run(...) sends a
// slash-qualified subtest name that the runner deterministically rejects with 125.
func shellNativeChannelSubtestInvalidFile(file *ast.File) bool {
	if file == nil {
		return false
	}
	return len(shellNativeChannelSubtestInvalidPackage(map[string]*ast.File{"single_test.go": file})) > 0
}

func shellNativeChannelSubtestInvalidPackage(files map[string]*ast.File) []string {
	if len(files) == 0 {
		return nil
	}
	type pkgFuncInfo struct {
		ref          string
		pkgKey       string
		testingAlias string
		osAliases    map[string]bool
		execAliases  map[string]bool
		decl         *ast.FuncDecl
		usesChannel  bool
	}
	byPkgAndName := make(map[string]*pkgFuncInfo)
	allFuncs := make([]*pkgFuncInfo, 0, len(files)*4)

	for ref, file := range files {
		if file == nil || file.Name == nil {
			continue
		}
		pkgKey := strings.ReplaceAll(filepath.Dir(ref), "\\", "/") + "\x00" + file.Name.Name
		testingAlias := ""
		osAliases := map[string]bool{}
		execAliases := map[string]bool{}
		for _, im := range file.Imports {
			p, err := strconv.Unquote(im.Path.Value)
			if err != nil {
				continue
			}
			alias := ""
			if im.Name != nil {
				alias = im.Name.Name
			}
			switch p {
			case "testing":
				if alias == "" {
					alias = "testing"
				}
				testingAlias = alias
			case "os":
				if alias == "" {
					alias = "os"
				}
				if alias != "_" && alias != "." {
					osAliases[alias] = true
				}
			case "os/exec":
				if alias == "" {
					alias = "exec"
				}
				if alias != "_" && alias != "." {
					execAliases[alias] = true
				}
			}
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Name == nil {
				continue
			}
			info := &pkgFuncInfo{
				ref:          ref,
				pkgKey:       pkgKey,
				testingAlias: testingAlias,
				osAliases:    osAliases,
				execAliases:  execAliases,
				decl:         fn,
			}
			info.usesChannel = shellNodeDirectlyUsesNativeChannel(fn.Body, osAliases)
			allFuncs = append(allFuncs, info)
			if fn.Recv == nil {
				key := pkgKey + "\x00" + fn.Name.Name
				if _, dup := byPkgAndName[key]; !dup {
					byPkgAndName[key] = info
				}
			}
		}
	}

	// Bounded fixed-point propagation so package-local helpers calling
	// WORKORCH_NATIVE_SOURCE_RUNNER / CHILD are flagged when invoked in t.Run.
	for step := 0; step < maxNativeCheckCallDepth; step++ {
		changed := false
		for _, info := range allFuncs {
			if info.usesChannel {
				continue
			}
			ast.Inspect(info.decl.Body, func(n ast.Node) bool {
				if info.usesChannel || n == nil {
					return false
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if callee, ok := call.Fun.(*ast.Ident); ok && (callee.Obj == nil || callee.Obj.Kind == ast.Fun) {
					if target := byPkgAndName[info.pkgKey+"\x00"+callee.Name]; target != nil && target.usesChannel {
						info.usesChannel = true
						changed = true
						return false
					}
				}
				return true
			})
		}
		if !changed {
			break
		}
	}

	offendingMap := make(map[string]bool)
	for _, info := range allFuncs {
		if shellFuncPassesSubtestToRunner(info.decl.Body, info.osAliases, info.execAliases) {
			offendingMap[info.ref] = true
			continue
		}
		boundT := make(map[*ast.Object]bool)
		for _, param := range nativeCheckHelperTestingParameters(info.decl.Type, info.testingAlias) {
			if param.ident != nil && param.ident.Obj != nil && param.kind == nativeCheckParamT {
				boundT[param.ident.Obj] = true
			}
		}
		if info.testingAlias != "" {
			ast.Inspect(info.decl.Body, func(n ast.Node) bool {
				if n == nil {
					return false
				}
				if lit, ok := n.(*ast.FuncLit); ok && lit.Type != nil {
					for _, param := range nativeCheckHelperTestingParameters(lit.Type, info.testingAlias) {
						if param.ident != nil && param.ident.Obj != nil && param.kind == nativeCheckParamT {
							boundT[param.ident.Obj] = true
						}
					}
				}
				return true
			})
		}
		if len(boundT) == 0 {
			continue
		}
		var inspectSubtestBody func(body *ast.BlockStmt, osAliases map[string]bool, visiting map[*ast.FuncDecl]bool) bool
		inspectSubtestBody = func(body *ast.BlockStmt, osAliases map[string]bool, visiting map[*ast.FuncDecl]bool) bool {
			if body == nil {
				return false
			}
			if shellNodeDirectlyUsesNativeChannel(body, osAliases) {
				return true
			}
			bad := false
			ast.Inspect(body, func(n ast.Node) bool {
				if bad || n == nil {
					return false
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if callee, ok := call.Fun.(*ast.Ident); ok && (callee.Obj == nil || callee.Obj.Kind == ast.Fun) {
					if target := byPkgAndName[info.pkgKey+"\x00"+callee.Name]; target != nil && target.usesChannel {
						bad = true
						return false
					}
				}
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" && len(call.Args) == 2 {
					if cbIdent, ok := call.Args[1].(*ast.Ident); ok && (cbIdent.Obj == nil || cbIdent.Obj.Kind == ast.Fun) {
						if target := byPkgAndName[info.pkgKey+"\x00"+cbIdent.Name]; target != nil && !visiting[target.decl] {
							if target.usesChannel {
								bad = true
								return false
							}
							visiting[target.decl] = true
							if inspectSubtestBody(target.decl.Body, target.osAliases, visiting) {
								bad = true
								return false
							}
						}
					}
				}
				return true
			})
			return bad
		}

		ast.Inspect(info.decl.Body, func(n ast.Node) bool {
			if offendingMap[info.ref] || n == nil {
				return false
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Run" || len(call.Args) != 2 {
				return true
			}
			recv, ok := sel.X.(*ast.Ident)
			if !ok || recv.Obj == nil || !boundT[recv.Obj] {
				return true
			}
			switch cb := call.Args[1].(type) {
			case *ast.FuncLit:
				if inspectSubtestBody(cb.Body, info.osAliases, map[*ast.FuncDecl]bool{info.decl: true}) {
					offendingMap[info.ref] = true
					return false
				}
			case *ast.Ident:
				if cb.Obj == nil || cb.Obj.Kind == ast.Fun {
					if target := byPkgAndName[info.pkgKey+"\x00"+cb.Name]; target != nil {
						if target.usesChannel || inspectSubtestBody(target.decl.Body, target.osAliases, map[*ast.FuncDecl]bool{info.decl: true, target.decl: true}) {
							offendingMap[info.ref] = true
							return false
						}
					}
				}
			}
			return true
		})
	}
	if len(offendingMap) == 0 {
		return nil
	}
	var refs []string
	for ref := range offendingMap {
		refs = append(refs, ref)
	}
	return toolchain.NormalizeStrings(refs)
}

func shellNativeEnvVarFromCall(call *ast.CallExpr, osAliases map[string]bool) (string, bool) {
	if call == nil || len(call.Args) != 1 || len(osAliases) == 0 {
		return "", false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "Getenv" && sel.Sel.Name != "LookupEnv") {
		return "", false
	}
	recv, ok := sel.X.(*ast.Ident)
	if !ok || recv.Obj != nil || !osAliases[recv.Name] {
		return "", false
	}
	lit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	if val == shellNativeRunnerEnv || val == shellNativeChildEnv {
		return val, true
	}
	return "", false
}

func shellNodeDirectlyUsesNativeChannel(node ast.Node, osAliases map[string]bool) bool {
	if node == nil || len(osAliases) == 0 {
		return false
	}
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if _, hit := shellNativeEnvVarFromCall(call, osAliases); hit {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func shellFuncPassesSubtestToRunner(body *ast.BlockStmt, osAliases, execAliases map[string]bool) bool {
	if body == nil || len(osAliases) == 0 || len(execAliases) == 0 {
		return false
	}
	runnerVars := make(map[*ast.Object]bool)
	exprReadsRunner := func(expr ast.Expr) bool {
		if expr == nil {
			return false
		}
		if call, ok := expr.(*ast.CallExpr); ok {
			if envName, hit := shellNativeEnvVarFromCall(call, osAliases); hit && envName == shellNativeRunnerEnv {
				return true
			}
		}
		if id, ok := expr.(*ast.Ident); ok && id.Obj != nil && runnerVars[id.Obj] {
			return true
		}
		return false
	}
	bad := false
	ast.Inspect(body, func(n ast.Node) bool {
		if bad || n == nil {
			return false
		}
		switch node := n.(type) {
		case *ast.AssignStmt:
			if len(node.Rhs) == 1 && len(node.Lhs) >= 1 {
				if call, ok := node.Rhs[0].(*ast.CallExpr); ok {
					if envName, hit := shellNativeEnvVarFromCall(call, osAliases); hit && envName == shellNativeRunnerEnv {
						if id, ok := node.Lhs[0].(*ast.Ident); ok && id.Obj != nil {
							runnerVars[id.Obj] = true
						}
					}
				}
			}
		case *ast.ValueSpec:
			if len(node.Values) == 1 && len(node.Names) >= 1 {
				if call, ok := node.Values[0].(*ast.CallExpr); ok {
					if envName, hit := shellNativeEnvVarFromCall(call, osAliases); hit && envName == shellNativeRunnerEnv {
						if node.Names[0] != nil && node.Names[0].Obj != nil {
							runnerVars[node.Names[0].Obj] = true
						}
					}
				}
			}
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Obj != nil || !execAliases[pkg.Name] {
				return true
			}
			cmdIdx := -1
			if sel.Sel.Name == "Command" {
				cmdIdx = 0
			} else if sel.Sel.Name == "CommandContext" {
				cmdIdx = 1
			}
			if cmdIdx >= 0 && len(node.Args) > cmdIdx+1 && exprReadsRunner(node.Args[cmdIdx]) {
				if argLit, ok := node.Args[cmdIdx+1].(*ast.BasicLit); ok && argLit.Kind == token.STRING {
					if val, err := strconv.Unquote(argLit.Value); err == nil && strings.Contains(val, "/") {
						bad = true
						return false
					}
				}
			}
		}
		return true
	})
	return bad
}
