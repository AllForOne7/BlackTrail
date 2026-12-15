package web

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// markdown turns the text of an author into HTML. Raw HTML in the text is not
// passed through (goldmark escapes it unless told otherwise, and this code never
// does), and links with a script scheme are dropped. A first-level heading becomes
// second-level, because the page has its own first-level heading.
var markdown = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough))

// renderMarkdown returns HTML that is safe to put into a page as it is.
func renderMarkdown(src string) string {
	if src == "" {
		return ""
	}
	b := []byte(src)
	doc := markdown.Parser().Parse(text.NewReader(b))
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering && h.Level < 2 {
			h.Level = 2
		}
		return ast.WalkContinue, nil
	})
	var out bytes.Buffer
	if err := markdown.Renderer().Render(&out, b, doc); err != nil {
		return ""
	}
	return out.String()
}
