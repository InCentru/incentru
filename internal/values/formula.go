// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/operators"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
)

// A formula is a CEL expression that works out one value from what a task has at hand. It reads
// the four names of FormulaNames and nothing else: it calls no system, and the only day it knows
// is the one it is given. A number is a number whether it is written 1 or 1.0, and what is not
// there counts as an empty text, as in a spreadsheet.

// The names a formula and a text can read.
const (
	NameItem  = "item"
	NameAsk   = "ask"
	NameSteps = "steps"
	NameToday = "today"
)

// FormulaNames are the names a formula and a text can read.
var FormulaNames = []string{NameItem, NameAsk, NameSteps, NameToday}

// Limits on a formula and a text.
const (
	MaxFormula       = maxExprLen
	MaxFormulaResult = 64 << 10
	// MaxHiddenValue is the longest hidden value a formula takes, in bytes, and maxPlaces how often
	// it can name a value. Together they keep what EvalWhole makes of hidden values below
	// formulaMost, so how long they are never decides whether it can be worked out.
	MaxHiddenValue = 2000
	maxPlaces      = 100
	MaxText        = 1000
	formulaCost    = 100_000
	// formulaMost is the longest text or list one function makes on the way to the result.
	formulaMost = 1 << 20
)

// Named is a value a formula or a text names.
type Named struct {
	// Path starts with one of FormulaNames. The number of an item in a list is not in it.
	Path []string
	// Size says that only how many there are is read.
	Size bool
}

// MatchText is the fixed text around a single item field in a comparison key.
type MatchText struct {
	Prefix, Suffix string
}

// Formula is a formula ready to be worked out.
type Formula struct {
	Source string
	Refs   []Named
	// Copies are paths returned unchanged, on their own or as values in lists and objects.
	Copies [][]string
	// Whole says the result only puts whole values together: it changes capitals, accents and
	// spaces, and never takes a part of a value, compares it or counts with it.
	Whole bool
	// Match is nil unless the formula reads one item field, optionally
	// adding fixed text before or after it.
	Match *MatchText
	// Texts are the fixed texts in it.
	Texts []string

	program cel.Program
	// free is the program without a limit on what it costs, when Whole.
	free cel.Program
	fill [][]string
}

// Why a formula could not be worked out. None of them says anything of the values.
var (
	ErrFormulaSize  = errors.New("the result is too large")
	ErrFormulaCost  = errors.New("it takes too long")
	ErrFormulaKind  = errors.New("something in it is missing or is not of the kind it needs")
	ErrFormulaZero  = errors.New("it divides by zero")
	ErrFormulaIndex = errors.New("the list has fewer items")
)

// element stands in a path for an item of a list.
const element = "[]"

// formulaFuncs are the functions a formula has besides those of CEL, by how many values they take.
var formulaFuncs = map[string][]int{
	"lower": {1}, "upper": {1}, "capital": {1}, "plain": {1}, "trim": {1}, "string": {1}, "number": {1}, "size": {1},
	"first": {2}, "part": {3}, "split": {2}, "join": {2}, "replace": {3}, "day": {1, 2}, "date": {2},
}

// wholeFuncs are those that keep a value whole.
var wholeFuncs = []string{"lower", "upper", "capital", "plain", "trim", "string"}

var formulaOps = map[string]string{
	operators.Add: "@add", operators.Subtract: "@subtract", operators.Multiply: "@multiply",
	operators.Divide: "@divide", operators.Modulo: "@modulo", operators.Negate: "@negate",
}

var formulas sync.Map // source → *Formula

// ParseFormula reads a formula and says what is wrong with it.
func ParseFormula(source string) (*Formula, error) {
	if f, ok := formulas.Load(source); ok {
		return f.(*Formula), nil
	}
	if err := checkComplexity(source); err != nil {
		return nil, err
	}
	if err := noComments(source); err != nil {
		return nil, err
	}
	env, err := formulaEnv()
	if err != nil {
		return nil, err
	}
	parsed, iss := env.Parse(source)
	if iss.Err() != nil {
		return nil, errorf("%s", celProblem(iss))
	}
	f := &Formula{Source: source}
	w := formulaWalk{f: f, make: ast.NewExprFactory(), id: ast.MaxID(parsed.NativeRep()) + 1}
	root := parsed.NativeRep().Expr()
	f.Whole = whole(root, nil)
	if f.Whole {
		f.Match = matchText(root)
	}
	w.visit(root, map[string][]string{})
	if w.err != nil {
		return nil, w.err
	}
	f.copies(root)
	checked, iss := env.Check(parsed)
	if iss.Err() != nil {
		return nil, errorf("%s", celProblem(iss))
	}
	f.program, err = env.Program(checked, cel.CostLimit(formulaCost), formulaCosts, cel.InterruptCheckFrequency(100))
	if err != nil {
		return nil, errorf("%s", err)
	}
	if f.Whole {
		if f.free, err = env.Program(checked, cel.InterruptCheckFrequency(100)); err != nil {
			return nil, errorf("%s", err)
		}
	}
	formulas.Store(source, f)
	return f, nil
}

func celProblem(iss *cel.Issues) string {
	for _, e := range iss.Errors() {
		msg, _, _ := strings.Cut(e.Message, "\n")
		msg = strings.ReplaceAll(msg, "@", "")
		return strings.ReplaceAll(msg, "undeclared reference to", "there is no") // the first is enough
	}
	return "it cannot be read"
}

// Reads says the formula reads the name, one of FormulaNames.
func (f *Formula) Reads(name string) bool {
	return slices.ContainsFunc(f.Refs, func(r Named) bool { return r.Path[0] == name })
}

// Eval works out the formula. names holds a value for each of FormulaNames it reads. The result is
// as JSON gives it.
func (f *Formula) Eval(ctx context.Context, names map[string]any) (any, error) {
	return f.eval(ctx, f.program, names, MaxFormulaResult)
}

// EvalWhole is Eval for a formula that is Whole and reads hidden values, none of them longer than
// MaxHiddenValue. blanked are the names with the hidden values left empty. Only what is not hidden
// counts towards the limits: whether they were reached would tell how long a hidden value is.
func (f *Formula) EvalWhole(ctx context.Context, names, blanked map[string]any) (any, error) {
	if !f.Whole {
		return nil, ErrFormulaKind
	}
	if _, err := f.eval(ctx, f.program, blanked, MaxFormulaResult); err != nil {
		return nil, err
	}
	return f.eval(ctx, f.free, names, math.MaxInt)
}

func (f *Formula) eval(ctx context.Context, program cel.Program, names map[string]any, most int) (any, error) {
	vars := make(map[string]any, len(FormulaNames))
	for _, n := range FormulaNames {
		vars[n] = names[n]
	}
	for _, path := range f.fill {
		vars[path[0]], _ = withPath(vars[path[0]], path[1:])
	}
	out, _, err := program.ContextEval(ctx, vars)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, formulaError(err)
	}
	v, err := native(out)
	if err != nil {
		return nil, ErrFormulaKind
	}
	raw, err := json.Marshal(v)
	switch {
	case err != nil:
		return nil, ErrFormulaKind
	case len(raw) > most:
		return nil, ErrFormulaSize
	}
	var clean any
	if err := json.Unmarshal(raw, &clean); err != nil {
		return nil, ErrFormulaKind
	}
	return clean, nil
}

func formulaError(err error) error {
	msg := err.Error()
	for _, known := range []error{ErrFormulaSize, ErrFormulaZero, ErrFormulaKind} {
		if strings.Contains(msg, known.Error()) {
			return known
		}
	}
	switch {
	case strings.Contains(msg, "cost limit"):
		return ErrFormulaCost
	case strings.Contains(msg, "division by zero"), strings.Contains(msg, "modulus by zero"):
		return ErrFormulaZero
	case strings.Contains(msg, "index out of"):
		return ErrFormulaIndex
	}
	return ErrFormulaKind
}

// withPath is v with nothing where the path leads to a place that is not there, and whether that
// is another value than v, which is not changed.
func withPath(v any, path []string) (any, bool) {
	if len(path) == 0 {
		return v, false
	}
	switch x := v.(type) {
	case nil:
		if path[0] == element {
			return nil, false
		}
		inner, _ := withPath(nil, path[1:])
		return map[string]any{path[0]: inner}, true
	case map[string]any:
		old, ok := x[path[0]]
		filled, changed := withPath(old, path[1:])
		if path[0] == element || ok && !changed {
			return v, false
		}
		out := make(map[string]any, len(x)+1)
		for k, y := range x {
			out[k] = y
		}
		out[path[0]] = filled
		return out, true
	case []any:
		if path[0] != element {
			return v, false
		}
		var out []any
		for i, y := range x {
			if filled, changed := withPath(y, path[1:]); changed {
				if out == nil {
					out = slices.Clone(x)
				}
				out[i] = filled
			}
		}
		if out != nil {
			return out, true
		}
	}
	return v, false
}

// formulaWalk notes what a formula reads and puts incentru's functions in place of CEL's where the
// two differ.
type formulaWalk struct {
	f    *Formula
	make ast.ExprFactory
	id   int64
	err  error
	loop int
	// places counts the values it names, also those it names again.
	places int
}

func (w *formulaWalk) fail(format string, args ...any) {
	if w.err == nil {
		w.err = errorf(format, args...)
	}
}

func (w *formulaWalk) next() int64 { w.id++; return w.id }

// placeOf is the path the expression names, with element for an item of a list. vars are the names
// of the macros around it, with the path of what they go through.
func placeOf(e ast.Expr, vars map[string][]string) ([]string, bool) {
	switch e.Kind() {
	case ast.IdentKind:
		if p, ok := vars[e.AsIdent()]; ok {
			return p, p != nil
		}
		return []string{e.AsIdent()}, slices.Contains(FormulaNames, e.AsIdent())
	case ast.SelectKind:
		s := e.AsSelect()
		if s.IsTestOnly() {
			return nil, false
		}
		p, ok := placeOf(s.Operand(), vars)
		return append(slices.Clone(p), s.FieldName()), ok
	case ast.CallKind:
		c := e.AsCall()
		if c.FunctionName() != operators.Index || c.Args()[1].Kind() != ast.LiteralKind {
			return nil, false
		}
		p, ok := placeOf(c.Args()[0], vars)
		switch k := c.Args()[1].AsLiteral().(type) {
		case types.String:
			return append(slices.Clone(p), string(k)), ok
		case types.Int:
			return append(slices.Clone(p), element), ok
		}
	}
	return nil, false
}

func (f *Formula) copies(e ast.Expr) {
	switch e.Kind() {
	case ast.ListKind:
		for _, x := range e.AsList().Elements() {
			f.copies(x)
		}
	case ast.MapKind:
		for _, x := range e.AsMap().Entries() {
			f.copies(x.AsMapEntry().Value())
		}
	default:
		if path, ok := placeOf(e, nil); ok && !slices.Contains(path, element) && !slices.ContainsFunc(f.Copies, func(p []string) bool { return slices.Equal(p, path) }) {
			f.Copies = append(f.Copies, path)
		}
	}
}

// add notes that the formula reads the path.
func (w *formulaWalk) add(path []string, size bool) {
	if w.places++; w.places > maxPlaces {
		w.fail("it names values more than %d times", maxPlaces)
		return
	}
	named := slices.DeleteFunc(slices.Clone(path), func(k string) bool { return k == element })
	switch {
	case path[0] == NameToday && len(path) > 1:
		w.fail("today is a date and has no %s", pyRepr(path[1]))
		return
	case path[0] == NameSteps && len(path) < 2, path[0] == NameAsk && len(path) != 2:
		w.fail("write %s.<key>, with the key of one of them", path[0])
		return
	}
	if !slices.ContainsFunc(w.f.fill, func(p []string) bool { return slices.Equal(p, path) }) {
		w.f.fill = append(w.f.fill, path)
	}
	r := Named{Path: named, Size: size}
	if !slices.ContainsFunc(w.f.Refs, func(x Named) bool { return x.Size == r.Size && slices.Equal(x.Path, r.Path) }) {
		w.f.Refs = append(w.f.Refs, r)
	}
}

func (w *formulaWalk) visit(e ast.Expr, vars map[string][]string) {
	if w.err != nil {
		return
	}
	if p, ok := placeOf(e, vars); ok {
		w.add(p, false)
		return
	}
	switch e.Kind() {
	case ast.LiteralKind:
		if s, ok := e.AsLiteral().(types.String); ok {
			w.f.Texts = append(w.f.Texts, string(s))
		}
	case ast.SelectKind:
		s := e.AsSelect()
		w.visitSelect(e, s, vars)
	case ast.ListKind:
		for _, x := range e.AsList().Elements() {
			w.visit(x, vars)
		}
	case ast.MapKind:
		for _, x := range e.AsMap().Entries() {
			w.visit(x.AsMapEntry().Key(), vars)
			w.visit(x.AsMapEntry().Value(), vars)
		}
	case ast.StructKind:
		w.fail("a formula makes objects as {'key': value}")
	case ast.CallKind:
		w.visitCall(e, vars)
	case ast.ComprehensionKind:
		w.visitMacro(e.AsComprehension(), vars)
	}
}

func (w *formulaWalk) visitSelect(e ast.Expr, s ast.SelectExpr, vars map[string][]string) {
	if !s.IsTestOnly() {
		w.visit(s.Operand(), vars)
		return
	}
	// has(x) holds when there is something there.
	field := w.make.NewSelect(w.next(), s.Operand(), s.FieldName())
	w.visit(field, vars)
	e.SetKindCase(w.make.NewCall(e.ID(), operators.NotEquals, field, w.make.NewLiteral(w.next(), types.NullValue)))
}

func (w *formulaWalk) visitCall(e ast.Expr, vars map[string][]string) {
	c := e.AsCall()
	name, args := c.FunctionName(), c.Args()
	counts, own := formulaFuncs[name]
	if c.IsMemberFunction() {
		if own {
			args = append([]ast.Expr{c.Target()}, args...)
		} else {
			w.visit(c.Target(), vars)
		}
	}
	if own && !slices.Contains(counts, len(args)) {
		w.fail("%s takes %s", name, valuesWord(counts))
		return
	}
	if name == "size" {
		if p, ok := placeOf(args[0], vars); ok {
			w.add(p, true)
			e.SetKindCase(w.make.NewCall(e.ID(), "@size", args...))
			return
		}
	}
	for _, a := range args {
		w.visit(a, vars)
	}
	switch op := formulaOps[name]; {
	case op != "":
		e.SetKindCase(w.make.NewCall(e.ID(), op, args...))
	case own:
		e.SetKindCase(w.make.NewCall(e.ID(), "@"+name, args...))
	}
}

func valuesWord(counts []int) string {
	out := make([]string, len(counts))
	for i, n := range counts {
		out[i] = strconv.Itoa(n)
	}
	if len(out) == 1 && counts[0] == 1 {
		return "1 value"
	}
	return strings.Join(out, " or ") + " values"
}

func (w *formulaWalk) visitMacro(m ast.ComprehensionExpr, vars map[string][]string) {
	if w.loop++; w.loop > maxMacros {
		w.fail("it goes through lists more than %d times", maxMacros)
		return
	}
	if slices.Contains(FormulaNames, m.IterVar()) || m.HasIterVar2() && slices.Contains(FormulaNames, m.IterVar2()) {
		w.fail("%s already means something else: use another name", pyRepr(m.IterVar()))
		return
	}
	place, placed := placeOf(m.IterRange(), vars)
	if placed {
		w.add(place, true) // of each thing, only what the macro names is read
	} else {
		w.visit(m.IterRange(), vars)
	}
	inner := make(map[string][]string, len(vars)+2)
	for k, p := range vars {
		inner[k] = p
	}
	inner[m.IterVar()], inner[m.AccuVar()] = nil, nil
	if placed {
		inner[m.IterVar()] = append(slices.Clone(place), element)
	}
	if m.HasIterVar2() {
		inner[m.IterVar2()] = nil
	}
	w.visit(m.AccuInit(), inner)
	w.visit(m.LoopCondition(), inner)
	w.visitStep(m.LoopStep(), m.AccuVar(), inner)
	w.visit(m.Result(), inner)
}

// visitStep visits a macro's step. The list a macro makes grows by CEL's own +, which doesn't copy
// it each time.
func (w *formulaWalk) visitStep(e ast.Expr, accu string, vars map[string][]string) {
	if e.Kind() == ast.CallKind {
		c := e.AsCall()
		switch args := c.Args(); {
		case c.FunctionName() == operators.Conditional:
			w.visit(args[0], vars)
			w.visitStep(args[1], accu, vars)
			w.visitStep(args[2], accu, vars)
			return
		case c.FunctionName() == operators.Add && args[0].Kind() == ast.IdentKind && args[0].AsIdent() == accu:
			w.visit(args[1], vars)
			return
		}
	}
	w.visit(e, vars)
}

// SameMatch says two sides of a comparison each match by one item field with the same fixed text
// around it. A nil formula stands for a field alone.
func SameMatch(first, second *Formula) bool {
	var text [2]MatchText
	for i, f := range []*Formula{first, second} {
		if f == nil {
			continue
		}
		if f.Match == nil {
			return false
		}
		text[i] = *f.Match
	}
	return text[0] == text[1]
}

// matchText checks each occurrence in the expression. Refs lists a field
// just once even when the formula uses it twice. Only string literals can
// accompany the field, since + can also add numbers or join lists.
func matchText(root ast.Expr) *MatchText {
	var text MatchText
	found := false
	var visit func(ast.Expr) bool
	visit = func(e ast.Expr) bool {
		if e.Kind() == ast.CallKind && e.AsCall().FunctionName() == operators.Add {
			args := e.AsCall().Args()
			return visit(args[0]) && visit(args[1])
		}
		if e.Kind() == ast.LiteralKind {
			word, ok := e.AsLiteral().(types.String)
			if found {
				text.Suffix += string(word)
			} else {
				text.Prefix += string(word)
			}
			return ok
		}
		path, ok := placeOf(e, nil)
		if found || !ok || len(path) < 2 || path[0] != NameItem {
			return false
		}
		found = true
		return true
	}
	if visit(root) && found {
		return &text
	}
	return nil
}

// whole says the expression only puts whole values together. vars are as placeOf has them.
func whole(e ast.Expr, vars map[string][]string) bool {
	if _, ok := placeOf(e, vars); ok {
		return true
	}
	all := func(list []ast.Expr) bool {
		return !slices.ContainsFunc(list, func(x ast.Expr) bool { return !whole(x, vars) })
	}
	switch e.Kind() {
	case ast.LiteralKind:
		return true
	case ast.ListKind:
		return all(e.AsList().Elements())
	case ast.MapKind:
		return !slices.ContainsFunc(e.AsMap().Entries(), func(x ast.EntryExpr) bool {
			return x.AsMapEntry().Key().Kind() != ast.LiteralKind || !whole(x.AsMapEntry().Value(), vars)
		})
	case ast.CallKind:
		c := e.AsCall()
		if c.FunctionName() != operators.Add && !slices.Contains(wholeFuncs, c.FunctionName()) {
			return false
		}
		return (!c.IsMemberFunction() || whole(c.Target(), vars)) && all(c.Args())
	case ast.ComprehensionKind:
		return wholeMap(e.AsComprehension(), vars)
	}
	return false
}

// wholeMap says the macro is list.map(x, y) with a y that is whole. It gives one value for each
// thing, whatever they are; with a condition, or as any other macro, it would pick by them.
func wholeMap(m ast.ComprehensionExpr, vars map[string][]string) bool {
	place, ok := placeOf(m.IterRange(), vars)
	if !ok || m.HasIterVar2() || m.AccuInit().Kind() != ast.ListKind || m.AccuInit().AsList().Size() != 0 ||
		m.LoopCondition().Kind() != ast.LiteralKind || m.LoopStep().Kind() != ast.CallKind ||
		m.Result().Kind() != ast.IdentKind || m.Result().AsIdent() != m.AccuVar() {
		return false
	}
	step := m.LoopStep().AsCall()
	args := step.Args()
	if step.FunctionName() != operators.Add || len(args) != 2 || args[0].Kind() != ast.IdentKind || args[0].AsIdent() != m.AccuVar() ||
		args[1].Kind() != ast.ListKind {
		return false
	}
	inner := map[string][]string{m.IterVar(): append(slices.Clone(place), element), m.AccuVar(): nil}
	for k, p := range vars {
		if _, ok := inner[k]; !ok {
			inner[k] = p
		}
	}
	return whole(args[1], inner)
}

// PlainWord is a plain value as text: nothing as an empty text, and a number as a person writes it.
func PlainWord(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case int64:
		return strconv.FormatInt(x, 10), true
	}
	return "", false
}

func wordOf(v ref.Val) (string, bool) {
	switch x := v.(type) {
	case types.Null, types.String, types.Bool, types.Int, types.Double:
		n, _ := native(x)
		return PlainWord(n)
	case types.Uint:
		return strconv.FormatUint(uint64(x), 10), true
	}
	return "", false
}

func floatOf(v ref.Val) (float64, bool) {
	switch x := v.(type) {
	case types.Int:
		return float64(x), true
	case types.Uint:
		return float64(x), true
	case types.Double:
		return float64(x), true
	}
	return 0, false
}

func bad(err error) ref.Val { return types.WrapErr(err) }

func textVal(s string) ref.Val {
	if len(s) > formulaMost {
		return bad(ErrFormulaSize)
	}
	return types.String(s)
}

// addVals is + of a formula: lists are joined, numbers added up, and anything else is put one after
// the other as text.
func addVals(a, b ref.Val) ref.Val {
	x, okx := floatOf(a)
	y, oky := floatOf(b)
	if okx && oky {
		return types.Double(x + y)
	}
	s, oks := wordOf(a)
	t, okt := wordOf(b)
	if oks && okt {
		return textVal(s + t)
	}
	if l, ok := a.(traits.Lister); ok {
		if m, ok := b.(traits.Lister); ok {
			return l.Add(m)
		}
	}
	if l, ok := a.(traits.Adder); ok && !oks {
		return l.Add(b)
	}
	return bad(ErrFormulaKind)
}

func arithmetic(of func(x, y float64) (float64, error)) func(a, b ref.Val) ref.Val {
	return func(a, b ref.Val) ref.Val {
		x, okx := floatOf(a)
		y, oky := floatOf(b)
		if !okx || !oky {
			if s, ok := a.(traits.Subtractor); ok && !okx {
				if d, ok := b.(types.Duration); ok {
					return s.Subtract(d)
				}
			}
			return bad(ErrFormulaKind)
		}
		n, err := of(x, y)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return bad(ErrFormulaZero)
		}
		return types.Double(n)
	}
}

func onText(name string) func(ref.Val) ref.Val {
	return func(v ref.Val) ref.Val {
		s, ok := wordOf(v)
		if !ok {
			return bad(ErrFormulaKind)
		}
		if name != "" {
			s, _ = ApplyTransforms(s, []string{name})
		}
		return textVal(s)
	}
}

func wholeNumber(v ref.Val) (int, bool) {
	n, ok := floatOf(v)
	return int(n), ok && n == math.Trunc(n) && math.Abs(n) < 1e9
}

func partOf(args ...ref.Val) ref.Val {
	s, ok := wordOf(args[0])
	from, ok1 := wholeNumber(args[1])
	to, ok2 := wholeNumber(args[2])
	if !ok || !ok1 || !ok2 || from < 0 || to < from {
		return bad(ErrFormulaKind)
	}
	r := []rune(s)
	return types.String(string(r[min(from, len(r)):min(to, len(r))]))
}

func splitText(a, b ref.Val) ref.Val {
	s, ok := wordOf(a)
	by, okb := wordOf(b)
	if !ok || !okb || by == "" {
		return bad(ErrFormulaKind)
	}
	out := []string{}
	if s != "" {
		for _, p := range strings.Split(s, by) {
			out = append(out, pyStrip(p))
		}
	}
	return types.DefaultTypeAdapter.NativeToValue(out)
}

func joinTexts(a, b ref.Val) ref.Val {
	list, ok := a.(traits.Lister)
	by, okb := wordOf(b)
	if !ok || !okb {
		return bad(ErrFormulaKind)
	}
	var out strings.Builder
	n := 0
	for it := list.Iterator(); it.HasNext() == types.True; n++ {
		s, ok := wordOf(it.Next())
		if !ok {
			return bad(ErrFormulaKind)
		}
		if n > 0 {
			out.WriteString(by)
		}
		if out.WriteString(s); out.Len() > formulaMost {
			return bad(ErrFormulaSize)
		}
	}
	return types.String(out.String())
}

func replaceText(args ...ref.Val) ref.Val {
	s, ok := wordOf(args[0])
	old, ok1 := wordOf(args[1])
	with, ok2 := wordOf(args[2])
	if !ok || !ok1 || !ok2 || old == "" {
		return bad(ErrFormulaKind)
	}
	if len(s)+strings.Count(s, old)*len(with) > formulaMost {
		return bad(ErrFormulaSize)
	}
	return types.String(strings.ReplaceAll(s, old, with))
}

func numberVal(v ref.Val) ref.Val {
	if n, ok := floatOf(v); ok {
		return types.Double(n)
	}
	s, ok := wordOf(v)
	n, okn := parsePyFloat(pyStrip(s))
	if !ok || !okn || math.IsNaN(n) || math.IsInf(n, 0) {
		return bad(ErrFormulaKind)
	}
	return types.Double(n)
}

func sizeOf(v ref.Val) ref.Val {
	if v == types.NullValue {
		return types.IntZero
	}
	if s, ok := v.(traits.Sizer); ok {
		return s.Size()
	}
	return bad(ErrFormulaKind)
}

// dateIn is a date or a moment written as text, never the present one.
func dateIn(v ref.Val) (time.Time, bool) {
	s, ok := wordOf(v)
	if !ok {
		if t, isTime := v.(types.Timestamp); isTime {
			return t.Time, true
		}
		return time.Time{}, false
	}
	return parseISO(strings.ReplaceAll(pyStrip(s), "Z", "+00:00"))
}

func dayOf(v ref.Val, days int) ref.Val {
	t, ok := dateIn(v)
	if !ok {
		return bad(ErrFormulaKind)
	}
	if t = t.AddDate(0, 0, days); t.Year() < 1 || t.Year() > 9999 {
		return bad(ErrFormulaKind)
	}
	return types.String(t.Format(time.DateOnly))
}

func dateText(a, b ref.Val) ref.Val {
	t, ok := dateIn(a)
	layout, okl := wordOf(b)
	if !ok || !okl {
		return bad(ErrFormulaKind)
	}
	s, err := strftime(t, layout)
	if err != nil {
		return bad(ErrFormulaKind)
	}
	return types.String(s)
}

var formulaEnv = sync.OnceValues(func() (*cel.Env, error) {
	opts := []cel.EnvOption{cel.Variable(NameToday, cel.StringType)}
	for _, n := range []string{NameItem, NameAsk, NameSteps} {
		opts = append(opts, cel.Variable(n, cel.DynType))
	}
	add := func(name string, n int, bind cel.OverloadOpt) {
		args := make([]*cel.Type, n)
		for i := range args {
			args[i] = cel.DynType
		}
		opts = append(opts, cel.Function(name, cel.Overload(overloadOf(name, n), args, cel.DynType, bind)))
	}
	add("@add", 2, cel.BinaryBinding(addVals))
	add("@subtract", 2, cel.BinaryBinding(arithmetic(func(x, y float64) (float64, error) { return x - y, nil })))
	add("@multiply", 2, cel.BinaryBinding(arithmetic(func(x, y float64) (float64, error) { return x * y, nil })))
	add("@divide", 2, cel.BinaryBinding(arithmetic(func(x, y float64) (float64, error) { return x / y, nil })))
	add("@modulo", 2, cel.BinaryBinding(arithmetic(func(x, y float64) (float64, error) { return math.Mod(x, y), nil })))
	add("@negate", 1, cel.UnaryBinding(func(v ref.Val) ref.Val {
		n, ok := floatOf(v)
		if !ok {
			return bad(ErrFormulaKind)
		}
		return types.Double(-n)
	}))
	for name, does := range map[string]string{"lower": "lower", "upper": "upper", "capital": "title", "plain": "ascii_fold", "trim": "trim", "string": ""} {
		add("@"+name, 1, cel.UnaryBinding(onText(does)))
	}
	add("@number", 1, cel.UnaryBinding(numberVal))
	add("@size", 1, cel.UnaryBinding(sizeOf))
	add("@first", 2, cel.BinaryBinding(func(a, n ref.Val) ref.Val { return partOf(a, types.IntZero, n) }))
	add("@part", 3, cel.FunctionBinding(partOf))
	add("@split", 2, cel.BinaryBinding(splitText))
	add("@join", 2, cel.BinaryBinding(joinTexts))
	add("@replace", 3, cel.FunctionBinding(replaceText))
	add("@date", 2, cel.BinaryBinding(dateText))
	add("@day", 1, cel.UnaryBinding(func(v ref.Val) ref.Val { return dayOf(v, 0) }))
	add("@day", 2, cel.BinaryBinding(func(v, by ref.Val) ref.Val {
		n, ok := wholeNumber(by)
		if !ok || n > 1e6 || n < -1e6 {
			return bad(ErrFormulaKind)
		}
		return dayOf(v, n)
	}))
	return cel.NewEnv(opts...)
})

func overloadOf(name string, n int) string {
	return "formula_" + strings.TrimPrefix(name, "@") + "_" + strconv.Itoa(n)
}

// formulaCosts count what incentru's functions read and make, as CEL does for its own.
var formulaCosts = func() cel.ProgramOption {
	track := func(args []ref.Val, out ref.Val) *uint64 {
		n := cost.ActualSize(out)
		for _, a := range args {
			n = cost.SafeAdd(n, cost.ActualSize(a))
		}
		total := cost.SafeAdd(1, n/10)
		return &total
	}
	var all []cost.TrackerOption
	for name, counts := range formulaFuncs {
		for _, n := range counts {
			all = append(all, cost.OverloadTracker(overloadOf(name, n), track))
		}
	}
	for op, name := range formulaOps {
		n := 2
		if op == operators.Negate {
			n = 1
		}
		all = append(all, cost.OverloadTracker(overloadOf(name, n), track))
	}
	return cel.CostTrackerOptions(all...)
}()

// literal matches a text in a formula, or a comment.
var literal = regexp.MustCompile(`(?s)[rR]?(?:'''.*?'''|""".*?""")|[rR](?:'[^'\n]*'|"[^"\n]*")|'(?:\\.|[^'\\\n])*'|"(?:\\.|[^"\\\n])*"|//`)

func noComments(source string) error {
	if slices.Contains(literal.FindAllString(source, -1), "//") {
		return errorf("a formula has no comments")
	}
	return nil
}

var (
	namedPlace = regexp.MustCompile(`(^|[^.\w])(ask|steps)(\s*\.\s*)([A-Za-z_]\w*)`)
	keyedPlace = regexp.MustCompile(`(^|[^.\w])(ask|steps)(\s*\[\s*)$`)
)

// RenameFormula is the formula with the keys of its steps and questions changed by rename, which
// gets NameSteps or NameAsk and the key.
func RenameFormula(source string, rename func(name, key string) string) string {
	var out strings.Builder
	at := 0
	code := func(s string) {
		out.WriteString(namedPlace.ReplaceAllStringFunc(s, func(m string) string {
			p := namedPlace.FindStringSubmatch(m)
			return p[1] + p[2] + p[3] + rename(p[2], p[4])
		}))
	}
	for _, x := range literal.FindAllStringIndex(source, -1) {
		before, text := source[at:x[0]], source[x[0]:x[1]]
		code(before)
		at = x[1]
		if p := keyedPlace.FindStringSubmatch(before); p != nil && len(text) > 2 {
			text = text[:1] + rename(p[2], text[1:len(text)-1]) + text[len(text)-1:]
		}
		out.WriteString(text)
	}
	code(source[at:])
	return out.String()
}
