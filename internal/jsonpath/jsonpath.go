// Package jsonpath implements a practical subset of JSONPath (RFC 9535 style)
// for response-to-variable extraction:
//
//	$                      root
//	.name  ['name']        child member
//	[0] [-1]               array index (negative counts from the end)
//	[1:3] [::2]            array slice
//	* [*]                  wildcard
//	..name ..[0] ..*       recursive descent
//	['a','b'] [0,2]        unions
//	[?(@.price < 10)]      filters: == != < <= > >= with && || and
//	[?(@.isbn)]            existence tests
//
// The leading "$" is optional: "data.items[0]" is treated as "$.data.items[0]".
// Documents should be decoded with json.Decoder.UseNumber (numbers as
// json.Number), but float64 values work as well.
package jsonpath

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

var memberIdentRe = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$-]*$`)

// FormatMember appends key to parent as a JSONPath member segment (dot form
// for identifiers, single-quoted bracket form otherwise). Keep in step with
// pathFromKeys in web/src/lib/jsonpath.ts.
func FormatMember(parent, key string) string {
	if memberIdentRe.MatchString(key) {
		return parent + "." + key
	}
	return parent + "['" + escapeMemberKey(key) + "']"
}

func escapeMemberKey(key string) string {
	var b strings.Builder
	for i := 0; i < len(key); i++ {
		switch key[i] {
		case '\\':
			b.WriteString(`\\`)
		case '\'':
			b.WriteString(`\'`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(key[i])
		}
	}
	return b.String()
}

// Path is a compiled JSONPath expression.
type Path struct {
	segs []segment
}

type segment struct {
	recursive bool
	sels      []selector
}

type selector interface {
	apply(root, node any, out []any) []any
}

// Compile parses a JSONPath expression.
func Compile(expr string) (*Path, error) {
	p := &parser{src: strings.TrimSpace(expr)}
	if p.src == "" {
		return nil, fmt.Errorf("jsonpath: empty expression")
	}
	switch {
	case p.src[0] == '$':
		p.pos = 1
	case p.src[0] == '.' || p.src[0] == '[':
	default:
		p.src = "$." + p.src
		p.pos = 1
	}
	segs, err := p.parseSegments()
	if err != nil {
		return nil, err
	}
	return &Path{segs: segs}, nil
}

// MustCompile is like Compile but panics on error.
func MustCompile(expr string) *Path {
	p, err := Compile(expr)
	if err != nil {
		panic(err)
	}
	return p
}

// Query evaluates expr against doc.
func Query(doc any, expr string) ([]any, error) {
	p, err := Compile(expr)
	if err != nil {
		return nil, err
	}
	return p.Eval(doc), nil
}

// Eval returns all nodes matched by the path.
func (p *Path) Eval(doc any) []any {
	return evalFrom(doc, doc, p.segs)
}

func evalFrom(root, start any, segs []segment) []any {
	nodes := []any{start}
	for _, seg := range segs {
		if seg.recursive {
			var all []any
			for _, n := range nodes {
				all = descendants(n, all)
			}
			nodes = all
		}
		var next []any
		for _, n := range nodes {
			for _, s := range seg.sels {
				next = s.apply(root, n, next)
			}
		}
		nodes = next
		if len(nodes) == 0 {
			break
		}
	}
	return nodes
}

func descendants(n any, out []any) []any {
	out = append(out, n)
	switch v := n.(type) {
	case map[string]any:
		for _, k := range sortedKeys(v) {
			out = descendants(v[k], out)
		}
	case []any:
		for _, c := range v {
			out = descendants(c, out)
		}
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// --- selectors ---

type nameSel string

func (s nameSel) apply(_, node any, out []any) []any {
	if m, ok := node.(map[string]any); ok {
		if v, ok := m[string(s)]; ok {
			out = append(out, v)
		}
	}
	return out
}

type wildcardSel struct{}

func (wildcardSel) apply(_, node any, out []any) []any {
	switch v := node.(type) {
	case map[string]any:
		for _, k := range sortedKeys(v) {
			out = append(out, v[k])
		}
	case []any:
		out = append(out, v...)
	}
	return out
}

type indexSel int

func (s indexSel) apply(_, node any, out []any) []any {
	if a, ok := node.([]any); ok {
		i := int(s)
		if i < 0 {
			i += len(a)
		}
		if i >= 0 && i < len(a) {
			out = append(out, a[i])
		}
	}
	return out
}

type sliceSel struct {
	start, end, step *int
}

func (s sliceSel) apply(_, node any, out []any) []any {
	a, ok := node.([]any)
	if !ok {
		return out
	}
	n := len(a)
	step := 1
	if s.step != nil {
		step = *s.step
	}
	if step == 0 {
		return out
	}
	norm := func(p *int, def int) int {
		if p == nil {
			return def
		}
		v := *p
		if v < 0 {
			v += n
		}
		return v
	}
	if step > 0 {
		start, end := max(norm(s.start, 0), 0), min(norm(s.end, n), n)
		for i := start; i < end; i += step {
			out = append(out, a[i])
		}
	} else {
		start, end := min(norm(s.start, n-1), n-1), max(norm(s.end, -n-1), -1)
		for i := start; i > end; i += step {
			out = append(out, a[i])
		}
	}
	return out
}

type filterSel struct {
	expr orExpr
}

func (s filterSel) apply(root, node any, out []any) []any {
	switch v := node.(type) {
	case []any:
		for _, c := range v {
			if s.expr.eval(root, c) {
				out = append(out, c)
			}
		}
	case map[string]any:
		for _, k := range sortedKeys(v) {
			if s.expr.eval(root, v[k]) {
				out = append(out, v[k])
			}
		}
	}
	return out
}

// --- filter expressions ---

type orExpr []andExpr
type andExpr []comparison

type operand struct {
	path     []segment // non-nil for @ / $ paths
	absolute bool
	literal  any
	isPath   bool
}

type comparison struct {
	left  operand
	op    string // "" means existence/truthiness test
	right operand
	not   bool
}

func (o orExpr) eval(root, cur any) bool {
	for _, a := range o {
		if a.eval(root, cur) {
			return true
		}
	}
	return false
}

func (a andExpr) eval(root, cur any) bool {
	for _, c := range a {
		if !c.eval(root, cur) {
			return false
		}
	}
	return true
}

func (o operand) value(root, cur any) (any, bool) {
	if !o.isPath {
		return o.literal, true
	}
	start := cur
	if o.absolute {
		start = root
	}
	res := evalFrom(root, start, o.path)
	if len(res) == 0 {
		return nil, false
	}
	return res[0], true
}

func (c comparison) eval(root, cur any) bool {
	l, lok := c.left.value(root, cur)
	if c.op == "" {
		res := lok
		if !c.left.isPath {
			res = truthy(l)
		}
		return res != c.not
	}
	r, rok := c.right.value(root, cur)
	if !lok || !rok {
		return c.op == "!=" && lok != rok
	}
	cmp, comparable := compare(l, r)
	switch c.op {
	case "==":
		return comparable && cmp == 0
	case "!=":
		return !comparable || cmp != 0
	case "<":
		return comparable && cmp < 0 && ordered(l, r)
	case "<=":
		return comparable && cmp <= 0 && ordered(l, r)
	case ">":
		return comparable && cmp > 0 && ordered(l, r)
	case ">=":
		return comparable && cmp >= 0 && ordered(l, r)
	}
	return false
}

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	}
	return true
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	}
	return 0, false
}

func ordered(l, r any) bool {
	if _, ok := toFloat(l); ok {
		_, ok2 := toFloat(r)
		return ok2
	}
	_, ls := l.(string)
	_, rs := r.(string)
	return ls && rs
}

// compare returns -1/0/1 and whether the values are of comparable kinds.
func compare(l, r any) (int, bool) {
	if lf, ok := toFloat(l); ok {
		if rf, ok := toFloat(r); ok {
			switch {
			case lf < rf:
				return -1, true
			case lf > rf:
				return 1, true
			}
			return 0, true
		}
		return 0, false
	}
	switch lv := l.(type) {
	case string:
		if rv, ok := r.(string); ok {
			return strings.Compare(lv, rv), true
		}
	case bool:
		if rv, ok := r.(bool); ok {
			if lv == rv {
				return 0, true
			}
			return 1, true
		}
	case nil:
		if r == nil {
			return 0, true
		}
	}
	return 0, false
}

// --- parser ---

type parser struct {
	src string
	pos int
}

func (p *parser) errf(format string, args ...any) error {
	return fmt.Errorf("jsonpath: %s at position %d", fmt.Sprintf(format, args...), p.pos)
}

func (p *parser) peek() byte {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}

func (p *parser) skipSpace() {
	for p.pos < len(p.src) && unicode.IsSpace(rune(p.src[p.pos])) {
		p.pos++
	}
}

func (p *parser) parseSegments() ([]segment, error) {
	var segs []segment
	for p.pos < len(p.src) {
		switch {
		case strings.HasPrefix(p.src[p.pos:], ".."):
			p.pos += 2
			seg := segment{recursive: true}
			switch p.peek() {
			case '[':
				sels, err := p.parseBracket()
				if err != nil {
					return nil, err
				}
				seg.sels = sels
			case '*':
				p.pos++
				seg.sels = []selector{wildcardSel{}}
			default:
				name := p.parseName()
				if name == "" {
					return nil, p.errf("expected name after '..'")
				}
				seg.sels = []selector{nameSel(name)}
			}
			segs = append(segs, seg)
		case p.peek() == '.':
			p.pos++
			if p.peek() == '*' {
				p.pos++
				segs = append(segs, segment{sels: []selector{wildcardSel{}}})
				continue
			}
			name := p.parseName()
			if name == "" {
				return nil, p.errf("expected name after '.'")
			}
			segs = append(segs, segment{sels: []selector{nameSel(name)}})
		case p.peek() == '[':
			sels, err := p.parseBracket()
			if err != nil {
				return nil, err
			}
			segs = append(segs, segment{sels: sels})
		default:
			return nil, p.errf("unexpected character %q", p.peek())
		}
	}
	return segs, nil
}

// parseName reads a dot-notation member name.
func (p *parser) parseName() string {
	start := p.pos
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '.' || c == '[' || c == ' ' || c == ')' || c == '=' || c == '!' || c == '<' || c == '>' || c == '&' || c == '|' || c == ',' || c == ']' {
			break
		}
		p.pos++
	}
	return p.src[start:p.pos]
}

func (p *parser) parseQuoted() (string, error) {
	q := p.src[p.pos]
	p.pos++
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '\\' && p.pos+1 < len(p.src) {
			p.pos++
			switch e := p.src[p.pos]; e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(e)
			}
			p.pos++
			continue
		}
		if c == q {
			p.pos++
			return b.String(), nil
		}
		b.WriteByte(c)
		p.pos++
	}
	return "", p.errf("unterminated string")
}

func (p *parser) parseBracket() ([]selector, error) {
	p.pos++ // '['
	p.skipSpace()
	if p.peek() == '?' {
		p.pos++
		p.skipSpace()
		end, err := p.findClose()
		if err != nil {
			return nil, err
		}
		body := strings.TrimSpace(p.src[p.pos:end])
		p.pos = end + 1
		expr, err := parseFilter(body)
		if err != nil {
			return nil, err
		}
		return []selector{filterSel{expr: expr}}, nil
	}
	var sels []selector
	for {
		p.skipSpace()
		switch c := p.peek(); {
		case c == 0:
			return nil, p.errf("unterminated '['")
		case c == '*':
			p.pos++
			sels = append(sels, wildcardSel{})
		case c == '\'' || c == '"':
			s, err := p.parseQuoted()
			if err != nil {
				return nil, err
			}
			sels = append(sels, nameSel(s))
		default:
			sel, err := p.parseIndexOrSlice()
			if err != nil {
				return nil, err
			}
			sels = append(sels, sel)
		}
		p.skipSpace()
		switch p.peek() {
		case ',':
			p.pos++
		case ']':
			p.pos++
			return sels, nil
		default:
			return nil, p.errf("expected ',' or ']'")
		}
	}
}

// findClose finds the ']' closing a filter, honouring quotes and parens.
func (p *parser) findClose() (int, error) {
	depth := 0
	for i := p.pos; i < len(p.src); i++ {
		switch c := p.src[i]; c {
		case '\'', '"':
			for i++; i < len(p.src) && p.src[i] != c; i++ {
				if p.src[i] == '\\' {
					i++
				}
			}
		case '(', '[':
			depth++
		case ')':
			depth--
		case ']':
			if depth == 0 {
				return i, nil
			}
			depth--
		}
	}
	return 0, p.errf("unterminated filter")
}

func (p *parser) parseInt() (*int, error) {
	start := p.pos
	if p.peek() == '-' || p.peek() == '+' {
		p.pos++
	}
	for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
		p.pos++
	}
	if start == p.pos {
		return nil, nil
	}
	n, err := strconv.Atoi(p.src[start:p.pos])
	if err != nil {
		return nil, p.errf("invalid number %q", p.src[start:p.pos])
	}
	return &n, nil
}

func (p *parser) parseIndexOrSlice() (selector, error) {
	first, err := p.parseInt()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.peek() != ':' {
		if first == nil {
			return nil, p.errf("expected index, slice, '*' or quoted name")
		}
		return indexSel(*first), nil
	}
	p.pos++
	p.skipSpace()
	s := sliceSel{start: first}
	if s.end, err = p.parseInt(); err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.peek() == ':' {
		p.pos++
		p.skipSpace()
		if s.step, err = p.parseInt(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// splitTop splits s on sep outside quotes and parentheses.
func splitTop(s, sep string) []string {
	var parts []string
	depth, last := 0, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\'', '"':
			for i++; i < len(s) && s[i] != c; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		default:
			if depth == 0 && strings.HasPrefix(s[i:], sep) {
				parts = append(parts, s[last:i])
				i += len(sep) - 1
				last = i + 1
			}
		}
	}
	return append(parts, s[last:])
}

func stripParens(s string) string {
	s = strings.TrimSpace(s)
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
		// only strip if the parens wrap the whole expression
		depth := 0
		wraps := true
		for i := 0; i < len(s); i++ {
			if s[i] == '(' {
				depth++
			} else if s[i] == ')' {
				depth--
				if depth == 0 && i != len(s)-1 {
					wraps = false
					break
				}
			}
		}
		if !wraps {
			break
		}
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func parseFilter(src string) (orExpr, error) {
	src = stripParens(src)
	if src == "" {
		return nil, fmt.Errorf("jsonpath: empty filter")
	}
	var or orExpr
	for _, orPart := range splitTop(src, "||") {
		var and andExpr
		for _, part := range splitTop(orPart, "&&") {
			c, err := parseComparison(stripParens(part))
			if err != nil {
				return nil, err
			}
			and = append(and, c)
		}
		or = append(or, and)
	}
	return or, nil
}

var compOps = []string{"==", "!=", "<=", ">=", "<", ">"}

func parseComparison(s string) (comparison, error) {
	var c comparison
	if strings.HasPrefix(s, "!") && !strings.HasPrefix(s, "!=") {
		c.not = true
		s = strings.TrimSpace(s[1:])
	}
	// find the first operator outside quotes
	opIdx, op := -1, ""
	for i := 0; i < len(s) && opIdx < 0; i++ {
		if s[i] == '\'' || s[i] == '"' {
			q := s[i]
			for i++; i < len(s) && s[i] != q; i++ {
				if s[i] == '\\' {
					i++
				}
			}
			continue
		}
		for _, o := range compOps {
			if strings.HasPrefix(s[i:], o) {
				opIdx, op = i, o
				break
			}
		}
	}
	var err error
	if opIdx < 0 {
		c.left, err = parseOperand(s)
		return c, err
	}
	if c.not {
		return c, fmt.Errorf("jsonpath: '!' only applies to existence tests")
	}
	c.op = op
	if c.left, err = parseOperand(s[:opIdx]); err != nil {
		return c, err
	}
	c.right, err = parseOperand(s[opIdx+len(op):])
	return c, err
}

func parseOperand(s string) (operand, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return operand{}, fmt.Errorf("jsonpath: missing operand in filter")
	}
	switch s[0] {
	case '@', '$':
		p := &parser{src: s, pos: 1}
		segs, err := p.parseSegments()
		if err != nil {
			return operand{}, err
		}
		return operand{isPath: true, path: segs, absolute: s[0] == '$'}, nil
	case '\'', '"':
		p := &parser{src: s}
		str, err := p.parseQuoted()
		if err != nil {
			return operand{}, err
		}
		return operand{literal: str}, nil
	}
	switch s {
	case "true":
		return operand{literal: true}, nil
	case "false":
		return operand{literal: false}, nil
	case "null":
		return operand{literal: nil}, nil
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return operand{literal: f}, nil
	}
	return operand{}, fmt.Errorf("jsonpath: invalid operand %q", s)
}

// Format renders a matched value as a variable string: strings are returned
// raw, everything else as compact JSON.
func Format(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
