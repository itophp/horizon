package deployment

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"horizon/internal/accessreview"
)

// A handler can silently narrow the data after the Gateway has admitted both
// origins. Inventory explicit caller-sensitive predicates, including those
// assigned to local booleans. This is a review trigger, not a data-flow proof.
func TestAIAccessConditions(t *testing.T) {
	accessreview.Check(t, "..", "conditions", accessConditions(t))
}

func accessConditions(t *testing.T) map[string]string {
	match := regexp.MustCompile(`\b(OriginAgent|OriginHumanUI|AuthorizationOrigin|ModelContext|TagPrivateContext|TagAssistantWrite|TagWorkbenchWrite|TagInteractionProtocol|IsInteractionProtocol|RequiresSecureExchange|WorkbenchToolAllowed|ManagedToolAllowed|AgentDefinitionsFor|IsAgent|AgentDelegation|WorkbenchAgent)\b|"(agent|human_ui|private-context|assistant-write|workbench-write|interaction-protocol)"`)
	got := map[string]string{}
	for _, root := range []string{"applications", "foundation", "deployment"} {
		err := filepath.WalkDir("../"+root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "gen" || d.Name() == "testdata" || d.Name() == "generated" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil || !match.Match(src) {
				return err
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution|parser.ParseComments)
			if err != nil {
				return err
			}
			if ast.IsGenerated(file) {
				return nil
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				record := func(expr ast.Expr) {
					if expr == nil {
						return
					}
					var b bytes.Buffer
					if err := format.Node(&b, token.NewFileSet(), expr); err != nil {
						t.Fatal(err)
					}
					value := strings.Join(strings.Fields(b.String()), " ")
					if !match.MatchString(value) {
						return
					}
					base := strings.TrimPrefix(filepath.ToSlash(path), "../") + "#" + fn.Name.Name
					for i := 1; ; i++ {
						key := fmt.Sprintf("%s/%d", base, i)
						if _, seen := got[key]; !seen {
							got[key] = value
							break
						}
					}
				}
				predicate := func(expr ast.Expr) {
					switch expr.(type) {
					case *ast.BinaryExpr, *ast.SelectorExpr, *ast.Ident:
						record(expr)
					case *ast.UnaryExpr:
						if expr.(*ast.UnaryExpr).Op == token.NOT {
							record(expr)
						}
					case *ast.CallExpr:
						call := expr.(*ast.CallExpr)
						for _, arg := range call.Args {
							switch arg.(type) {
							case *ast.FuncLit, *ast.CompositeLit, *ast.UnaryExpr:
								return
							}
						}
						record(expr)
					}
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					switch s := n.(type) {
					case *ast.IfStmt:
						record(s.Cond)
					case *ast.SwitchStmt:
						record(s.Tag)
					case *ast.CaseClause:
						for _, x := range s.List {
							record(x)
						}
					case *ast.AssignStmt:
						for _, x := range s.Rhs {
							predicate(x)
						}
					case *ast.ValueSpec:
						for _, x := range s.Values {
							predicate(x)
						}
					case *ast.ReturnStmt:
						for _, x := range s.Results {
							predicate(x)
						}
					}
					return true
				})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return got
}
