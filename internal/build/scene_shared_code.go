package build

// Scene bank code coalescing.
//
// Multi-scene cartridges transpile every scene independently, so a Lua module
// required by several scenes is emitted once per bank and pays ROM for every
// copy. shareSceneCode moves an explicitly opted-in set of generated functions
// into a single `sharedcode` package, but only for the narrow shape the
// transpiler emits for pure scalar Lua helpers: a (g *Game) method whose
// receiver and rt.Context are unused, whose parameters and result are
// rt.Number, and whose body is locals, ifs and returns over numeric operators,
// a whitelist of rt.Number methods, a whitelist of generated numeric helpers
// and calls to other opted-in methods.
//
// Everything outside that shape is rejected and stays bank-local. Acceptance
// is per name and across banks: every bank that defines the name has to emit
// the same function (compared after normalizing the transpiler's numbered
// temporaries away), otherwise the name is dropped entirely. The shared
// function keeps neither receiver nor context, so the Go compiler re-checks
// the "no bank state, no c" claim on every build.

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"slices"
	"strings"
)

const (
	// SharedCodeDir is the directory, relative to the generated module root,
	// that receives the shared source file returned by shareSceneCode.
	SharedCodeDir = "sharedcode"
	// SharedCodeFile is the file name to use inside SharedCodeDir.
	SharedCodeFile = "shared.go"
	// SharedCodePackage is the package clause of the shared source file.
	SharedCodePackage = "sharedcode"
	// SharedCodeImport is the import path banks use to reach the shared package.
	SharedCodeImport = "mtile-generated/" + SharedCodeDir

	sharedCodePrefix = "Shared_"
)

// sharedNumberMethods are value-receiver rt.Number methods that compute their
// result from the receiver and arguments alone.
var sharedNumberMethods = map[string]bool{
	"Mul": true, "Div": true, "IDiv": true, "Mod": true,
	"Flr": true, "Ceil": true, "Abs": true, "Sgn": true, "Int": true,
	"Band": true, "Bor": true, "Bxor": true, "Shl": true, "Shr": true,
}

// sharedHelperFuncs names package-level numeric helpers the transpiler emits
// identically into every bank. Membership only makes a helper eligible; its
// declaration still has to be byte-identical in every participating bank.
var sharedHelperFuncs = map[string]bool{
	"gluNumberDivPow2": true, "gluNumberDivThreeHalves": true,
	"gluNumberModPow2": true,
}

var sharedBinaryOps = map[token.Token]bool{
	token.ADD: true, token.SUB: true, token.MUL: true, token.QUO: true, token.REM: true,
	token.AND: true, token.OR: true, token.XOR: true, token.SHL: true, token.SHR: true, token.AND_NOT: true,
	token.EQL: true, token.NEQ: true, token.LSS: true, token.LEQ: true, token.GTR: true, token.GEQ: true,
	token.LAND: true, token.LOR: true,
}

// shareSceneCode coalesces the opted-in generated functions of banks into a
// single `sharedcode` package.
//
// banks holds the generated Go source of each scene bank, in bank order. names
// holds the opted-in function names as the group-shared Lua source declares
// them (a Lua `a.b` / `a:b` name is folded to the generated `a_b` form).
//
// updated mirrors banks: entries that lost a body to the shared package are
// rewritten by source splicing, every other entry is returned untouched.
// shared is a complete, gofmt-ed source file for package sharedcode, or "" when
// nothing could be proven safe - in which case updated is banks unchanged.
func shareSceneCode(banks []string, names []string) (updated []string, shared string, err error) {
	wanted := sharedWantedNames(names)
	if len(wanted) == 0 || len(banks) < 2 {
		return banks, "", nil
	}
	parsed := make([]*sharedBank, len(banks))
	for i, src := range banks {
		if parsed[i], err = parseSharedBank(src); err != nil {
			return nil, "", fmt.Errorf("share scene code: bank %d: %w", i, err)
		}
	}
	picked, helpers := sharedPick(parsed, wanted)
	if len(picked) == 0 {
		return banks, "", nil
	}
	if shared, err = renderSharedFile(parsed, picked, helpers); err != nil {
		return nil, "", fmt.Errorf("share scene code: %w", err)
	}
	updated = slices.Clone(banks)
	for i, bank := range parsed {
		rewritten, err := bank.forward(picked)
		if err != nil {
			return nil, "", fmt.Errorf("share scene code: bank %d: %w", i, err)
		}
		updated[i] = rewritten
	}
	return updated, shared, nil
}

// sharedWantedNames folds Lua names to their generated Go spelling, keeps the
// caller's order and drops duplicates and anything that is not an identifier.
func sharedWantedNames(names []string) []string {
	out := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.NewReplacer(".", "_", ":", "_").Replace(strings.TrimSpace(raw))
		if !isSharedGoIdent(name) || slices.Contains(out, name) {
			continue
		}
		out = append(out, name)
	}
	return out
}

func isSharedGoIdent(s string) bool {
	if s == "" || s == "_" {
		return false
	}
	for i, r := range s {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		digit := i > 0 && r >= '0' && r <= '9'
		if r != '_' && !letter && !digit {
			return false
		}
	}
	return !token.Lookup(s).IsKeyword()
}

// sharedCandidate is one bank's accepted version of an opted-in function.
type sharedCandidate struct {
	decl    *ast.FuncDecl
	params  []string // original parameter names, for the forwarding call
	canon   string   // normalized declaration text, compared across banks
	calls   []string // other opted-in functions this body calls
	helpers []string // generated numeric helpers this body calls
}

type sharedBank struct {
	src     string
	fset    *token.FileSet
	file    *ast.File
	methods map[string]*ast.FuncDecl // (g *Game) methods, by name
	helpers map[string]*ast.FuncDecl // package-level funcs, by name
	found   map[string]*sharedCandidate
}

func parseSharedBank(src string) (*sharedBank, error) {
	fset := token.NewFileSet()
	// Default mode: the parser binds identifiers to *ast.Object, which is how
	// declared locals are matched across shadowing scopes below.
	file, err := parser.ParseFile(fset, "scene.go", src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	bank := &sharedBank{src: src, fset: fset, file: file,
		methods: map[string]*ast.FuncDecl{}, helpers: map[string]*ast.FuncDecl{},
		found: map[string]*sharedCandidate{}}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Recv == nil {
			bank.helpers[fn.Name.Name] = fn
		} else if isGameReceiver(fn.Recv) {
			bank.methods[fn.Name.Name] = fn
		}
	}
	return bank, nil
}

func isGameReceiver(recv *ast.FieldList) bool {
	if len(recv.List) != 1 {
		return false
	}
	star, ok := recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	name, ok := star.X.(*ast.Ident)
	return ok && name.Name == "Game"
}

// sharedPick returns the opted-in names that every defining bank agrees on,
// together with the generated helpers those bodies need. A name is kept only
// when at least two banks define it, no bank's definition is rejected or
// differs, and every function and helper it calls is kept too.
func sharedPick(banks []*sharedBank, wanted []string) (picked []string, helpers []string) {
	ok := map[string]bool{}
	for _, name := range wanted {
		canon, count := "", 0
		for _, bank := range banks {
			decl, has := bank.methods[name]
			if !has {
				continue
			}
			candidate, err := vetSharedFunc(bank.fset, decl, wanted)
			if err != nil || (count > 0 && candidate.canon != canon) {
				count = 0 // one disagreeing or unsafe copy rejects the name
				break
			}
			bank.found[name] = candidate
			canon, count = candidate.canon, count+1
		}
		ok[name] = count > 1
	}
	// A kept function may only call kept functions, so drop until stable.
	for changed := true; changed; {
		changed = false
		for name, keep := range ok {
			if !keep {
				continue
			}
			for _, bank := range banks {
				candidate := bank.found[name]
				if candidate == nil {
					continue
				}
				for _, callee := range candidate.calls {
					if !ok[callee] {
						ok[name], changed = false, true
					}
				}
			}
		}
	}
	for _, name := range wanted {
		if !ok[name] {
			continue
		}
		picked = append(picked, name)
		for _, bank := range banks {
			if candidate := bank.found[name]; candidate != nil {
				for _, helper := range candidate.helpers {
					if !slices.Contains(helpers, helper) {
						helpers = append(helpers, helper)
					}
				}
			}
		}
	}
	// A helper the banks do not agree on would leave the shared package with a
	// dangling call, so it takes the whole group down rather than one name.
	if agreed := sharedAgreedHelpers(banks, picked, helpers); len(agreed) == len(helpers) {
		return picked, agreed
	}
	return nil, nil
}

// sharedAgreedHelpers keeps the helpers whose declaration is present and
// identical in every bank that participates in sharing.
func sharedAgreedHelpers(banks []*sharedBank, picked, helpers []string) []string {
	kept := make([]string, 0, len(helpers))
	for _, helper := range helpers {
		text, agreed := "", true
		for _, bank := range banks {
			if !bank.participates(picked) {
				continue
			}
			decl, has := bank.helpers[helper]
			if !has || !isClosedNumericHelper(decl) {
				agreed = false
				break
			}
			current := sharedNodeText(bank.fset, decl)
			if text != "" && current != text {
				agreed = false
				break
			}
			text = current
		}
		if agreed && text != "" {
			kept = append(kept, helper)
		}
	}
	return kept
}

func (b *sharedBank) participates(picked []string) bool {
	for _, name := range picked {
		if b.found[name] != nil {
			return true
		}
	}
	return false
}

// isClosedNumericHelper checks that a whitelisted helper really is closed over
// nothing: every bare identifier in the body must resolve to a declaration of
// the helper itself (parameter or local), the few numeric builtins the
// generated helpers need, or the rt package qualifier. A bare reference to any
// outside symbol would not survive the copy into the shared package.
func isClosedNumericHelper(decl *ast.FuncDecl) bool {
	closed := decl.Recv == nil && decl.Body != nil
	if !closed {
		return false
	}
	low, high := decl.Pos(), decl.End()
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SelectorExpr:
			// rt.Number is the one qualified name the helpers may mention; its
			// identifiers are package-qualified, not bare, so skip them.
			pkg, ok := node.X.(*ast.Ident)
			if !ok || pkg.Name != "rt" || node.Sel.Name != "Number" {
				closed = false
			}
			return false
		case *ast.Ident:
			if obj := node.Obj; obj != nil && obj.Pos() >= low && obj.Pos() < high {
				return false
			}
			switch node.Name {
			case "uint32", "uint64":
			default:
				closed = false
			}
			return false
		}
		return closed
	})
	return closed
}

// vetSharedFunc accepts decl only if it has the generated pure-scalar shape,
// and normalizes it in place: declared locals become v0..vN by object identity
// (so shadowing stays distinct and the transpiler's numbering stops mattering)
// and calls to other opted-in methods lose their receiver and context.
func vetSharedFunc(fset *token.FileSet, decl *ast.FuncDecl, wanted []string) (*sharedCandidate, error) {
	params, err := sharedNumberParams(decl)
	if err != nil {
		return nil, err
	}
	v := &sharedVetter{wanted: wanted, allowed: params, locals: make(sharedLocals)}
	if err := v.block(decl.Body); err != nil {
		return nil, err
	}
	signature := fmt.Sprintf("func %s%s(%s rt.Number) rt.Number",
		sharedCodePrefix, decl.Name.Name, strings.Join(params, ", "))
	if len(params) == 0 {
		signature = fmt.Sprintf("func %s%s() rt.Number", sharedCodePrefix, decl.Name.Name)
	}
	return &sharedCandidate{decl: decl, params: params, calls: v.calls, helpers: v.helpers,
		canon: signature + " " + sharedNodeText(fset, decl.Body)}, nil
}

// sharedNumberParams requires the generated signature: an unused *rt.Context
// first, then rt.Number parameters, and exactly one rt.Number result.
func sharedNumberParams(decl *ast.FuncDecl) ([]string, error) {
	if decl.Body == nil || decl.Type.TypeParams != nil {
		return nil, fmt.Errorf("%s: not a plain method body", decl.Name.Name)
	}
	results := decl.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!isSharedType(results.List[0].Type, "rt", "Number") {
		return nil, fmt.Errorf("%s: result is not a single rt.Number", decl.Name.Name)
	}
	fields := decl.Type.Params.List
	if len(fields) == 0 || len(fields[0].Names) != 1 || fields[0].Names[0].Name != "c" {
		return nil, fmt.Errorf("%s: first parameter is not c *rt.Context", decl.Name.Name)
	}
	star, ok := fields[0].Type.(*ast.StarExpr)
	if !ok || !isSharedType(star.X, "rt", "Context") {
		return nil, fmt.Errorf("%s: first parameter is not c *rt.Context", decl.Name.Name)
	}
	var params []string
	for _, field := range fields[1:] {
		if !isSharedType(field.Type, "rt", "Number") {
			return nil, fmt.Errorf("%s: parameter is not rt.Number", decl.Name.Name)
		}
		for _, name := range field.Names {
			params = append(params, name.Name)
		}
	}
	return params, nil
}

func isSharedType(expr ast.Expr, pkg, name string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	return ok && ident.Name == pkg
}

//nolint:staticcheck // Parser object identity resolves shadowing in the vetted scalar subset, which excludes composite literals.
type sharedLocals map[*ast.Object]string

type sharedVetter struct {
	wanted  []string
	allowed []string     // parameter names readable by the body
	locals  sharedLocals // declared locals, normalized by identity
	calls   []string
	helpers []string
}

func (v *sharedVetter) block(block *ast.BlockStmt) error {
	for _, stmt := range block.List {
		if err := v.stmt(stmt); err != nil {
			return err
		}
	}
	return nil
}

func (v *sharedVetter) stmt(stmt ast.Stmt) error {
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		return v.block(s)
	case *ast.ReturnStmt:
		if len(s.Results) != 1 {
			return fmt.Errorf("return does not yield exactly one value")
		}
		return v.expr(s.Results[0])
	case *ast.IfStmt:
		if s.Init != nil {
			return fmt.Errorf("if statement has an initializer")
		}
		if err := v.expr(s.Cond); err != nil {
			return err
		}
		if err := v.block(s.Body); err != nil {
			return err
		}
		if s.Else == nil {
			return nil
		}
		return v.stmt(s.Else)
	case *ast.AssignStmt:
		return v.assign(s)
	case *ast.DeclStmt:
		return v.varDecl(s)
	}
	return fmt.Errorf("unsupported statement %T", stmt)
}

// assign accepts `x := e`, `x = e` and `_ = x`, plus the compound numeric
// assignments; the left side is always a single local or the blank identifier.
func (v *sharedVetter) assign(s *ast.AssignStmt) error {
	if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return fmt.Errorf("multi-value assignment")
	}
	if s.Tok != token.DEFINE && s.Tok != token.ASSIGN && !sharedBinaryOps[assignOpToken(s.Tok)] {
		return fmt.Errorf("unsupported assignment operator %s", s.Tok)
	}
	target, ok := s.Lhs[0].(*ast.Ident)
	if !ok {
		return fmt.Errorf("assignment target is not an identifier")
	}
	if err := v.expr(s.Rhs[0]); err != nil {
		return err
	}
	if s.Tok == token.DEFINE {
		return v.declare(target)
	}
	return v.ident(target)
}

func assignOpToken(tok token.Token) token.Token {
	if tok >= token.ADD_ASSIGN && tok <= token.AND_NOT_ASSIGN {
		return tok - (token.ADD_ASSIGN - token.ADD)
	}
	return token.ILLEGAL
}

// varDecl accepts the generated `var l_name_1 rt.Number = expr` form.
func (v *sharedVetter) varDecl(s *ast.DeclStmt) error {
	decl, ok := s.Decl.(*ast.GenDecl)
	if !ok || decl.Tok != token.VAR || len(decl.Specs) != 1 {
		return fmt.Errorf("unsupported declaration")
	}
	spec := decl.Specs[0].(*ast.ValueSpec)
	if len(spec.Names) != 1 || len(spec.Values) != 1 || !isSharedType(spec.Type, "rt", "Number") {
		return fmt.Errorf("unsupported variable declaration")
	}
	if err := v.expr(spec.Values[0]); err != nil {
		return err
	}
	return v.declare(spec.Names[0])
}

func (v *sharedVetter) declare(ident *ast.Ident) error {
	if ident.Name == "_" {
		return nil
	}
	if ident.Obj == nil {
		return fmt.Errorf("local %s is not bound to a declaration", ident.Name)
	}
	if _, known := v.locals[ident.Obj]; !known {
		v.locals[ident.Obj] = fmt.Sprintf("v%d", len(v.locals))
	}
	ident.Name = v.locals[ident.Obj]
	return nil
}

func (v *sharedVetter) ident(ident *ast.Ident) error {
	if name, known := v.locals[ident.Obj]; known {
		ident.Name = name
		return nil
	}
	if ident.Name == "_" || slices.Contains(v.allowed, ident.Name) {
		return nil
	}
	return fmt.Errorf("%s is not a parameter or a local of this function", ident.Name)
}

func (v *sharedVetter) expr(expr ast.Expr) error {
	switch e := expr.(type) {
	case *ast.Ident:
		return v.ident(e)
	case *ast.BasicLit:
		if e.Kind != token.INT {
			return fmt.Errorf("non-integer literal %s", e.Value)
		}
		return nil
	case *ast.ParenExpr:
		return v.expr(e.X)
	case *ast.UnaryExpr:
		if e.Op != token.SUB && e.Op != token.ADD && e.Op != token.XOR && e.Op != token.NOT {
			return fmt.Errorf("unsupported unary operator %s", e.Op)
		}
		return v.expr(e.X)
	case *ast.BinaryExpr:
		if !sharedBinaryOps[e.Op] {
			return fmt.Errorf("unsupported binary operator %s", e.Op)
		}
		if err := v.expr(e.X); err != nil {
			return err
		}
		return v.expr(e.Y)
	case *ast.CallExpr:
		return v.call(e)
	}
	return fmt.Errorf("unsupported expression %T", expr)
}

// call accepts rt.Number conversions, rt.Number methods, whitelisted generated
// numeric helpers, and calls to other opted-in methods - which it rewrites to
// their shared, receiverless, context-free form.
func (v *sharedVetter) call(call *ast.CallExpr) error {
	if call.Ellipsis != token.NoPos {
		return fmt.Errorf("variadic call")
	}
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if !sharedHelperFuncs[fun.Name] {
			return fmt.Errorf("call to %s is not a shareable numeric helper", fun.Name)
		}
		if !slices.Contains(v.helpers, fun.Name) {
			v.helpers = append(v.helpers, fun.Name)
		}
		return v.args(call.Args)
	case *ast.SelectorExpr:
		receiver, isIdent := fun.X.(*ast.Ident)
		switch {
		case isIdent && receiver.Name == "rt":
			if fun.Sel.Name != "Number" || len(call.Args) != 1 {
				return fmt.Errorf("unsupported rt.%s call", fun.Sel.Name)
			}
			return v.expr(call.Args[0])
		case isIdent && receiver.Name == "g":
			return v.sharedMethodCall(call, fun)
		case sharedNumberMethods[fun.Sel.Name]:
			if err := v.expr(fun.X); err != nil {
				return err
			}
			return v.args(call.Args)
		}
	}
	return fmt.Errorf("unsupported call")
}

// sharedMethodCall rewrites `g.other(c, x, y)` into `Shared_other(x, y)`, which
// is only sound because other is opted in too and is re-checked on its own.
func (v *sharedVetter) sharedMethodCall(call *ast.CallExpr, fun *ast.SelectorExpr) error {
	name := fun.Sel.Name
	if !slices.Contains(v.wanted, name) {
		return fmt.Errorf("call to g.%s is not opted in", name)
	}
	if len(call.Args) == 0 {
		return fmt.Errorf("call to g.%s has no context argument", name)
	}
	if context, ok := call.Args[0].(*ast.Ident); !ok || context.Name != "c" {
		return fmt.Errorf("call to g.%s does not pass c first", name)
	}
	if err := v.args(call.Args[1:]); err != nil {
		return err
	}
	if !slices.Contains(v.calls, name) {
		v.calls = append(v.calls, name)
	}
	fun.Sel.Name = sharedCodePrefix + name
	call.Fun, call.Args = fun.Sel, call.Args[1:]
	return nil
}

func (v *sharedVetter) args(args []ast.Expr) error {
	for _, arg := range args {
		if err := v.expr(arg); err != nil {
			return err
		}
	}
	return nil
}

func sharedNodeText(fset *token.FileSet, node ast.Node) string {
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, node); err != nil {
		return ""
	}
	return buf.String()
}

// renderSharedFile writes the sharedcode package: the agreed helpers verbatim,
// then one //go:noinline function per picked name, taken from the first bank
// that defined it (all defining banks agreed on the text).
func renderSharedFile(banks []*sharedBank, picked, helpers []string) (string, error) {
	var out strings.Builder
	out.WriteString("// Code generated by mtile. DO NOT EDIT.\n\npackage " + SharedCodePackage + "\n\n")
	out.WriteString("import rt \"github.com/drpaneas/mtile/runtime\"\n\n")
	for _, helper := range helpers {
		for _, bank := range banks {
			if decl, has := bank.helpers[helper]; has {
				out.WriteString(sharedNodeText(bank.fset, decl) + "\n\n")
				break
			}
		}
	}
	for _, name := range picked {
		for _, bank := range banks {
			if candidate := bank.found[name]; candidate != nil {
				out.WriteString("//go:noinline\n" + candidate.canon + "\n\n")
				break
			}
		}
	}
	formatted, err := format.Source([]byte(out.String()))
	if err != nil {
		return "", fmt.Errorf("format shared package: %w", err)
	}
	return string(formatted), nil
}

// forward replaces the body of every picked method in this bank with a call
// into the shared package, by splicing the generated source at the offsets of
// the bodies and of the import block. Every other byte is left alone.
func (b *sharedBank) forward(picked []string) (string, error) {
	type splice struct {
		from, to int
		text     string
	}
	var edits []splice
	for _, name := range picked {
		candidate := b.found[name]
		if candidate == nil {
			continue
		}
		body := candidate.decl.Body
		edits = append(edits, splice{b.offset(body.Pos()), b.offset(body.End()),
			fmt.Sprintf("{\n\treturn %s.%s%s(%s)\n}", SharedCodePackage, sharedCodePrefix, name,
				strings.Join(candidate.params, ", "))})
	}
	if len(edits) == 0 {
		return b.src, nil
	}
	imports := b.importBlockEnd()
	if imports < 0 {
		return "", fmt.Errorf("no parenthesized import block to extend")
	}
	edits = append(edits, splice{imports, imports,
		fmt.Sprintf("\t%s %q\n", SharedCodePackage, SharedCodeImport)})
	slices.SortFunc(edits, func(a, z splice) int { return z.from - a.from })
	out := b.src
	for _, edit := range edits {
		out = out[:edit.from] + edit.text + out[edit.to:]
	}
	return out, nil
}

func (b *sharedBank) offset(pos token.Pos) int { return b.fset.Position(pos).Offset }

// importBlockEnd is the offset of the closing paren of the import declaration,
// or -1 when the file has no parenthesized import block to splice into.
func (b *sharedBank) importBlockEnd() int {
	for _, decl := range b.file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if ok && gen.Tok == token.IMPORT && gen.Rparen.IsValid() {
			return b.offset(gen.Rparen)
		}
	}
	return -1
}
