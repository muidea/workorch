//go:build ignore

// Development-only AST code generator for zero-reflection Clone / Equal / CanonicalHash
// methods on annotated contract DTOs.
//
// Annotate structs with `//workorch:gen value_ops` to include them.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

const moduleImportPrefix = "github.com/muidea/workorch/"

const (
	opClone uint8 = 1 << iota
	opEqual
	opHash
	opAll = opClone | opEqual | opHash
)

type delegateMethodSet struct {
	cloneRaw bool
	clone    bool
	equalRaw bool
	equal    bool
	hash     bool
}

type typeRef struct {
	pkgPath string // empty means builtin
	name    string
}

type parsedPkg struct {
	dir         string
	importPath  string
	pkgName     string
	types       map[string]*typeDeclInfo
	methods     map[string]map[string]bool // typeName -> methodName -> exists
	delegateOps map[string]delegateMethodSet
	genRoots    []string
	genRootOps  map[string]uint8
}

type typeDeclInfo struct {
	name       string
	filePkg    *parsedPkg
	fileImps   map[string]string // local ident -> import path
	typeParams *ast.FieldList
	expr       ast.Expr
	isAlias    bool
}

type pendingLocalWork struct {
	name string
	ops  uint8
}

type pendingExtWork struct {
	ref typeRef
	ops uint8
}

type generator struct {
	repoRoot    string
	targetPkg   *parsedPkg
	pkgs        map[string]*parsedPkg // dir -> parsedPkg
	pkgByImport map[string]*parsedPkg

	// Ordered queues of local & external named types to emit helpers for
	localQueue               []string
	localOps                 map[string]uint8
	pendingLocal             []pendingLocalWork
	extQueue                 []typeRef
	extOps                   map[typeRef]uint8
	pendingExt               []pendingExtWork
	needTime                 bool
	needFmt                  bool
	needReflect              bool
	needCloneAny             bool
	needHashAny              bool
	needEqualComparableSlice bool
	needHashHelpers          bool
	needHashImport           bool
	needSortKeys             bool
	needMath                 bool
	usedImports              map[string]string // importPath -> alias (optional)
}

func main() {
	dir := flag.String("dir", ".", "target package directory")
	output := flag.String("output", "value_ops_generated.go", "output file inside -dir")
	closure := flag.Bool("closure", false, "include transitive same-package struct closure from //workorch:gen value_ops roots")
	check := flag.Bool("check", false, "verify on-disk generated file is up to date without writing")
	excludeFile := flag.String("exclude", "", "comma-separated generated filenames to skip when parsing target dir")
	flag.Parse()

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		fatal(err)
	}
	repoRoot, err := findRepoRoot(absDir)
	if err != nil {
		fatal(err)
	}

	excludes := map[string]bool{filepath.Base(*output): true}
	for _, item := range strings.Split(*excludeFile, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			excludes[trimmed] = true
		}
	}

	g := &generator{
		repoRoot:    repoRoot,
		pkgs:        map[string]*parsedPkg{},
		pkgByImport: map[string]*parsedPkg{},
		localOps:    map[string]uint8{},
		extOps:      map[typeRef]uint8{},
		usedImports: map[string]string{},
	}

	target, err := g.loadPkg(absDir, excludes, true)
	if err != nil {
		fatal(err)
	}
	g.targetPkg = target

	for _, root := range target.genRoots {
		ops := target.genRootOps[root]
		if ops == 0 {
			ops = opAll
		}
		g.enqueueLocal(root, ops)
	}
	if *closure {
		g.expandLocalClosure()
	} else {
		// Still ensure any referenced external types in non-closure roots are queued.
		g.expandRootsExternalOnly()
	}

	rendered, err := g.render()
	if err != nil {
		fatal(err)
	}

	outPath := filepath.Join(absDir, *output)
	if *check {
		existing, readErr := os.ReadFile(outPath)
		if readErr != nil {
			fatal(fmt.Errorf("missing generated file %s: %w", outPath, readErr))
		}
		if !bytes.Equal(existing, rendered) {
			fatal(fmt.Errorf("generated file %s is out of date; run go generate ./%s", outPath, relSlash(repoRoot, absDir)))
		}
		return
	}

	if err := os.WriteFile(outPath, rendered, 0o644); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "generate-runtime-value-ops: %v\n", err)
	os.Exit(1)
}

func findRepoRoot(start string) (string, error) {
	cur := start
	for {
		if _, err := os.Stat(filepath.Join(cur, "go.mod")); err == nil {
			return cur, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("go.mod not found above %s", start)
		}
		cur = parent
	}
}

func relSlash(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}

func (g *generator) loadPkg(absDir string, excludes map[string]bool, isTarget bool) (*parsedPkg, error) {
	if p, ok := g.pkgs[absDir]; ok {
		return p, nil
	}
	rel := relSlash(g.repoRoot, absDir)
	impPath := moduleImportPrefix + rel
	if rel == "." {
		impPath = strings.TrimSuffix(moduleImportPrefix, "/")
	}

	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil, err
	}
	p := &parsedPkg{
		dir:         absDir,
		importPath:  impPath,
		types:       map[string]*typeDeclInfo{},
		methods:     map[string]map[string]bool{},
		delegateOps: map[string]delegateMethodSet{},
		genRootOps:  map[string]uint8{},
	}
	fset := token.NewFileSet()
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || excludes[name] {
			continue
		}
		if isTarget && strings.HasSuffix(name, "_value_ops_generated.go") {
			continue
		}
		full := filepath.Join(absDir, name)
		f, err := parser.ParseFile(fset, full, nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", full, err)
		}
		if p.pkgName == "" {
			p.pkgName = f.Name.Name
		}
		fileImps := map[string]string{}
		for _, imp := range f.Imports {
			ipath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			localName := filepath.Base(ipath)
			if imp.Name != nil {
				localName = imp.Name.Name
			}
			fileImps[localName] = ipath
		}

		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				docOps, docHasMarker, err := parseGenMarker(d.Doc)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", full, err)
				}
				for _, spec := range d.Specs {
					ts := spec.(*ast.TypeSpec)
					p.types[ts.Name.Name] = &typeDeclInfo{
						name:       ts.Name.Name,
						filePkg:    p,
						fileImps:   fileImps,
						typeParams: ts.TypeParams,
						expr:       ts.Type,
						isAlias:    ts.Assign.IsValid(),
					}
					tsDocOps, tsDocMarker, err := parseGenMarker(ts.Doc)
					if err != nil {
						return nil, fmt.Errorf("%s: %w", full, err)
					}
					tsCommentOps, tsCommentMarker, err := parseGenMarker(ts.Comment)
					if err != nil {
						return nil, fmt.Errorf("%s: %w", full, err)
					}
					if docHasMarker || tsDocMarker || tsCommentMarker {
						ops := docOps | tsDocOps | tsCommentOps
						if ops == 0 {
							ops = opAll
						}
						if _, exists := p.genRootOps[ts.Name.Name]; !exists {
							p.genRoots = append(p.genRoots, ts.Name.Name)
						}
						p.genRootOps[ts.Name.Name] |= ops
					}
				}
			case *ast.FuncDecl:
				if d.Recv == nil || len(d.Recv.List) == 0 {
					continue
				}
				recvName := recvBaseTypeName(d.Recv.List[0].Type)
				if recvName == "" {
					continue
				}
				if p.methods[recvName] == nil {
					p.methods[recvName] = map[string]bool{}
				}
				p.methods[recvName][d.Name.Name] = true
				if recvID, ok := d.Recv.List[0].Type.(*ast.Ident); ok {
					recordDelegateMethod(p.delegateOps, recvID.Name, d, fileImps)
				}
			}
		}
	}
	sort.Strings(p.genRoots)
	g.pkgs[absDir] = p
	g.pkgByImport[impPath] = p
	return p, nil
}

func parseGenMarker(cg *ast.CommentGroup) (uint8, bool, error) {
	if cg == nil {
		return 0, false, nil
	}
	const prefix = "workorch:gen value_ops"
	for _, c := range cg.List {
		idx := strings.Index(c.Text, prefix)
		if idx < 0 {
			continue
		}
		rest := strings.TrimSpace(c.Text[idx+len(prefix):])
		if !strings.HasPrefix(rest, "=") {
			return opAll, true, nil
		}
		spec := strings.TrimPrefix(rest, "=")
		if fields := strings.Fields(spec); len(fields) > 0 {
			spec = fields[0]
		} else {
			spec = ""
		}
		if spec == "" {
			return 0, true, fmt.Errorf("empty value_ops modifier in %q", c.Text)
		}
		var mask uint8
		for _, part := range strings.Split(spec, ",") {
			switch strings.TrimSpace(part) {
			case "clone":
				mask |= opClone
			case "equal":
				mask |= opEqual
			case "hash":
				mask |= opHash
			default:
				return 0, true, fmt.Errorf("unsupported value_ops modifier %q in %q", part, c.Text)
			}
		}
		if mask == 0 {
			return 0, true, fmt.Errorf("empty value_ops modifier in %q", c.Text)
		}
		return mask, true, nil
	}
	return 0, false, nil
}

func fieldListCount(fl *ast.FieldList) int {
	if fl == nil {
		return 0
	}
	count := 0
	for _, f := range fl.List {
		if len(f.Names) == 0 {
			count++
		} else {
			count += len(f.Names)
		}
	}
	return count
}

func firstIdent(fl *ast.FieldList) string {
	if fl == nil || len(fl.List) != 1 {
		return ""
	}
	if id, ok := fl.List[0].Type.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func isHashHashParam(ft *ast.FuncType, fileImps map[string]string) bool {
	if ft == nil || ft.Params == nil || len(ft.Params.List) != 1 || fieldListCount(ft.Params) != 1 {
		return false
	}
	sel, ok := ft.Params.List[0].Type.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Hash" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && fileImps[id.Name] == "hash"
}

func recordDelegateMethod(m map[string]delegateMethodSet, recvName string, d *ast.FuncDecl, fileImps map[string]string) {
	if d == nil || d.Type == nil {
		return
	}
	set := m[recvName]
	switch d.Name.Name {
	case "CloneRaw":
		if fieldListCount(d.Type.Params) == 0 && fieldListCount(d.Type.Results) == 1 && firstIdent(d.Type.Results) == recvName {
			set.cloneRaw = true
		}
	case "Clone":
		if fieldListCount(d.Type.Params) == 0 && fieldListCount(d.Type.Results) == 1 && firstIdent(d.Type.Results) == recvName {
			set.clone = true
		}
	case "EqualRaw":
		if fieldListCount(d.Type.Params) == 1 && firstIdent(d.Type.Params) == recvName && fieldListCount(d.Type.Results) == 1 && firstIdent(d.Type.Results) == "bool" {
			set.equalRaw = true
		}
	case "Equal":
		if fieldListCount(d.Type.Params) == 1 && firstIdent(d.Type.Params) == recvName && fieldListCount(d.Type.Results) == 1 && firstIdent(d.Type.Results) == "bool" {
			set.equal = true
		}
	case "WriteCanonicalHash":
		if isHashHashParam(d.Type, fileImps) && fieldListCount(d.Type.Results) == 0 {
			set.hash = true
		}
	}
	m[recvName] = set
}

func delegateMethod(pkg *parsedPkg, typeName string, op uint8) string {
	if pkg == nil || typeName == "" {
		return ""
	}
	set, ok := pkg.delegateOps[typeName]
	if !ok {
		return ""
	}
	switch op {
	case opClone:
		if set.cloneRaw {
			return "CloneRaw"
		}
		if set.clone {
			return "Clone"
		}
	case opEqual:
		if set.equalRaw {
			return "EqualRaw"
		}
		if set.equal {
			return "Equal"
		}
	case opHash:
		if set.hash {
			return "WriteCanonicalHash"
		}
	}
	return ""
}

func fieldIgnoredForOp(f *ast.Field, op uint8) bool {
	if f == nil || f.Tag == nil {
		return false
	}
	raw, err := strconv.Unquote(f.Tag.Value)
	if err != nil {
		return false
	}
	st := reflect.StructTag(raw)
	switch op {
	case opClone:
		return st.Get("clone") == "-"
	case opEqual:
		return st.Get("equal") == "-"
	case opHash:
		return st.Get("hash") == "-"
	}
	return false
}

func recvExpr(expr string) string {
	if strings.HasPrefix(expr, "*") {
		return "(" + expr + ")"
	}
	return expr
}

func recvBaseTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.IndexExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name
		}
	}
	return ""
}

func (g *generator) resolveExternalPkg(impPath string) (*parsedPkg, error) {
	if p, ok := g.pkgByImport[impPath]; ok {
		return p, nil
	}
	if !strings.HasPrefix(impPath, moduleImportPrefix) {
		return nil, nil
	}
	rel := strings.TrimPrefix(impPath, moduleImportPrefix)
	absDir := filepath.Join(g.repoRoot, filepath.FromSlash(rel))
	return g.loadPkg(absDir, nil, false)
}

func (g *generator) enqueueLocal(name string, ops uint8) {
	if ops == 0 {
		return
	}
	info, ok := g.targetPkg.types[name]
	if !ok || info.typeParams != nil {
		return
	}
	prev := g.localOps[name]
	missing := ops &^ prev
	if missing == 0 {
		return
	}
	if prev == 0 {
		g.localQueue = append(g.localQueue, name)
	}
	g.localOps[name] = prev | missing
	g.pendingLocal = append(g.pendingLocal, pendingLocalWork{name: name, ops: missing})
}

func (g *generator) enqueueExternal(ref typeRef, ops uint8) {
	if ops == 0 || ref.pkgPath == "" || ref.pkgPath == g.targetPkg.importPath {
		return
	}
	prev := g.extOps[ref]
	missing := ops &^ prev
	if missing == 0 {
		return
	}
	if prev == 0 {
		g.extQueue = append(g.extQueue, ref)
	}
	g.extOps[ref] = prev | missing
	g.pendingExt = append(g.pendingExt, pendingExtWork{ref: ref, ops: missing})
}

func (g *generator) drainExtPending() {
	for len(g.pendingExt) > 0 {
		item := g.pendingExt[0]
		g.pendingExt = g.pendingExt[1:]
		if !strings.HasPrefix(item.ref.pkgPath, moduleImportPrefix) {
			continue
		}
		pkg, err := g.resolveExternalPkg(item.ref.pkgPath)
		if err != nil || pkg == nil {
			continue
		}
		if info, ok := pkg.types[item.ref.name]; ok {
			g.collectDeps(pkg, info.fileImps, info.expr, false, item.ops)
		}
	}
}

func (g *generator) expandLocalClosure() {
	for len(g.pendingLocal) > 0 {
		item := g.pendingLocal[0]
		g.pendingLocal = g.pendingLocal[1:]
		info := g.targetPkg.types[item.name]
		g.collectDeps(info.filePkg, info.fileImps, info.expr, true, item.ops)
	}
	g.drainExtPending()
}

func (g *generator) expandRootsExternalOnly() {
	for len(g.pendingLocal) > 0 {
		item := g.pendingLocal[0]
		g.pendingLocal = g.pendingLocal[1:]
		info := g.targetPkg.types[item.name]
		g.collectDeps(info.filePkg, info.fileImps, info.expr, false, item.ops)
	}
	g.drainExtPending()
}

func (g *generator) handleExternalRefDeps(impPath, name string, ops uint8) {
	if ops == 0 || !strings.HasPrefix(impPath, moduleImportPrefix) {
		return
	}
	pkg, err := g.resolveExternalPkg(impPath)
	if err != nil || pkg == nil {
		return
	}
	if info, ok := pkg.types[name]; ok && info.isAlias {
		g.collectDeps(pkg, info.fileImps, info.expr, false, ops)
		return
	}
	var missingOps uint8
	for _, bit := range []uint8{opClone, opEqual, opHash} {
		if ops&bit == 0 {
			continue
		}
		if delegateMethod(pkg, name, bit) == "" {
			missingOps |= bit
		}
	}
	if missingOps != 0 {
		g.enqueueExternal(typeRef{pkgPath: pkg.importPath, name: name}, missingOps)
	}
}

func (g *generator) collectDeps(curPkg *parsedPkg, fileImps map[string]string, expr ast.Expr, followLocal bool, ops uint8) {
	if ops == 0 {
		return
	}
	switch t := expr.(type) {
	case *ast.Ident:
		if isBuiltinIdent(t.Name) {
			return
		}
		if curPkg == g.targetPkg {
			if info, ok := curPkg.types[t.Name]; ok && info.isAlias {
				g.collectDeps(curPkg, info.fileImps, info.expr, followLocal, ops)
				return
			}
			if followLocal {
				g.enqueueLocal(t.Name, ops)
			}
		} else {
			g.handleExternalRefDeps(curPkg.importPath, t.Name, ops)
		}
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return
		}
		impPath := fileImps[id.Name]
		if impPath == g.targetPkg.importPath {
			if info, ok := g.targetPkg.types[t.Sel.Name]; ok && info.isAlias {
				g.collectDeps(g.targetPkg, info.fileImps, info.expr, followLocal, ops)
				return
			}
			if followLocal {
				g.enqueueLocal(t.Sel.Name, ops)
			}
			return
		}
		if impPath != "" {
			g.handleExternalRefDeps(impPath, t.Sel.Name, ops)
		}
	case *ast.StarExpr:
		g.collectDeps(curPkg, fileImps, t.X, followLocal, ops)
	case *ast.ArrayType:
		g.collectDeps(curPkg, fileImps, t.Elt, followLocal, ops)
	case *ast.MapType:
		g.collectDeps(curPkg, fileImps, t.Key, followLocal, ops)
		g.collectDeps(curPkg, fileImps, t.Value, followLocal, ops)
	case *ast.StructType:
		if t.Fields != nil {
			for _, f := range t.Fields.List {
				var fieldOps uint8
				for _, bit := range []uint8{opClone, opEqual, opHash} {
					if ops&bit != 0 && !fieldIgnoredForOp(f, bit) {
						fieldOps |= bit
					}
				}
				if fieldOps != 0 {
					g.collectDeps(curPkg, fileImps, f.Type, followLocal, fieldOps)
				}
			}
		}
	}
}

func isBuiltinIdent(name string) bool {
	switch name {
	case "bool", "byte", "complex64", "complex128", "error", "float32", "float64",
		"int", "int8", "int16", "int32", "int64", "rune", "string",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "any":
		return true
	}
	return false
}

type exprKind int

const (
	kindScalar exprKind = iota
	kindFloat
	kindString
	kindBool
	kindStruct
	kindSlice
	kindArray
	kindMap
	kindPointer
	kindTime
	kindRawJSON
	kindAny
)

func (g *generator) resolveTypeSpec(curPkg *parsedPkg, fileImps map[string]string, expr ast.Expr) (*parsedPkg, *typeDeclInfo, exprKind) {
	switch t := expr.(type) {
	case *ast.Ident:
		if t.Name == "any" {
			return curPkg, nil, kindAny
		}
		if t.Name == "string" {
			return curPkg, nil, kindString
		}
		if t.Name == "bool" {
			return curPkg, nil, kindBool
		}
		if t.Name == "float32" || t.Name == "float64" {
			return curPkg, nil, kindFloat
		}
		if isBuiltinIdent(t.Name) {
			return curPkg, nil, kindScalar
		}
		info, ok := curPkg.types[t.Name]
		if !ok {
			return curPkg, nil, kindScalar
		}
		if info.isAlias {
			return g.resolveTypeSpec(curPkg, info.fileImps, info.expr)
		}
		_, _, underlying := g.resolveTypeSpec(curPkg, info.fileImps, info.expr)
		return curPkg, info, underlying
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return curPkg, nil, kindScalar
		}
		impPath := fileImps[id.Name]
		if impPath == "time" && t.Sel.Name == "Time" {
			return nil, nil, kindTime
		}
		if impPath == "encoding/json" && t.Sel.Name == "RawMessage" {
			return nil, nil, kindRawJSON
		}
		extPkg, _ := g.resolveExternalPkg(impPath)
		if extPkg == nil {
			return curPkg, nil, kindScalar
		}
		info, ok := extPkg.types[t.Sel.Name]
		if !ok {
			return extPkg, nil, kindScalar
		}
		if info.isAlias {
			return g.resolveTypeSpec(extPkg, info.fileImps, info.expr)
		}
		_, _, underlying := g.resolveTypeSpec(extPkg, info.fileImps, info.expr)
		return extPkg, info, underlying
	case *ast.StructType:
		return curPkg, nil, kindStruct
	case *ast.ArrayType:
		if t.Len == nil {
			return curPkg, nil, kindSlice
		}
		return curPkg, nil, kindArray
	case *ast.MapType:
		return curPkg, nil, kindMap
	case *ast.StarExpr:
		return curPkg, nil, kindPointer
	case *ast.InterfaceType:
		return curPkg, nil, kindAny
	}
	return curPkg, nil, kindScalar
}

func (g *generator) typeString(curPkg *parsedPkg, fileImps map[string]string, expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		if isBuiltinIdent(t.Name) || curPkg == g.targetPkg {
			return t.Name
		}
		alias := g.ensureImport(curPkg.importPath)
		return alias + "." + t.Name
	case *ast.SelectorExpr:
		id := t.X.(*ast.Ident)
		impPath := fileImps[id.Name]
		if impPath == g.targetPkg.importPath {
			return t.Sel.Name
		}
		alias := g.ensureImport(impPath)
		return alias + "." + t.Sel.Name
	case *ast.StarExpr:
		return "*" + g.typeString(curPkg, fileImps, t.X)
	case *ast.ArrayType:
		if t.Len == nil {
			return "[]" + g.typeString(curPkg, fileImps, t.Elt)
		}
		return "[" + exprText(t.Len) + "]" + g.typeString(curPkg, fileImps, t.Elt)
	case *ast.MapType:
		return "map[" + g.typeString(curPkg, fileImps, t.Key) + "]" + g.typeString(curPkg, fileImps, t.Value)
	case *ast.InterfaceType:
		return "any"
	}
	return exprText(expr)
}

func exprText(e ast.Expr) string {
	var b bytes.Buffer
	_ = format.Node(&b, token.NewFileSet(), e)
	return b.String()
}

func (g *generator) ensureImport(impPath string) string {
	if impPath == "" || impPath == g.targetPkg.importPath {
		return ""
	}
	if alias, ok := g.usedImports[impPath]; ok {
		return alias
	}
	base := filepath.Base(impPath)
	alias := base
	// Avoid conflicts with stdlib packages we import
	switch impPath {
	case "encoding/binary", "encoding/json", "fmt", "hash", "math", "reflect", "slices", "sort", "time":
		alias = base
	default:
		// Check if alias collides with any other registered import
		idx := 2
		for {
			conflict := false
			for _, a := range g.usedImports {
				if a == alias {
					conflict = true
					break
				}
			}
			if !conflict {
				break
			}
			alias = fmt.Sprintf("%s%d", base, idx)
			idx++
		}
	}
	g.usedImports[impPath] = alias
	return alias
}

func (g *generator) needsDeepClone(curPkg *parsedPkg, fileImps map[string]string, expr ast.Expr, seen map[typeRef]bool) bool {
	resPkg, info, kind := g.resolveTypeSpec(curPkg, fileImps, expr)
	switch kind {
	case kindScalar, kindFloat, kindString, kindBool, kindTime:
		return false
	case kindSlice, kindMap, kindPointer, kindAny, kindRawJSON:
		return true
	case kindArray:
		at := expr.(*ast.ArrayType)
		if info != nil {
			at = info.expr.(*ast.ArrayType)
			fileImps = info.fileImps
		}
		return g.needsDeepClone(resPkg, fileImps, at.Elt, seen)
	case kindStruct:
		var st *ast.StructType
		if info != nil {
			ref := typeRef{pkgPath: resPkg.importPath, name: info.name}
			if seen[ref] {
				return false
			}
			seen[ref] = true
			if s, ok := info.expr.(*ast.StructType); ok {
				st = s
				fileImps = info.fileImps
			}
		} else if s, ok := expr.(*ast.StructType); ok {
			st = s
		}
		if st == nil || st.Fields == nil {
			return false
		}
		for _, f := range st.Fields.List {
			if g.needsDeepClone(resPkg, fileImps, f.Type, seen) {
				return true
			}
		}
		return false
	}
	return false
}

func (g *generator) fieldName(f *ast.Field) []string {
	if len(f.Names) == 0 {
		switch t := f.Type.(type) {
		case *ast.Ident:
			return []string{t.Name}
		case *ast.SelectorExpr:
			return []string{t.Sel.Name}
		case *ast.StarExpr:
			if id, ok := t.X.(*ast.Ident); ok {
				return []string{id.Name}
			}
			if se, ok := t.X.(*ast.SelectorExpr); ok {
				return []string{se.Sel.Name}
			}
		}
		return nil
	}
	out := make([]string, len(f.Names))
	for i, n := range f.Names {
		out[i] = n.Name
	}
	return out
}

func safeExtHelperSuffix(ref typeRef) string {
	base := filepath.Base(ref.pkgPath)
	base = strings.NewReplacer("-", "_", ".", "_").Replace(base)
	return base + "_" + ref.name
}

func (g *generator) cloneExpr(curPkg *parsedPkg, fileImps map[string]string, expr ast.Expr, valExpr string, targetVar string, depth int) string {
	resPkg, info, kind := g.resolveTypeSpec(curPkg, fileImps, expr)
	if !g.needsDeepClone(curPkg, fileImps, expr, map[typeRef]bool{}) {
		return fmt.Sprintf("%s = %s", targetVar, valExpr)
	}
	switch kind {
	case kindRawJSON:
		tStr := g.typeString(curPkg, fileImps, expr)
		return fmt.Sprintf("if %s != nil {\n\tc := make(%s, len(%s))\n\tcopy(c, %s)\n\t%s = c\n}", valExpr, tStr, valExpr, valExpr, targetVar)
	case kindAny:
		g.needCloneAny = true
		return fmt.Sprintf("%s = genCloneAny(%s)", targetVar, valExpr)
	case kindPointer:
		pe := expr.(*ast.StarExpr).X
		elemPkg := curPkg
		elemImps := fileImps
		if info != nil {
			pe = info.expr.(*ast.StarExpr).X
			elemImps = info.fileImps
			elemPkg = resPkg
		}
		tmp := fmt.Sprintf("v%d", depth)
		if !g.needsDeepClone(elemPkg, elemImps, pe, map[typeRef]bool{}) {
			return fmt.Sprintf("if %s != nil {\n\t%s := *%s\n\t%s = &%s\n}", valExpr, tmp, valExpr, targetVar, tmp)
		}
		inner := g.cloneExpr(elemPkg, elemImps, pe, "*"+valExpr, tmp, depth+1)
		tStr := g.typeString(elemPkg, elemImps, pe)
		return fmt.Sprintf("if %s != nil {\n\tvar %s %s\n\t%s\n\t%s = &%s\n}", valExpr, tmp, tStr, inner, targetVar, tmp)
	case kindSlice:
		var se ast.Expr
		if info != nil {
			se = info.expr.(*ast.ArrayType).Elt
			fileImps = info.fileImps
			curPkg = resPkg
		} else {
			se = expr.(*ast.ArrayType).Elt
		}
		tStr := g.typeString(curPkg, fileImps, expr)
		if info != nil && info.filePkg == g.targetPkg {
			tStr = info.name
		} else if info != nil {
			alias := g.ensureImport(info.filePkg.importPath)
			tStr = alias + "." + info.name
		}
		dst := fmt.Sprintf("s%d", depth)
		if !g.needsDeepClone(curPkg, fileImps, se, map[typeRef]bool{}) {
			return fmt.Sprintf("if %s != nil {\n\t%s := make(%s, len(%s))\n\tcopy(%s, %s)\n\t%s = %s\n}", valExpr, dst, tStr, valExpr, dst, valExpr, targetVar, dst)
		}
		idx := fmt.Sprintf("i%d", depth)
		elemAssign := g.cloneExpr(curPkg, fileImps, se, fmt.Sprintf("%s[%s]", valExpr, idx), fmt.Sprintf("%s[%s]", dst, idx), depth+1)
		return fmt.Sprintf("if %s != nil {\n\t%s := make(%s, len(%s))\n\tfor %s := range %s {\n\t\t%s\n\t}\n\t%s = %s\n}", valExpr, dst, tStr, valExpr, idx, valExpr, elemAssign, targetVar, dst)
	case kindArray:
		at := expr.(*ast.ArrayType)
		elemPkg := curPkg
		if info != nil {
			at = info.expr.(*ast.ArrayType)
			fileImps = info.fileImps
			elemPkg = resPkg
		}
		idx := fmt.Sprintf("i%d", depth)
		elemAssign := g.cloneExpr(elemPkg, fileImps, at.Elt, fmt.Sprintf("%s[%s]", valExpr, idx), fmt.Sprintf("%s[%s]", targetVar, idx), depth+1)
		return fmt.Sprintf("for %s := range %s {\n\t%s\n}", idx, valExpr, elemAssign)
	case kindMap:
		var mt *ast.MapType
		tStr := g.typeString(curPkg, fileImps, expr)
		if info != nil {
			mt = info.expr.(*ast.MapType)
			fileImps = info.fileImps
			curPkg = resPkg
			if curPkg == g.targetPkg {
				tStr = info.name
			} else {
				alias := g.ensureImport(curPkg.importPath)
				tStr = alias + "." + info.name
			}
		} else {
			mt = expr.(*ast.MapType)
		}
		dst := fmt.Sprintf("m%d", depth)
		kVar := fmt.Sprintf("mk%d", depth)
		vVar := fmt.Sprintf("mv%d", depth)
		valCopy := g.cloneExpr(curPkg, fileImps, mt.Value, vVar, fmt.Sprintf("%s[%s]", dst, kVar), depth+1)
		return fmt.Sprintf("if %s != nil {\n\t%s := make(%s, len(%s))\n\tfor %s, %s := range %s {\n\t\t%s\n\t}\n\t%s = %s\n}", valExpr, dst, tStr, valExpr, kVar, vVar, valExpr, valCopy, targetVar, dst)
	case kindStruct:
		if info != nil {
			if info.filePkg == g.targetPkg {
				if _, isStruct := info.expr.(*ast.StructType); isStruct && g.localOps[info.name]&opClone != 0 {
					return fmt.Sprintf("%s = genClone%s(%s)", targetVar, info.name, valExpr)
				}
			} else {
				if m := delegateMethod(info.filePkg, info.name, opClone); m != "" {
					return fmt.Sprintf("%s = %s.%s()", targetVar, recvExpr(valExpr), m)
				}
				if _, isStruct := info.expr.(*ast.StructType); isStruct {
					ref := typeRef{pkgPath: info.filePkg.importPath, name: info.name}
					g.enqueueExternal(ref, opClone)
					return fmt.Sprintf("%s = genCloneExt_%s(%s)", targetVar, safeExtHelperSuffix(ref), valExpr)
				}
			}
		}
		// Fallback inline struct copy
		return fmt.Sprintf("%s = %s", targetVar, valExpr)
	}
	return fmt.Sprintf("%s = %s", targetVar, valExpr)
}

func (g *generator) equalExpr(curPkg *parsedPkg, fileImps map[string]string, expr ast.Expr, aExpr, bExpr string, depth int) string {
	resPkg, info, kind := g.resolveTypeSpec(curPkg, fileImps, expr)
	switch kind {
	case kindScalar, kindFloat, kindString, kindBool:
		return fmt.Sprintf("%s == %s", aExpr, bExpr)
	case kindTime:
		g.needReflect = true
		return fmt.Sprintf("reflect.DeepEqual(%s, %s)", aExpr, bExpr)
	case kindAny:
		g.needReflect = true
		return fmt.Sprintf("reflect.DeepEqual(%s, %s)", aExpr, bExpr)
	case kindRawJSON:
		return fmt.Sprintf("((%s == nil) == (%s == nil) && len(%s) == len(%s) && string(%s) == string(%s))", aExpr, bExpr, aExpr, bExpr, aExpr, bExpr)
	case kindPointer:
		pe := expr.(*ast.StarExpr).X
		elemPkg := curPkg
		elemImps := fileImps
		if info != nil {
			pe = info.expr.(*ast.StarExpr).X
			elemImps = info.fileImps
			elemPkg = resPkg
		}
		inner := g.equalExpr(elemPkg, elemImps, pe, "*"+aExpr, "*"+bExpr, depth+1)
		return fmt.Sprintf("(%s == %s || (%s != nil && %s != nil && %s))", aExpr, bExpr, aExpr, bExpr, inner)
	case kindSlice:
		var se ast.Expr
		if info != nil {
			se = info.expr.(*ast.ArrayType).Elt
			fileImps = info.fileImps
			curPkg = resPkg
		} else {
			se = expr.(*ast.ArrayType).Elt
		}
		_, _, eltKind := g.resolveTypeSpec(curPkg, fileImps, se)
		if eltKind == kindScalar || eltKind == kindString || eltKind == kindBool || eltKind == kindFloat {
			g.needEqualComparableSlice = true
			tStr := g.typeString(curPkg, fileImps, se)
			return fmt.Sprintf("genEqualComparableSlice[%s](%s, %s)", tStr, aExpr, bExpr)
		}
		idx := fmt.Sprintf("i%d", depth)
		inner := g.equalExpr(curPkg, fileImps, se, fmt.Sprintf("%s[%s]", aExpr, idx), fmt.Sprintf("%s[%s]", bExpr, idx), depth+1)
		return fmt.Sprintf("func() bool {\n\tif len(%s) != len(%s) || (%s == nil) != (%s == nil) {\n\t\treturn false\n\t}\n\tif len(%s) == 0 || &%s[0] == &%s[0] {\n\t\treturn true\n\t}\n\tfor %s := range %s {\n\t\tif !(%s) {\n\t\t\treturn false\n\t\t}\n\t}\n\treturn true\n}()", aExpr, bExpr, aExpr, bExpr, aExpr, aExpr, bExpr, idx, aExpr, inner)
	case kindArray:
		at := expr.(*ast.ArrayType)
		elemPkg := curPkg
		if info != nil {
			at = info.expr.(*ast.ArrayType)
			fileImps = info.fileImps
			elemPkg = resPkg
		}
		if !g.needsDeepClone(elemPkg, fileImps, at.Elt, map[typeRef]bool{}) {
			return fmt.Sprintf("%s == %s", aExpr, bExpr)
		}
		idx := fmt.Sprintf("i%d", depth)
		inner := g.equalExpr(elemPkg, fileImps, at.Elt, fmt.Sprintf("%s[%s]", aExpr, idx), fmt.Sprintf("%s[%s]", bExpr, idx), depth+1)
		return fmt.Sprintf("func() bool {\n\tfor %s := range %s {\n\t\tif !(%s) {\n\t\t\treturn false\n\t\t}\n\t}\n\treturn true\n}()", idx, aExpr, inner)
	case kindMap:
		var mt *ast.MapType
		if info != nil {
			mt = info.expr.(*ast.MapType)
			fileImps = info.fileImps
			curPkg = resPkg
		} else {
			mt = expr.(*ast.MapType)
		}
		kVar := fmt.Sprintf("mk%d", depth)
		av := fmt.Sprintf("av%d", depth)
		bv := fmt.Sprintf("bv%d", depth)
		okVar := fmt.Sprintf("ok%d", depth)
		inner := g.equalExpr(curPkg, fileImps, mt.Value, av, bv, depth+1)
		return fmt.Sprintf("func() bool {\n\tif len(%s) != len(%s) || (%s == nil) != (%s == nil) {\n\t\treturn false\n\t}\n\tfor %s, %s := range %s {\n\t\t%s, %s := %s[%s]\n\t\tif !%s || !(%s) {\n\t\t\treturn false\n\t\t}\n\t}\n\treturn true\n}()", aExpr, bExpr, aExpr, bExpr, kVar, av, aExpr, bv, okVar, bExpr, kVar, okVar, inner)
	case kindStruct:
		if info != nil {
			if info.filePkg == g.targetPkg {
				if _, isStruct := info.expr.(*ast.StructType); isStruct && g.localOps[info.name]&opEqual != 0 {
					return fmt.Sprintf("genEqual%s(%s, %s)", info.name, aExpr, bExpr)
				}
			} else {
				if m := delegateMethod(info.filePkg, info.name, opEqual); m != "" {
					return fmt.Sprintf("%s.%s(%s)", recvExpr(aExpr), m, bExpr)
				}
				if _, isStruct := info.expr.(*ast.StructType); isStruct {
					ref := typeRef{pkgPath: info.filePkg.importPath, name: info.name}
					g.enqueueExternal(ref, opEqual)
					return fmt.Sprintf("genEqualExt_%s(%s, %s)", safeExtHelperSuffix(ref), aExpr, bExpr)
				}
			}
		}
		g.needReflect = true
		return fmt.Sprintf("reflect.DeepEqual(%s, %s)", aExpr, bExpr)
	}
	return fmt.Sprintf("%s == %s", aExpr, bExpr)
}

func (g *generator) hashStmt(curPkg *parsedPkg, fileImps map[string]string, expr ast.Expr, valExpr string, depth int) string {
	resPkg, info, kind := g.resolveTypeSpec(curPkg, fileImps, expr)
	switch kind {
	case kindBool:
		return fmt.Sprintf("if %s { _, _ = h.Write([]byte{1}) } else { _, _ = h.Write([]byte{0}) }", valExpr)
	case kindString:
		g.needHashHelpers = true
		return fmt.Sprintf("genHashString(h, string(%s))", valExpr)
	case kindFloat:
		g.needMath = true
		g.needHashHelpers = true
		return fmt.Sprintf("genHashUint64(h, math.Float64bits(float64(%s)))", valExpr)
	case kindScalar:
		g.needHashHelpers = true
		tStr := g.typeString(curPkg, fileImps, expr)
		if strings.Contains(tStr, "uint") {
			return fmt.Sprintf("genHashUint64(h, uint64(%s))", valExpr)
		}
		// Named string types under common etc. resolve via kindString above; signed/int scalar types:
		return fmt.Sprintf("genHashInt64(h, int64(%s))", valExpr)
	case kindTime:
		g.needHashHelpers = true
		return fmt.Sprintf("if %s.IsZero() { _, _ = h.Write([]byte{0}) } else {\n\t_, _ = h.Write([]byte{1})\n\tif tb, err := %s.UTC().MarshalBinary(); err == nil {\n\t\tgenHashBytes(h, tb)\n\t}\n}", valExpr, valExpr)
	case kindRawJSON:
		g.needHashHelpers = true
		return fmt.Sprintf("if %s == nil { _, _ = h.Write([]byte{0}) } else { _, _ = h.Write([]byte{1}); genHashBytes(h, %s) }", valExpr, valExpr)
	case kindAny:
		g.needHashAny = true
		g.needHashHelpers = true
		return fmt.Sprintf("genHashAny(h, %s)", valExpr)
	case kindPointer:
		pe := expr.(*ast.StarExpr).X
		elemPkg := curPkg
		elemImps := fileImps
		if info != nil {
			pe = info.expr.(*ast.StarExpr).X
			elemImps = info.fileImps
			elemPkg = resPkg
		}
		inner := g.hashStmt(elemPkg, elemImps, pe, "*"+valExpr, depth+1)
		return fmt.Sprintf("if %s == nil { _, _ = h.Write([]byte{0}) } else {\n\t_, _ = h.Write([]byte{1})\n\t%s\n}", valExpr, inner)
	case kindSlice:
		g.needHashHelpers = true
		var se ast.Expr
		if info != nil {
			se = info.expr.(*ast.ArrayType).Elt
			fileImps = info.fileImps
			curPkg = resPkg
		} else {
			se = expr.(*ast.ArrayType).Elt
		}
		if g.typeString(curPkg, fileImps, se) == "byte" {
			return fmt.Sprintf("if %s == nil { _, _ = h.Write([]byte{0}) } else { _, _ = h.Write([]byte{1}); genHashBytes(h, %s) }", valExpr, valExpr)
		}
		idx := fmt.Sprintf("i%d", depth)
		inner := g.hashStmt(curPkg, fileImps, se, fmt.Sprintf("%s[%s]", valExpr, idx), depth+1)
		return fmt.Sprintf("if %s == nil { _, _ = h.Write([]byte{0}) } else {\n\t_, _ = h.Write([]byte{1})\n\tgenHashUint64(h, uint64(len(%s)))\n\tfor %s := range %s {\n\t\t%s\n\t}\n}", valExpr, valExpr, idx, valExpr, inner)
	case kindArray:
		at := expr.(*ast.ArrayType)
		elemPkg := curPkg
		if info != nil {
			at = info.expr.(*ast.ArrayType)
			fileImps = info.fileImps
			elemPkg = resPkg
		}
		idx := fmt.Sprintf("i%d", depth)
		inner := g.hashStmt(elemPkg, fileImps, at.Elt, fmt.Sprintf("%s[%s]", valExpr, idx), depth+1)
		return fmt.Sprintf("for %s := range %s {\n\t%s\n}", idx, valExpr, inner)
	case kindMap:
		var mt *ast.MapType
		if info != nil {
			mt = info.expr.(*ast.MapType)
			fileImps = info.fileImps
			curPkg = resPkg
		} else {
			mt = expr.(*ast.MapType)
		}
		g.needSortKeys = true
		g.needFmt = true
		g.needHashHelpers = true
		kStr := g.typeString(curPkg, fileImps, mt.Key)
		keysVar := fmt.Sprintf("keys%d", depth)
		kVar := fmt.Sprintf("mk%d", depth)
		kHash := g.hashStmt(curPkg, fileImps, mt.Key, kVar, depth+1)
		vHash := g.hashStmt(curPkg, fileImps, mt.Value, fmt.Sprintf("%s[%s]", valExpr, kVar), depth+1)
		return fmt.Sprintf("if %s == nil { _, _ = h.Write([]byte{0}) } else {\n\t_, _ = h.Write([]byte{1})\n\tgenHashUint64(h, uint64(len(%s)))\n\t%s := make([]%s, 0, len(%s))\n\tfor %s := range %s {\n\t\t%s = append(%s, %s)\n\t}\n\tsort.Slice(%s, func(a, b int) bool { return fmt.Sprint(%s[a]) < fmt.Sprint(%s[b]) })\n\tfor _, %s := range %s {\n\t\t%s\n\t\t%s\n\t}\n}", valExpr, valExpr, keysVar, kStr, valExpr, kVar, valExpr, keysVar, keysVar, kVar, keysVar, keysVar, keysVar, kVar, keysVar, kHash, vHash)
	case kindStruct:
		if info != nil {
			if info.filePkg == g.targetPkg {
				if _, isStruct := info.expr.(*ast.StructType); isStruct && g.localOps[info.name]&opHash != 0 {
					return fmt.Sprintf("genWriteHash%s(h, %s)", info.name, valExpr)
				}
			} else {
				if m := delegateMethod(info.filePkg, info.name, opHash); m != "" {
					return fmt.Sprintf("%s.%s(h)", recvExpr(valExpr), m)
				}
				if _, isStruct := info.expr.(*ast.StructType); isStruct {
					ref := typeRef{pkgPath: info.filePkg.importPath, name: info.name}
					g.enqueueExternal(ref, opHash)
					return fmt.Sprintf("genHashExt_%s(h, %s)", safeExtHelperSuffix(ref), valExpr)
				}
			}
		}
		g.needFmt = true
		g.needHashHelpers = true
		return fmt.Sprintf("genHashString(h, fmt.Sprint(%s))", valExpr)
	}
	g.needFmt = true
	g.needHashHelpers = true
	return fmt.Sprintf("genHashString(h, fmt.Sprint(%s))", valExpr)
}

func (g *generator) render() ([]byte, error) {
	// Render local and transitive external helpers until queues stabilize
	var sections []string
	renderedLocalOps := map[string]uint8{}
	renderedExtOps := map[typeRef]uint8{}

	for {
		progressed := false
		sort.Strings(g.localQueue)
		for _, name := range append([]string(nil), g.localQueue...) {
			missing := g.localOps[name] &^ renderedLocalOps[name]
			if missing == 0 {
				continue
			}
			renderedLocalOps[name] |= missing
			progressed = true
			info := g.targetPkg.types[name]
			if _, ok := info.expr.(*ast.StructType); !ok {
				continue
			}
			sections = append(sections, g.renderStructTyped(g.targetPkg, info, "genClone"+name, "genEqual"+name, "genWriteHash"+name, true, missing))
		}
		sort.Slice(g.extQueue, func(i, j int) bool {
			if g.extQueue[i].pkgPath != g.extQueue[j].pkgPath {
				return g.extQueue[i].pkgPath < g.extQueue[j].pkgPath
			}
			return g.extQueue[i].name < g.extQueue[j].name
		})
		for _, ref := range append([]typeRef(nil), g.extQueue...) {
			missing := g.extOps[ref] &^ renderedExtOps[ref]
			if missing == 0 {
				continue
			}
			renderedExtOps[ref] |= missing
			progressed = true
			pkg, err := g.resolveExternalPkg(ref.pkgPath)
			if err != nil || pkg == nil {
				continue
			}
			info, ok := pkg.types[ref.name]
			if !ok {
				continue
			}
			if _, ok := info.expr.(*ast.StructType); !ok {
				continue
			}
			suf := safeExtHelperSuffix(ref)
			sections = append(sections, g.renderStructTyped(pkg, info, "genCloneExt_"+suf, "genEqualExt_"+suf, "genHashExt_"+suf, false, missing))
		}
		if !progressed {
			break
		}
	}

	var out bytes.Buffer
	out.WriteString("// Code generated by scripts/generate-runtime-value-ops.go; DO NOT EDIT.\n\n")
	out.WriteString("package " + g.targetPkg.pkgName + "\n\n")

	// Collect imports
	var stdImports []string
	if g.needHashHelpers || g.needHashAny {
		stdImports = append(stdImports, "encoding/binary")
	}
	if g.needFmt || g.needSortKeys || g.needHashAny {
		stdImports = append(stdImports, "fmt")
	}
	if g.needHashImport || g.needHashHelpers || g.needHashAny {
		stdImports = append(stdImports, "hash")
	}
	if g.needMath || g.needHashAny {
		stdImports = append(stdImports, "math")
	}
	if g.needReflect || g.needHashAny {
		stdImports = append(stdImports, "reflect")
	}
	if g.needSortKeys || g.needHashAny {
		stdImports = append(stdImports, "sort")
	}
	if g.needTime {
		stdImports = append(stdImports, "time")
	}

	sort.Strings(stdImports)
	// Deduplicate stdImports
	var cleanStd []string
	for _, s := range stdImports {
		if len(cleanStd) == 0 || cleanStd[len(cleanStd)-1] != s {
			cleanStd = append(cleanStd, s)
		}
	}

	var extPaths []string
	for p := range g.usedImports {
		isStd := false
		for _, s := range cleanStd {
			if s == p {
				isStd = true
				break
			}
		}
		if !isStd {
			extPaths = append(extPaths, p)
		}
	}
	sort.Strings(extPaths)

	if len(cleanStd) > 0 || len(extPaths) > 0 {
		out.WriteString("import (\n")
		for _, s := range cleanStd {
			out.WriteString("\t" + strconv.Quote(s) + "\n")
		}
		for _, p := range extPaths {
			alias := g.usedImports[p]
			if alias == filepath.Base(p) {
				out.WriteString("\t" + strconv.Quote(p) + "\n")
			} else {
				out.WriteString("\t" + alias + " " + strconv.Quote(p) + "\n")
			}
		}
		out.WriteString(")\n\n")
	}

	if g.needEqualComparableSlice {
		out.WriteString(equalComparableSliceHelper)
	}
	if g.needHashHelpers || g.needHashAny {
		out.WriteString(hashPrimitiveHelpers)
	}
	if g.needCloneAny {
		out.WriteString(cloneAnyHelper)
	}
	if g.needHashAny {
		out.WriteString(hashAnyHelper)
	}
	for _, s := range sections {
		out.WriteString(s)
	}

	formatted, err := format.Source(out.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format generated source: %w\n--- raw ---\n%s", err, out.String())
	}
	return formatted, nil
}

func (g *generator) renderStructTyped(curPkg *parsedPkg, info *typeDeclInfo, cloneFn, equalFn, hashFn string, emitPublic bool, ops uint8) string {
	st := info.expr.(*ast.StructType)
	var b bytes.Buffer
	typeName := info.name
	if curPkg != g.targetPkg {
		alias := g.ensureImport(curPkg.importPath)
		typeName = alias + "." + info.name
	}

	if ops&opClone != 0 {
		fmt.Fprintf(&b, "func %s(in %s) %s {\n", cloneFn, typeName, typeName)
		fmt.Fprintf(&b, "\tout := in\n")
		if st.Fields != nil {
			for _, f := range st.Fields.List {
				if fieldIgnoredForOp(f, opClone) {
					continue
				}
				for _, fname := range g.fieldName(f) {
					if !g.needsDeepClone(curPkg, info.fileImps, f.Type, map[typeRef]bool{}) {
						continue
					}
					stmt := g.cloneExpr(curPkg, info.fileImps, f.Type, "in."+fname, "out."+fname, 0)
					for _, line := range strings.Split(stmt, "\n") {
						fmt.Fprintf(&b, "\t%s\n", line)
					}
				}
			}
		}
		fmt.Fprintf(&b, "\treturn out\n}\n\n")
	}

	if ops&opEqual != 0 {
		fmt.Fprintf(&b, "func %s(a, b %s) bool {\n", equalFn, typeName)
		if st.Fields != nil {
			for _, f := range st.Fields.List {
				if fieldIgnoredForOp(f, opEqual) {
					continue
				}
				for _, fname := range g.fieldName(f) {
					cond := g.equalExpr(curPkg, info.fileImps, f.Type, "a."+fname, "b."+fname, 0)
					fmt.Fprintf(&b, "\tif !(%s) {\n\t\treturn false\n\t}\n", cond)
				}
			}
		}
		fmt.Fprintf(&b, "\treturn true\n}\n\n")
	}

	if ops&opHash != 0 {
		g.needHashImport = true
		fmt.Fprintf(&b, "func %s(h hash.Hash, v %s) {\n", hashFn, typeName)
		if st.Fields != nil {
			for _, f := range st.Fields.List {
				if fieldIgnoredForOp(f, opHash) {
					continue
				}
				for _, fname := range g.fieldName(f) {
					stmt := g.hashStmt(curPkg, info.fileImps, f.Type, "v."+fname, 0)
					for _, line := range strings.Split(stmt, "\n") {
						fmt.Fprintf(&b, "\t%s\n", line)
					}
				}
			}
		}
		fmt.Fprintf(&b, "}\n\n")
	}

	if emitPublic {
		m := curPkg.methods[info.name]
		wroteMethod := false
		if ops&opClone != 0 && !m["CloneRaw"] {
			fmt.Fprintf(&b, "func (v %s) CloneRaw() %s { return %s(v) }\n", typeName, typeName, cloneFn)
			wroteMethod = true
		}
		if ops&opEqual != 0 && !m["EqualRaw"] {
			fmt.Fprintf(&b, "func (v %s) EqualRaw(other %s) bool { return %s(v, other) }\n", typeName, typeName, equalFn)
			wroteMethod = true
		}
		if ops&opHash != 0 && !m["WriteCanonicalHash"] {
			fmt.Fprintf(&b, "func (v %s) WriteCanonicalHash(h hash.Hash) { %s(h, v) }\n", typeName, hashFn)
			wroteMethod = true
		}
		if ops&opClone != 0 && !m["Clone"] {
			fmt.Fprintf(&b, "func (v %s) Clone() %s { return v.CloneRaw() }\n", typeName, typeName)
			wroteMethod = true
		}
		if ops&opEqual != 0 && !m["Equal"] {
			fmt.Fprintf(&b, "func (v %s) Equal(other %s) bool { return v.EqualRaw(other) }\n", typeName, typeName)
			wroteMethod = true
		}
		if wroteMethod {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

const equalComparableSliceHelper = `func genEqualComparableSlice[T comparable](a, b []T) bool {
	if len(a) != len(b) || (a == nil) != (b == nil) {
		return false
	}
	if len(a) == 0 || &a[0] == &b[0] {
		return true
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

`

const hashPrimitiveHelpers = `func genHashUint64(h hash.Hash, v uint64) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], v)
	_, _ = h.Write(buf[:])
}

func genHashInt64(h hash.Hash, v int64) {
	genHashUint64(h, uint64(v))
}

func genHashBytes(h hash.Hash, v []byte) {
	genHashUint64(h, uint64(len(v)))
	if len(v) > 0 {
		_, _ = h.Write(v)
	}
}

func genHashString(h hash.Hash, v string) {
	genHashUint64(h, uint64(len(v)))
	if len(v) > 0 {
		_, _ = h.Write([]byte(v))
	}
}

`

const cloneAnyHelper = `func genCloneAny(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case map[string]any:
		if x == nil {
			return map[string]any(nil)
		}
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = genCloneAny(val)
		}
		return out
	case []map[string]any:
		if x == nil {
			return []map[string]any(nil)
		}
		out := make([]map[string]any, len(x))
		for i, item := range x {
			if item != nil {
				out[i] = genCloneAny(item).(map[string]any)
			}
		}
		return out
	case []any:
		if x == nil {
			return []any(nil)
		}
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = genCloneAny(item)
		}
		return out
	case []byte:
		if x == nil {
			return []byte(nil)
		}
		out := make([]byte, len(x))
		copy(out, x)
		return out
	case []string:
		if x == nil {
			return []string(nil)
		}
		out := make([]string, len(x))
		copy(out, x)
		return out
	default:
		return v
	}
}

`

const hashAnyHelper = `func genHashAny(h hash.Hash, v any) {
	switch x := v.(type) {
	case nil:
		_, _ = h.Write([]byte{0})
	case bool:
		_, _ = h.Write([]byte{1})
		if x {
			_, _ = h.Write([]byte{1})
		} else {
			_, _ = h.Write([]byte{0})
		}
	case string:
		_, _ = h.Write([]byte{2})
		genHashString(h, x)
	case int:
		_, _ = h.Write([]byte{3})
		genHashInt64(h, int64(x))
	case int64:
		_, _ = h.Write([]byte{4})
		genHashInt64(h, x)
	case uint64:
		_, _ = h.Write([]byte{5})
		genHashUint64(h, x)
	case float64:
		_, _ = h.Write([]byte{6})
		genHashUint64(h, math.Float64bits(x))
	case map[string]any:
		_, _ = h.Write([]byte{7})
		if x == nil {
			_, _ = h.Write([]byte{0})
			return
		}
		_, _ = h.Write([]byte{1})
		genHashUint64(h, uint64(len(x)))
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			genHashString(h, k)
			genHashAny(h, x[k])
		}
	case []any:
		_, _ = h.Write([]byte{8})
		if x == nil {
			_, _ = h.Write([]byte{0})
			return
		}
		_, _ = h.Write([]byte{1})
		genHashUint64(h, uint64(len(x)))
		for _, item := range x {
			genHashAny(h, item)
		}
	default:
		_, _ = h.Write([]byte{9})
		genHashString(h, fmt.Sprintf("%T:%v", v, reflect.ValueOf(v)))
	}
}
`
