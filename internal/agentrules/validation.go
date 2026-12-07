package agentrules

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type validationSite struct {
	file   string
	line   int
	reason string
}

// CheckValidationErrors rejects generic validation failures in production source.
func CheckValidationErrors(root string) error {
	sites, err := productionValidationSites(root)
	if err != nil {
		return err
	}
	var failures []string
	for _, s := range sites {
		failures = append(failures, fmt.Sprintf("%s:%d: %s", s.file, s.line, s.reason))
	}
	if len(failures) > 0 {
		return fmt.Errorf("validation error rule:\n%s", strings.Join(failures, "\n"))
	}
	return nil
}

func productionValidationSites(root string) ([]validationSite, error) {
	localized, err := translatedReasons(root)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "applications", "foundation", "apps/web/src", "cmd", "deployment", "internal")
	cmd.Dir = root
	list, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list validation error sources: %w", err)
	}
	var sites []validationSite
	for file := range strings.SplitSeq(string(list), "\x00") {
		ext := filepath.Ext(file)
		if (ext != ".go" && ext != ".json" && ext != ".ts" && ext != ".tsx" && ext != ".yaml") ||
			strings.HasPrefix(file, "foundation/gen/") || strings.HasPrefix(file, "apps/web/src/api/generated/") || strings.HasPrefix(file, "internal/repository/dbgen/") ||
			strings.HasSuffix(file, "_test.go") || strings.HasSuffix(file, ".test"+ext) {
			continue
		}
		body, err := os.ReadFile(filepath.Join(root, file))
		if os.IsNotExist(err) {
			continue // Unstaged deletion still appears in the Git index.
		}
		if err != nil {
			return nil, err
		}
		if ext != ".go" || !strings.HasPrefix(file, "internal/agentrules/") {
			for _, retired := range []string{"请检查输入内容和数据关联关系", "Check the entered values and related records", "请检查输入后重试", "Check the values and try again"} {
				if offset := bytes.Index(body, []byte(retired)); offset >= 0 {
					sites = append(sites, validationSite{file: file, line: 1 + bytes.Count(body[:offset], []byte("\n")), reason: "replace the retired generic validation message"})
				}
			}
		}
		if ext == ".go" {
			found, err := bareValidationSites(file, body, localized)
			if err != nil {
				return nil, err
			}
			sites = append(sites, found...)
		}
	}
	return sites, nil
}

func translatedReasons(root string) (map[string]int, error) {
	counts := map[string]int{}
	for _, language := range []string{"en", "zh-CN"} {
		path := filepath.Join(root, "apps/web/src/i18n/locales", language, "admin.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var resources struct {
			Errors struct{ Issue, Business map[string]string }
		}
		if err = json.Unmarshal(raw, &resources); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		keys := map[string]bool{}
		for _, group := range []map[string]string{resources.Errors.Issue, resources.Errors.Business} {
			for key, copy := range group {
				if strings.TrimSpace(copy) != "" && !keys[key] {
					counts[key]++
					keys[key] = true
				}
			}
		}
	}
	return counts, nil
}

func bareValidationSites(file string, body []byte, localized map[string]int) ([]validationSite, error) {
	fset := token.NewFileSet()
	tree, err := parser.ParseFile(fset, file, body, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var sites []validationSite
	for n := range ast.Preorder(tree) {
		if bareValidation(n) {
			sites = append(sites, validationSite{file, fset.Position(n.Pos()).Line, "return the public validation reason and affected field"})
		}
		if reason, ok := literalIssueReason(n); ok {
			switch {
			case strings.TrimSpace(reason) == "":
				sites = append(sites, validationSite{file, fset.Position(n.Pos()).Line, "provide a non-empty public validation reason"})
			case localized[reason] != 2:
				sites = append(sites, validationSite{file, fset.Position(n.Pos()).Line, fmt.Sprintf("validation reason %q needs en and zh-CN resources", reason)})
			}
		}
	}
	return sites, nil
}

func literalIssueReason(n ast.Node) (string, bool) {
	switch v := n.(type) {
	case *ast.CallExpr:
		if name := functionName(v.Fun); (name == "Invalid" && len(v.Args) == 3) || (name == "invalid" && (len(v.Args) == 2 || len(v.Args) == 3)) {
			return stringLiteral(v.Args[0])
		}
	case *ast.CompositeLit:
		if functionName(v.Type) == "ValidationIssue" {
			for _, field := range v.Elts {
				pair, ok := field.(*ast.KeyValueExpr)
				if !ok {
					// Reason is the first field of the public validation issue.
					return stringLiteral(field)
				}
				if functionName(pair.Key) == "Reason" {
					return stringLiteral(pair.Value)
				}
			}
			return "", true
		}
	}
	return "", false
}

func bareValidation(n ast.Node) bool {
	switch v := n.(type) {
	case *ast.CallExpr:
		name := functionName(v.Fun)
		if name == "deny" && len(v.Args) == 3 {
			return invalidLiteral(v.Args[2])
		}
		return (name == "Problem" || name == "problem" || name == "New" || name == "Errorf") && len(v.Args) == 1 && invalidLiteral(v.Args[0])
	case *ast.CompositeLit:
		bare := false
		for _, field := range v.Elts {
			pair, ok := field.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key := functionName(pair.Key)
			if key == "" {
				key, _ = stringLiteral(pair.Key)
			}
			if key == "Issue" || key == "issue" {
				if !emptyIssueValue(pair.Value) {
					return false
				}
			}
			if (key == "Code" || key == "ErrorCode" || key == "code" || key == "errorCode") && invalidLiteral(pair.Value) {
				bare = true
			}
		}
		return bare
	}
	return false
}

func emptyIssueValue(e ast.Expr) bool {
	e = ast.Unparen(e)
	if id, ok := e.(*ast.Ident); ok {
		return id.Name == "nil"
	}
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return false
	}
	if _, ok := lit.Type.(*ast.MapType); !ok {
		return false // Typed ValidationIssue literals are checked independently.
	}
	for _, element := range lit.Elts {
		pair, ok := element.(*ast.KeyValueExpr)
		if !ok {
			return false
		}
		key, known := stringLiteral(pair.Key)
		if !known {
			return false // A dynamic key may carry the reason.
		}
		if key == "reason" {
			reason, literal := stringLiteral(pair.Value)
			return literal && strings.TrimSpace(reason) == ""
		}
	}
	return true
}

func invalidLiteral(e ast.Expr) bool {
	s, ok := stringLiteral(e)
	return ok && s == "invalid"
}

func functionName(e ast.Expr) string {
	switch fn := e.(type) {
	case *ast.SelectorExpr:
		return fn.Sel.Name
	case *ast.Ident:
		return fn.Name
	}
	return ""
}

func stringLiteral(e ast.Expr) (string, bool) {
	lit, ok := ast.Unparen(e).(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}
