package web

import (
	"bytes"
	"strconv"
	"strings"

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

// heading is an entry of the table of contents.
type heading struct {
	ID    string
	Text  string
	Level int
}

// renderMarkdown returns HTML that is safe to put into a page as it is.
func renderMarkdown(src string) string {
	html, _ := renderDocument(src, false)
	return html
}

// renderDocument also gives the headings of the second and third level. With
// ids, those headings get an id ("h1", "h2", ...) so that the table of contents can
// link to them; the ids are made here, never taken from the text.
func renderDocument(src string, ids bool) (string, []heading) {
	return renderWithImages(src, ids, "")
}

// renderWithImages is renderDocument for an article. A picture written as
// ![text](img:12) points to the picture 12 of the article, which is served
// under imageBase; the number is checked by the server that serves it, so a
// number of another article's picture leads nowhere. Any other address is left
// as written: the page policy loads nothing from other sites.
func renderWithImages(src string, ids bool, imageBase string) (string, []heading) {
	if src == "" {
		return "", nil
	}
	b := []byte(src)
	doc := markdown.Parser().Parse(text.NewReader(b))
	var toc []heading
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if img, ok := n.(*ast.Image); ok && entering && imageBase != "" {
			if num, found := strings.CutPrefix(string(img.Destination), "img:"); found && isDigits(num) {
				img.Destination = []byte(imageBase + num)
			}
			return ast.WalkContinue, nil
		}
		h, ok := n.(*ast.Heading)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		if h.Level < 2 {
			h.Level = 2
		}
		if ids && h.Level <= 3 {
			id := "h" + strconv.Itoa(len(toc)+1)
			h.SetAttributeString("id", []byte(id))
			toc = append(toc, heading{ID: id, Text: plainText(h, b), Level: h.Level})
		}
		return ast.WalkContinue, nil
	})
	var out bytes.Buffer
	if err := markdown.Renderer().Render(&out, b, doc); err != nil {
		return "", nil
	}
	return out.String(), toc
}

func isDigits(s string) bool {
	if s == "" || len(s) > 18 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// plainText collects the text under a node, without markup.
func plainText(n ast.Node, src []byte) string {
	var buf bytes.Buffer
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := c.(*ast.Text); ok && entering {
			buf.Write(t.Segment.Value(src))
		}
		return ast.WalkContinue, nil
	})
	return buf.String()
}
