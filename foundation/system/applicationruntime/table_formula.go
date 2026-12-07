package applicationruntime

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"horizon/foundation/kernel/capability/contracts"
	"math"
	"strconv"
	"strings"
	"text/scanner"
)

type formulaStep struct {
	Op    string `json:"op"`
	Value string `json:"value,omitempty"`
	Arity int    `json:"arity,omitempty"`
}

type formulaOperation struct {
	inputs []string
	output string
}

var formulaOperations = map[string]formulaOperation{
	"+": {[]string{"number", "number"}, "number"}, "-": {[]string{"number", "number"}, "number"},
	"*": {[]string{"number", "number"}, "number"}, "/": {[]string{"number", "number"}, "number"},
	"<": {[]string{"number", "number"}, "boolean"}, "<=": {[]string{"number", "number"}, "boolean"},
	">": {[]string{"number", "number"}, "boolean"}, ">=": {[]string{"number", "number"}, "boolean"},
	"&&": {[]string{"boolean", "boolean"}, "boolean"}, "||": {[]string{"boolean", "boolean"}, "boolean"},
	"!": {[]string{"boolean"}, "boolean"}, "negate": {[]string{"number"}, "number"},
	"ROUND": {[]string{"number", "number"}, "number"},
}

func compileTableFormula(source, output string, fields map[string]string) ([]formulaStep, error) {
	var lexer scanner.Scanner
	lexer.Init(strings.NewReader(source))
	lexer.Mode = scanner.ScanIdents | scanner.ScanStrings | scanner.ScanInts | scanner.ScanFloats
	lexer.Error = func(*scanner.Scanner, string) {}
	var expression strings.Builder
	offset := 0
	for tok := lexer.Scan(); tok != scanner.EOF; tok = lexer.Scan() {
		if tok != '[' {
			continue
		}
		start := lexer.Position.Offset
		if lexer.Scan() != scanner.Ident {
			return nil, contracts.Invalid("runtime_formula_reference", "formula", "")
		}
		field := lexer.TokenText()
		if lexer.Scan() != ']' {
			return nil, contracts.Invalid("runtime_formula_reference", "formula", "")
		}
		expression.WriteString(source[offset:start])
		expression.WriteString("__field(" + strconv.Quote(field) + ")")
		offset = lexer.Position.Offset + 1
	}
	expression.WriteString(source[offset:])
	node, err := parser.ParseExpr(expression.String())
	if err != nil || lexer.ErrorCount > 0 {
		return nil, contracts.Invalid("runtime_formula_syntax", "formula", "")
	}
	program := []formulaStep{}
	kind, err := compileFormulaNode(node, fields, &program, 0)
	if err != nil {
		return nil, err
	}
	if kind != output && kind != "null" {
		return nil, contracts.Invalid("type", "formula.result", output)
	}
	return program, nil
}

func compileFormulaNode(node ast.Expr, fields map[string]string, program *[]formulaStep, depth int) (string, error) {
	if depth > 12 || len(*program) >= 80 {
		return "", contracts.Invalid("runtime_formula_complex", "formula", "")
	}
	leaf := func(op, kind string, value any) (string, error) {
		encoded, err := json.Marshal(value)
		*program = append(*program, formulaStep{Op: op, Value: string(encoded)})
		return kind, err
	}
	var op string
	var args []ast.Expr
	switch n := node.(type) {
	case *ast.ParenExpr:
		return compileFormulaNode(n.X, fields, program, depth+1)
	case *ast.Ident:
		switch n.Name {
		case "true", "false":
			return leaf("literal", "boolean", n.Name == "true")
		case "null":
			return leaf("literal", "null", nil)
		}
	case *ast.BasicLit:
		switch n.Kind {
		case token.INT, token.FLOAT:
			v, err := strconv.ParseFloat(n.Value, 64)
			if err == nil && !math.IsInf(v, 0) {
				return leaf("literal", "number", v)
			}
		case token.STRING:
			v, err := strconv.Unquote(n.Value)
			if err == nil {
				return leaf("literal", "string", v)
			}
		}
	case *ast.BinaryExpr:
		op, args = n.Op.String(), []ast.Expr{n.X, n.Y}
	case *ast.UnaryExpr:
		op, args = n.Op.String(), []ast.Expr{n.X}
		if n.Op == token.SUB {
			op = "negate"
		}
	case *ast.CallExpr:
		fn, ok := n.Fun.(*ast.Ident)
		if !ok || n.Ellipsis.IsValid() {
			return "", contracts.Invalid("runtime_formula_function", "formula", "")
		}
		if fn.Name == "__field" && len(n.Args) == 1 {
			literal, ok := n.Args[0].(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return "", contracts.Invalid("runtime_formula_reference", "formula", "")
			}
			field, _ := strconv.Unquote(literal.Value)
			kind := fields[field]
			if kind == "" {
				return "", contracts.Invalid("runtime_formula_field", "formula", "")
			}
			if kind == "integer" {
				kind = "number"
			}
			return leaf("field", kind, field)
		}
		op, args = strings.ToUpper(fn.Name), n.Args
	}
	if op == "" || len(args) == 0 || len(args) > 12 {
		return "", contracts.Invalid("runtime_formula_expression", "formula", "")
	}
	kinds := make([]string, len(args))
	for i, arg := range args {
		kind, err := compileFormulaNode(arg, fields, program, depth+1)
		if err != nil {
			return "", err
		}
		kinds[i] = kind
	}
	kind := formulaResultKind(op, kinds)
	if kind == "" || len(*program) >= 80 {
		return "", contracts.Invalid("runtime_formula_operation", "formula", "")
	}
	*program = append(*program, formulaStep{Op: op, Arity: len(args)})
	return kind, nil
}

func formulaResultKind(op string, kinds []string) string {
	if spec, ok := formulaOperations[op]; ok {
		if len(spec.inputs) != len(kinds) {
			return ""
		}
		for i, input := range spec.inputs {
			if kinds[i] != input && kinds[i] != "null" {
				return ""
			}
		}
		return spec.output
	}
	switch op {
	case "==", "!=":
		if len(kinds) == 2 && commonFormulaKind(kinds) != "" {
			return "boolean"
		}
	case "IF":
		if len(kinds) == 3 && kinds[0] == "boolean" {
			return commonFormulaKind(kinds[1:])
		}
	case "COALESCE":
		return commonFormulaKind(kinds)
	case "CONCAT":
		return "string"
	}
	return ""
}

func commonFormulaKind(kinds []string) string {
	result := "null"
	for _, kind := range kinds {
		if kind != "null" {
			if result != "null" && result != kind {
				return ""
			}
			result = kind
		}
	}
	return result
}
