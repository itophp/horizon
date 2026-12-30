package approval

import (
	"math/big"
	"strings"

	c "horizon/foundation/kernel/capability/contracts"
)

// Formulas only see numeric siblings in this form or this particular table
// row. A nil value represents an unanswered operand, never an implicit zero.
type formulaScope struct {
	fields map[string]applyField
	values map[string]any
	cache  map[string]*big.Rat
	active map[string]bool
	path   string
	sample bool
}

func validateFormulaDefinitions(fields []applyField, path string) error {
	if err := calculateFormulas(fields, nil, nil, path, false); err != nil {
		return err
	}
	for _, f := range fields {
		if f.Type == "table" {
			if err := validateFormulaDefinitions(f.Children, path+"."+f.Key+".children"); err != nil {
				return err
			}
		}
	}
	return nil
}

func calculateFormulas(fields []applyField, values, computed map[string]any, path string, sample bool) error {
	var scope *formulaScope
	for _, f := range fields {
		if f.Type != "formula" {
			continue
		}
		if values[f.Key] != nil {
			return c.Invalid("contractMismatch", path+"."+f.Key, "")
		}
		if scope == nil {
			scope = &formulaScope{fields: make(map[string]applyField), values: values, cache: make(map[string]*big.Rat), active: make(map[string]bool), path: path, sample: sample}
			for _, sibling := range fields {
				scope.fields[sibling.Key] = sibling
			}
		}
		value, err := scope.resolve(f.Key, path+"."+f.Key, 0)
		if err != nil {
			return err
		}
		if value != nil && computed != nil {
			// Keep rational intermediates exact, including across dependent
			// formulas. Round only recurring final decimals, half away from zero.
			places, finite := value.FloatPrec()
			if !finite {
				places = 2
			}
			computed[f.Key] = value.FloatString(places)
		}
	}
	return nil
}

func (s *formulaScope) resolve(key, source string, depth int) (*big.Rat, error) {
	if v, ok := s.cache[key]; ok {
		return v, nil
	}
	f := s.fields[key]
	path := s.path + "." + key
	var value *big.Rat
	switch f.Type {
	case "money", "number":
		if raw := s.values[key]; raw != nil && raw != "" {
			var ok bool
			if _, value, ok = applyDecimal(raw, f.Type == "money"); !ok {
				return nil, c.Invalid("contractMismatch", path, "")
			}
		}
	case "formula":
		if s.active[key] {
			return nil, c.Invalid("approvalFormula", source, "")
		}
		// The editor can still simulate a draft with an unconfigured field.
		if s.sample && strings.TrimSpace(f.Expression) == "" {
			return nil, nil
		}
		s.active[key] = true
		p := formulaParser{scope: s, rest: f.Expression, path: path}
		var err error
		value, err = p.expression(1, depth+1)
		if err != nil {
			return nil, err
		}
		if p.rest != "" {
			return nil, c.Invalid("approvalFormula", path, "")
		}
		delete(s.active, key)
	default:
		return nil, c.Invalid("approvalFormula", source, "")
	}
	s.cache[key] = value
	return value, nil
}

// The grammar accepts decimals, [stable field keys], parentheses and the
// four arithmetic operators. No script or formula code is executed.
type formulaParser struct {
	scope *formulaScope
	rest  string
	path  string
}

func (p *formulaParser) peek() byte {
	p.rest = strings.TrimLeft(p.rest, " \t\r\n")
	if p.rest == "" {
		return 0
	}
	return p.rest[0]
}

func (p *formulaParser) operand(depth int) (*big.Rat, error) {
	op := p.peek()
	switch op {
	case '+', '-':
		p.rest = p.rest[1:]
		x, err := p.expression(3, depth+1)
		if x != nil && op == '-' {
			x = new(big.Rat).Neg(x)
		}
		return x, err
	case '(':
		p.rest = p.rest[1:]
		x, err := p.expression(1, depth+1)
		if err != nil {
			return nil, err
		}
		if p.peek() == ')' {
			p.rest = p.rest[1:]
			return x, nil
		}
	case '[':
		key, rest, ok := strings.Cut(p.rest[1:], "]")
		if ok && key != "" {
			p.rest = rest
			return p.scope.resolve(key, p.path, depth)
		}
	default:
		n := 0
		for n < len(p.rest) && (p.rest[n] >= '0' && p.rest[n] <= '9' || p.rest[n] == '.') {
			n++
		}
		if n > 0 {
			literal := p.rest[:n]
			p.rest = p.rest[n:]
			if _, x, ok := applyDecimal(literal, false); ok {
				return x, nil
			}
		}
	}
	return nil, c.Invalid("approvalFormula", p.path, "")
}

// Bound recursion and rational growth: even a short chain of repeated
// squaring can otherwise exhaust memory during a draft evaluation.
func (p *formulaParser) expression(minPrecedence, depth int) (*big.Rat, error) {
	if depth > 128 {
		return nil, c.Invalid("approvalFormulaLimit", p.path, "")
	}
	x, err := p.operand(depth)
	if err != nil {
		return nil, err
	}
	for {
		if x != nil && (x.Num().BitLen() > 16384 || x.Denom().BitLen() > 16384) {
			return nil, c.Invalid("approvalFormulaLimit", p.path, "")
		}
		op := p.peek()
		precedence := 0
		switch op {
		case '+', '-':
			precedence = 1
		case '*', '/':
			precedence = 2
		}
		if precedence < minPrecedence {
			return x, nil
		}
		p.rest = p.rest[1:]
		y, err := p.expression(precedence+1, depth+1)
		if err != nil {
			return nil, err
		}
		if op == '/' && y != nil && y.Sign() == 0 {
			return nil, c.Invalid("approvalFormulaZero", p.path, "")
		}
		if x == nil || y == nil {
			x = nil
			continue
		}
		switch op {
		case '+':
			x = new(big.Rat).Add(x, y)
		case '-':
			x = new(big.Rat).Sub(x, y)
		case '*':
			x = new(big.Rat).Mul(x, y)
		case '/':
			x = new(big.Rat).Quo(x, y)
		}
	}
}
