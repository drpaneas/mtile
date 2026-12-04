package transpiler

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/luaparser"
)

type constantBinding struct {
	readOnly bool
	static   bool
	value    float64
}

type constantReplacement struct {
	slot *luaparser.Expr
	old  luaparser.Expr
}

type constantLowering struct {
	scopes       []map[string]constantBinding
	palette      []uint16
	colorSlots   map[int]int
	replacements []constantReplacement
	err          error
}

// lowerConstants validates writes to read-only bindings and replaces proven
// numeric reads before both renderer selection and generation. Restoring the
// AST lets the caller reuse it with a different active palette.
func lowerConstants(chunk *luaparser.Chunk, palette []uint16) (restore func(), err error) {
	w := constantLowering{palette: palette}
	w.pushScope()
	w.statements(chunk.Body)
	return func() {
		for _, replacement := range slices.Backward(w.replacements) {
			*replacement.slot = replacement.old
		}
	}, w.err
}

func (w *constantLowering) pushScope() {
	w.scopes = append(w.scopes, make(map[string]constantBinding))
}

func (w *constantLowering) popScope() { w.scopes = w.scopes[:len(w.scopes)-1] }

func (w *constantLowering) declare(name string, binding constantBinding) {
	w.scopes[len(w.scopes)-1][name] = binding
}

func (w *constantLowering) lookup(name string) (constantBinding, bool) {
	for _, scope := range slices.Backward(w.scopes) {
		if binding, exists := scope[name]; exists {
			return binding, true
		}
	}
	return constantBinding{}, false
}

func (w *constantLowering) rejectWrite(name string, at luaparser.Position) {
	binding, local := w.lookup(name)
	_, builtin := BuiltinColorConstants[name]
	if w.err == nil && (binding.readOnly || (!local && builtin)) {
		w.err = fmt.Errorf("transpiler: %s: [CONST_ASSIGN] cannot assign to constant %q", at, name)
	}
}

func (w *constantLowering) colorSlot(name string, auroraSlot int, at luaparser.Position) (int, bool) {
	if len(w.palette) == 0 {
		return auroraSlot, true
	}
	if w.colorSlots == nil {
		aurora := assetsync.CanonicalPaletteROM()
		w.colorSlots = make(map[int]int, len(BuiltinColorConstants))
		for _, slot := range BuiltinColorConstants {
			w.colorSlots[slot] = slices.Index(w.palette, aurora[slot])
		}
	}
	slot := w.colorSlots[auroraSlot]
	if slot < 0 {
		w.err = fmt.Errorf("transpiler: %s: [PALETTE_COLOR_MISSING] active palette has no Aurora color %q (Aurora slot %d). Select the stock aurora palette or add that swatch", at, name, auroraSlot)
		return 0, false
	}
	return slot, true
}

func (w *constantLowering) expr(slot *luaparser.Expr) {
	if w.err != nil {
		return
	}
	switch expr := (*slot).(type) {
	case *luaparser.VarExpr:
		binding, local := w.lookup(expr.Name)
		if !local {
			if auroraSlot, builtin := BuiltinColorConstants[expr.Name]; builtin {
				index, ok := w.colorSlot(expr.Name, auroraSlot, expr.Pos())
				binding = constantBinding{static: ok, value: float64(index)}
			}
		}
		if binding.static {
			value := binding.value
			w.replacements = append(w.replacements, constantReplacement{slot, expr})
			*slot = &luaparser.NumberExpr{NodeBase: expr.NodeBase, Value: value,
				Raw: strconv.FormatFloat(value, 'g', -1, 64), Integer: value == math.Trunc(value)}
		}
	case *luaparser.ParenExpr:
		w.expr(&expr.Expr)
	case *luaparser.UnaryExpr:
		w.expr(&expr.Expr)
	case *luaparser.BinaryExpr:
		w.expr(&expr.Left)
		w.expr(&expr.Right)
	case *luaparser.IndexExpr:
		w.expr(&expr.Base)
		w.expr(&expr.Key)
	case *luaparser.FieldExpr:
		w.expr(&expr.Base)
	case *luaparser.CallExpr:
		w.call(expr)
	case *luaparser.TableExpr:
		for _, field := range expr.Fields {
			w.expr(&field.Key)
			w.expr(&field.Value)
		}
	}
}

func (w *constantLowering) values(values []luaparser.Expr) {
	for i := range values {
		w.expr(&values[i])
	}
}

func (w *constantLowering) call(call *luaparser.CallExpr) {
	w.expr(&call.Callee)
	w.values(call.Args)
}

func (w *constantLowering) target(target *luaparser.Expr) {
	if variable, direct := (*target).(*luaparser.VarExpr); direct {
		w.rejectWrite(variable.Name, variable.Pos())
		return
	}
	// A const table still permits writes to its fields or indexed elements.
	w.expr(target)
}

func (w *constantLowering) block(block *luaparser.Block, bindings ...string) {
	w.pushScope()
	for _, name := range bindings {
		w.declare(name, constantBinding{})
	}
	w.statements(block.Body)
	w.popScope()
}

func (w *constantLowering) statements(stmts []luaparser.Stmt) {
	for _, stmt := range stmts {
		if w.err != nil {
			return
		}
		w.statement(stmt)
	}
}

func (w *constantLowering) statement(stmt luaparser.Stmt) {
	switch stmt := stmt.(type) {
	case *luaparser.LocalAssignStmt:
		// Every RHS resolves in the old environment. The declaration can
		// shadow a color or earlier local only after all initializers run.
		w.values(stmt.Values)
		for i, name := range stmt.Names {
			binding := constantBinding{readOnly: i < len(stmt.Const) && stmt.Const[i]}
			if binding.readOnly && i < len(stmt.Values) {
				value, literal := staticNumberLiteral(stmt.Values[i])
				binding.value = value
				binding.static = literal && !math.IsInf(value, 0) && !math.IsNaN(value)
			}
			w.declare(name, binding)
		}
	case *luaparser.AssignStmt:
		if stmt.CompoundTarget != nil {
			w.target(&stmt.CompoundTarget)
		}
		for i := range stmt.Targets {
			w.target(&stmt.Targets[i])
		}
		w.values(stmt.Values)
	case *luaparser.CallStmt:
		w.call(stmt.Call)
	case *luaparser.FunctionDeclStmt:
		w.function(stmt)
	case *luaparser.DoStmt:
		w.block(stmt.Body)
	case *luaparser.IfStmt:
		w.expr(&stmt.Condition)
		w.block(stmt.Then)
		for _, branch := range stmt.ElseIf {
			w.expr(&branch.Condition)
			w.block(branch.Body)
		}
		if stmt.Else != nil {
			w.block(stmt.Else)
		}
	case *luaparser.WhileStmt:
		w.expr(&stmt.Condition)
		w.block(stmt.Body)
	case *luaparser.RepeatStmt:
		w.pushScope()
		w.statements(stmt.Body.Body)
		w.expr(&stmt.Condition)
		w.popScope()
	case *luaparser.NumericForStmt:
		w.expr(&stmt.Init)
		w.expr(&stmt.Limit)
		w.expr(&stmt.Step)
		w.block(stmt.Body, stmt.Name)
	case *luaparser.GenericForStmt:
		w.values(stmt.Values)
		w.block(stmt.Body, stmt.Names...)
	case *luaparser.ReturnStmt:
		w.values(stmt.Values)
	}
}

func (w *constantLowering) function(stmt *luaparser.FunctionDeclStmt) {
	if stmt.Local {
		w.declare(stmt.Name[0], constantBinding{})
	} else if len(stmt.Name) == 1 && stmt.Method == "" {
		w.rejectWrite(stmt.Name[0], stmt.Pos())
	} else if _, local := w.lookup(stmt.Name[0]); !local {
		if _, builtin := BuiltinColorConstants[stmt.Name[0]]; builtin && w.err == nil {
			w.err = fmt.Errorf("transpiler: %s: [CONST_ASSIGN] cannot declare a function under color constant %q", stmt.Pos(), stmt.Name[0])
		}
	}
	params := stmt.Params
	if stmt.Method != "" {
		params = append([]string{"self"}, params...)
	}
	w.block(stmt.Body, params...)
}
