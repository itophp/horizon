package scaffold

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strconv"

	"horizon/foundation/kernel/capability/contracts"
)

// Record literal declarations in unassembled modules without running init.
// Provider references and UI fields named ID or Name are not declarations.
func (inv inventory) scanGo(file string, raw []byte, sameModule bool) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, raw, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	imports := map[string]string{}
	for _, i := range f.Imports {
		pkg, err := strconv.Unquote(i.Path.Value)
		if err != nil {
			return err
		}
		name := path.Base(pkg)
		if i.Name != nil {
			name = i.Name.Name
		}
		imports[name] = pkg
	}
	ast.PreorderStack(f, nil, func(n ast.Node, stack []ast.Node) bool {
		value, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		typ := value.Type
		if typ == nil && len(stack) > 0 {
			if container, ok := stack[len(stack)-1].(*ast.CompositeLit); ok {
				if array, ok := container.Type.(*ast.ArrayType); ok {
					typ = array.Elt
				}
			}
		}
		if ptr, ok := typ.(*ast.StarExpr); ok {
			typ = ptr.X
		}
		sel, ok := typ.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		alias, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		register := func(kind, field string) string {
			for _, item := range value.Elts {
				kv, ok := item.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, isIdent := kv.Key.(*ast.Ident)
				lit, isLit := kv.Value.(*ast.BasicLit)
				if !isIdent || key.Name != field || !isLit || lit.Kind != token.STRING {
					continue
				}
				s, err := strconv.Unquote(lit.Value)
				if err == nil && s != "" && kind != "" {
					inv.ids[kind+":"+s] = fset.Position(lit.Pos()).String()
				}
				return s
			}
			return ""
		}
		switch imports[alias.Name] {
		case "horizon/foundation/kernel/capability/contracts":
			switch sel.Sel.Name {
			case "Definition":
				name, version := register("name", "Name"), register("", "Version")
				if name != "" {
					d := contracts.Definition{Name: name, Version: version}
					inv.tools[d.ToolName()] = name
					if version != "" {
						inv.ids["action:"+d.Key()] = inv.ids["name:"+name]
					}
				}
			case "Entity":
				register("entity", "Name")
			}
		case "horizon/foundation/kernel/applicationruntime":
			if !sameModule {
				switch sel.Sel.Name {
				case "ApplicationV2", "ApplicationV3":
					register("app", "ID")
					register("route", "Route")
				case "PageV3":
					register("route", "Route")
				}
			}
		}
		return true
	})
	return nil
}

// A declaration of a schema source and successful compilation alone cannot
// prove startup ran a migration. Rule out the empty skeleton here. Startup
// behaviour is verified separately by the fresh and upgrade database tests.
func hasStartupCall(file string, raw []byte) (bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), file, raw, parser.SkipObjectResolution)
	if err != nil {
		return false, err
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name != "Start" || fn.Body == nil {
			continue
		}
		typ := fn.Recv.List[0].Type
		if star, ok := typ.(*ast.StarExpr); ok {
			typ = star.X
		}
		if id, ok := typ.(*ast.Ident); !ok || id.Name != "Plugin" {
			continue
		}
		for n := range ast.Preorder(fn.Body) {
			if _, ok := n.(*ast.CallExpr); ok {
				return true, nil
			}
		}
	}
	return false, nil
}
