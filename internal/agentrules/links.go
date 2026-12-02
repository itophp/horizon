package agentrules

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"path"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	xhtml "golang.org/x/net/html"
)

type documents struct {
	root   string
	parser goldmark.Markdown
	cache  map[string]document
}

type document struct {
	links   []string
	anchors map[string]bool
}

func newDocuments(root string) *documents {
	return &documents{
		root: root, parser: goldmark.New(goldmark.WithExtensions(extension.GFM)),
		cache: make(map[string]document),
	}
}

func (d *documents) parse(body []byte) document {
	result := document{anchors: map[string]bool{}}
	headingIDs := map[string]bool{}
	root := d.parser.Parser().Parse(text.NewReader(body))
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := node.(type) {
		case *ast.Link:
			result.links = append(result.links, string(node.Destination))
		case *ast.Image:
			result.links = append(result.links, string(node.Destination))
		case *ast.Heading:
			base := headingID(node.Text(body))
			id := base
			for suffix := 1; headingIDs[id]; suffix++ {
				id = fmt.Sprintf("%s-%d", base, suffix)
			}
			headingIDs[id] = true
			result.anchors[id] = true
		case *ast.RawHTML:
			addHTMLAnchors(result.anchors, node.Segments.Value(body))
		case *ast.HTMLBlock:
			addHTMLAnchors(result.anchors, node.Text(body))
		}
		return ast.WalkContinue, nil
	})
	return result
}

func headingID(raw []byte) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return '-'
		case unicode.IsLetter(r), unicode.IsNumber(r), unicode.IsMark(r), r == '-', r == '_':
			return unicode.ToLower(r)
		default:
			return -1
		}
	}, strings.TrimSpace(html.UnescapeString(string(raw))))
}

func addHTMLAnchors(anchors map[string]bool, body []byte) {
	tokens := xhtml.NewTokenizer(bytes.NewReader(body))
	for {
		switch tokens.Next() {
		case xhtml.ErrorToken:
			return
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			tag := tokens.Token()
			for _, attr := range tag.Attr {
				if attr.Key == "id" || (tag.Data == "a" && attr.Key == "name") {
					anchors[attr.Val] = true
				}
			}
		}
	}
}

func (d *documents) checkLinks(source string, body []byte) error {
	doc := d.parse(body)
	d.cache[source] = doc
	var failures []error
	for _, raw := range doc.links {
		if err := d.checkLink(source, raw); err != nil {
			failures = append(failures, fmt.Errorf("%s: broken local reference %q: %w", source, raw, err))
		}
	}
	return errors.Join(failures...)
}

func (d *documents) checkLink(source, raw string) error {
	destination := string(util.URLEscape([]byte(raw), true))
	if strings.HasPrefix(destination, "//") {
		return nil
	}
	link, err := url.Parse(destination)
	if err != nil {
		return errors.New("invalid link destination")
	}
	switch strings.ToLower(link.Scheme) {
	case "http", "https", "mailto":
		return nil
	case "":
	default:
		return fmt.Errorf("unsupported scheme %q", link.Scheme)
	}
	target := source
	if strings.HasPrefix(link.Path, "/") {
		target = path.Clean(strings.TrimPrefix(link.Path, "/"))
	} else if link.Path != "" {
		target = path.Join(path.Dir(source), link.Path)
	}
	file, err := localPath(d.root, target)
	if err != nil {
		return err
	}
	if link.Fragment == "" || !strings.EqualFold(path.Ext(target), ".md") {
		return nil
	}
	doc, ok := d.cache[target]
	if !ok {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		doc = d.parse(data)
		d.cache[target] = doc
	}
	if !doc.anchors[link.Fragment] {
		return fmt.Errorf("missing heading or anchor %q in %s", link.Fragment, target)
	}
	return nil
}
