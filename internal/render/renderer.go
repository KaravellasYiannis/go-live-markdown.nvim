package render

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	stdhtml "html"
	"path/filepath"
	"strconv"
	"strings"

	chromahtml "github.com/alecthomas/chroma/formatters/html"
	mathjax "github.com/litao91/goldmark-mathjax"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extensionast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	alertcallouts "github.com/zmtcreative/gm-alert-callouts"
	"go.abhg.dev/goldmark/anchor"
	"go.abhg.dev/goldmark/wikilink"
)

const mdLineAttribute = "data-md-line"

type Renderer struct {
	md goldmark.Markdown
}

type TOCItem struct {
	ID    string
	Text  string
	Level int
	Line  int
}

type Document struct {
	HTML string
	TOC  []TOCItem
}

//go:embed page.html
var pageTemplate string

func NewRenderer() *Renderer {
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.Footnote,
			&wikilink.Extender{Resolver: previewWikilinkResolver{}},
			mathjax.MathJax,
			alertcallouts.AlertCallouts,
			extension.GFM,
			extension.Table,
			extension.Strikethrough,
			extension.TaskList,
			extension.Linkify,
			&anchor.Extender{
				Texter:   anchor.Text("§"),
				Position: anchor.Before,
			},
			highlighting.NewHighlighting(
				highlighting.WithWrapperRenderer(renderCodeBlockWrapper),
				highlighting.WithFormatOptions(
					chromahtml.WithClasses(true),
				),
			),
		),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
		),
		goldmark.WithRendererOptions(
			html.WithUnsafe(),
		),
	)
	return &Renderer{md: md}
}

type previewWikilinkResolver struct{}

func (previewWikilinkResolver) ResolveWikilink(n *wikilink.Node) ([]byte, error) {
	dest, err := wikilink.DefaultResolver.ResolveWikilink(n)
	if err != nil {
		return nil, err
	}

	return append([]byte("wikilink:"), dest...), nil
}

func (r *Renderer) ConvertDocument(source []byte) (Document, error) {
	return r.ConvertDocumentWithSourcePath(source, "")
}

func (r *Renderer) ConvertFragment(source []byte) (string, error) {
	doc, err := r.ConvertDocument(source)
	if err != nil {
		return "", err
	}

	return doc.HTML, nil
}

func (r *Renderer) ConvertFragmentWithSourcePath(source []byte, sourcePath string) (string, error) {
	doc, err := r.ConvertDocumentWithSourcePath(source, sourcePath)
	if err != nil {
		return "", err
	}

	return doc.HTML, nil
}

func (r *Renderer) ConvertDocumentWithSourcePath(source []byte, sourcePath string) (Document, error) {
	doc := r.md.Parser().Parse(text.NewReader(source))
	toc := preparePreviewAST(doc, source, sourcePath)

	var buf bytes.Buffer
	if err := r.md.Renderer().Render(&buf, source, doc); err != nil {
		return Document{}, err
	}

	return Document{HTML: buf.String(), TOC: toc}, nil
}

func (r *Renderer) RenderPage(source []byte) (string, error) {
	fragment, err := r.ConvertFragment(source)
	if err != nil {
		return "", err
	}
	return strings.Replace(pageTemplate, "{{CONTENT}}", fragment, 1), nil
}

func (r *Renderer) RenderShell() string {
	return strings.Replace(pageTemplate, "{{CONTENT}}", "", 1)
}

func preparePreviewAST(doc ast.Node, source []byte, sourcePath string) []TOCItem {
	baseDir := ""
	if sourcePath != "" {
		baseDir = filepath.Dir(sourcePath)
	}

	toc := make([]TOCItem, 0, 16)

	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}

		if shouldAnnotateNode(n) {
			offset, ok := firstNodeOffset(n)
			if ok {
				n.SetAttributeString(mdLineAttribute, strconv.Itoa(offsetToLine(source, offset)))
			}
		}

		heading, ok := n.(*ast.Heading)
		if ok {
			if item, ok := tocItemFromHeading(heading, source); ok {
				toc = append(toc, item)
			}
		}

		img, ok := n.(*ast.Image)
		if !ok {
			return ast.WalkContinue, nil
		}

		rawDest := strings.TrimSpace(string(img.Destination))
		if rawDest == "" {
			return ast.WalkContinue, nil
		}

		lowerDest := strings.ToLower(rawDest)
		if strings.HasPrefix(lowerDest, "http://") ||
			strings.HasPrefix(lowerDest, "https://") ||
			strings.HasPrefix(lowerDest, "data:") ||
			strings.HasPrefix(lowerDest, "blob:") ||
			strings.HasPrefix(lowerDest, "file://") ||
			strings.HasPrefix(lowerDest, "//") ||
			strings.HasPrefix(lowerDest, "#") ||
			strings.HasPrefix(lowerDest, "/@mdfs/") {
			return ast.WalkContinue, nil
		}

		if filepath.IsAbs(rawDest) {
			img.Destination = []byte("/@mdfs/" + base64.RawURLEncoding.EncodeToString([]byte(filepath.Clean(rawDest))))
			img.SetAttributeString("loading", "lazy")
			img.SetAttributeString("decoding", "async")
			return ast.WalkContinue, nil
		}

		if baseDir == "" {
			return ast.WalkContinue, nil
		}

		resolved := filepath.Clean(filepath.Join(baseDir, rawDest))
		img.Destination = []byte("/@mdfs/" + base64.RawURLEncoding.EncodeToString([]byte(resolved)))
		img.SetAttributeString("loading", "lazy")
		img.SetAttributeString("decoding", "async")

		return ast.WalkContinue, nil
	})

	return toc
}

func tocItemFromHeading(heading *ast.Heading, source []byte) (TOCItem, bool) {
	if heading == nil {
		return TOCItem{}, false
	}

	id := nodeAttributeString(heading, "id")
	if id == "" {
		return TOCItem{}, false
	}

	text := normalizeTOCText(heading.Text(source))
	if text == "" {
		return TOCItem{}, false
	}

	line := 0
	if offset, ok := firstNodeOffset(heading); ok {
		line = offsetToLine(source, offset)
	}

	return TOCItem{
		ID:    id,
		Text:  text,
		Level: heading.Level,
		Line:  line,
	}, true
}

func nodeAttributeString(n ast.Node, name string) string {
	if n == nil {
		return ""
	}

	v, ok := n.AttributeString(name)
	if !ok {
		return ""
	}

	switch typed := v.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []byte:
		return strings.TrimSpace(string(typed))
	default:
		return ""
	}
}

func normalizeTOCText(raw []byte) string {
	parts := bytes.Fields(raw)
	if len(parts) == 0 {
		return ""
	}

	return string(bytes.Join(parts, []byte(" ")))
}

func shouldAnnotateNode(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindHeading,
		ast.KindParagraph,
		ast.KindBlockquote,
		ast.KindFencedCodeBlock,
		ast.KindListItem,
		ast.KindThematicBreak,
		extensionast.KindTable:
		return true
	default:
		return false
	}
}

func firstNodeOffset(n ast.Node) (int, bool) {
	if n == nil {
		return 0, false
	}

	if n.Type() != ast.TypeInline {
		if lines := n.Lines(); lines != nil && lines.Len() > 0 {
			return lines.At(0).Start, true
		}
	}

	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		if offset, ok := firstNodeOffset(child); ok {
			return offset, true
		}
	}

	return 0, false
}

func offsetToLine(source []byte, offset int) int {
	if offset < 0 {
		offset = 0
	}

	if offset > len(source) {
		offset = len(source)
	}

	return bytes.Count(source[:offset], []byte{'\n'}) + 1
}

// Goldmark-highlighting delegates markup to Chroma or this wrapper instead of preserving Goldmark's attributes.
func renderCodeBlockWrapper(w util.BufWriter, context highlighting.CodeBlockContext, entering bool) {
	line, hasLine := codeBlockLine(context)
	plain := !context.Highlighted()

	if entering {
		if hasLine {
			_, _ = w.WriteString("<div ")
			_, _ = w.WriteString(mdLineAttribute)
			_, _ = w.WriteString(`="`)
			_, _ = w.WriteString(line)
			_, _ = w.WriteString(`"`)

			if language, ok := context.Language(); ok {
				lang := strings.TrimSpace(string(language))
				if lang != "" {
					_, _ = w.WriteString(` data-lang="`)
					_, _ = w.WriteString(stdhtml.EscapeString(lang))
					_, _ = w.WriteString(`"`)
				}
			}
			_, _ = w.WriteString(`>`)
		}
		if plain {
			_, _ = w.WriteString("<pre><code>")
		}
		return
	}

	if plain {
		_, _ = w.WriteString("</code></pre>")
	}
	if hasLine {
		_, _ = w.WriteString("</div>")
	}
}

func codeBlockLine(context highlighting.CodeBlockContext) (string, bool) {
	attrs := context.Attributes()
	if attrs == nil {
		return "", false
	}

	v, ok := attrs.GetString(mdLineAttribute)
	if !ok {
		return "", false
	}

	switch typed := v.(type) {
	case string:
		return typed, typed != ""
	case []byte:
		if len(typed) == 0 {
			return "", false
		}
		return string(typed), true
	default:
		return "", false
	}
}
