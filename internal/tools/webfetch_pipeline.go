package tools

// The webfetch rendering pipeline (yaah-ga0o.3): a real DOM parse feeds
// readability main-content extraction and html-to-markdown conversion.
// The regex stripper this replaces lost headings, links, tables, and code
// blocks — the structure a model needs to navigate a page — and treated
// every tag boundary as a line break.

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/strikethrough"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"github.com/go-shiori/go-readability"
	"golang.org/x/net/html"
)

// webMarkdownConverter converts HTML to CommonMark with GFM tables and
// strikethrough. One package-level converter: the html-to-markdown
// Converter is safe for concurrent use.
var webMarkdownConverter = converter.NewConverter(
	converter.WithPlugins(
		base.NewBasePlugin(),
		commonmark.NewCommonmarkPlugin(),
		table.NewTablePlugin(),
		strikethrough.NewStrikethroughPlugin(),
	),
)

// renderWebMarkdown converts a fetched body to markdown. HTML pages get
// the readability pipeline: the main article content when one is
// detectable, the full page otherwise, prefixed with source metadata
// when the page provides it. Every other content type is returned
// verbatim — HTML rendering of a JSON body is how tool output gets
// mangled.
func renderWebMarkdown(body []byte, contentType, pageURL string) string {
	if !isHTMLBody(contentType, body) {
		return string(body)
	}
	if article, ok := extractArticle(body, pageURL); ok {
		if md, err := webMarkdownConverter.ConvertNode(article.Node, converter.WithDomain(pageURL)); err == nil {
			return articleHeader(article) + string(md)
		}
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return domPlainText(body)
	}
	if md, err := webMarkdownConverter.ConvertNode(doc, converter.WithDomain(pageURL)); err == nil {
		return string(md)
	}
	return domPlainText(body)
}

// renderWebText converts a fetched body to plain text with the same
// content selection as renderWebMarkdown but no markdown markup.
func renderWebText(body []byte, contentType, pageURL string) string {
	if !isHTMLBody(contentType, body) {
		return string(body)
	}
	if article, ok := extractArticle(body, pageURL); ok {
		return article.TextContent
	}
	return domPlainText(body)
}

// isHTMLContent reports whether a content type names an HTML page.
func isHTMLContent(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "text/html") || strings.Contains(ct, "xhtml")
}

// looksLikeHTML reports whether a body served without a Content-Type
// carries an HTML signature. Servers that omit the header still serve
// HTML; JSON and other structured formats never start with an HTML
// marker, so their verbatim passthrough is preserved. Each marker must
// end at a tag delimiter, so angle-bracket prose like <htmlx does not
// sniff as a page. A body that merely starts with a fragment like <div>
// stays verbatim (indistinguishable from plain angle-bracket text).
func looksLikeHTML(body []byte) bool {
	b := bytes.TrimLeft(body, " \t\r\n\xef\xbb\xbf")
	if len(b) > 1024 {
		b = b[:1024]
	}
	l := bytes.ToLower(b)
	for _, marker := range [][]byte{
		[]byte("<!doctype html"), []byte("<html"), []byte("<head"), []byte("<body"),
	} {
		if bytes.HasPrefix(l, marker) && tagDelimiterFollows(l, len(marker)) {
			return true
		}
	}
	return false
}

// tagDelimiterFollows reports whether the bytes at off end the opening
// tag: end-of-input, ">", "/", or whitespace. Anything else means the
// marker was the prefix of a different word.
func tagDelimiterFollows(b []byte, off int) bool {
	if off >= len(b) {
		return true
	}
	switch c := b[off]; c {
	case '>', '/', ' ', '\t', '\r', '\n':
		return true
	}
	return false
}

// isHTMLBody reports whether a response body should take the HTML
// pipeline. An explicit Content-Type wins: a body served as text/plain
// is the caller's word that the bytes are the content, not a page to
// render. Only an absent Content-Type falls back to a body sniff.
func isHTMLBody(contentType string, body []byte) bool {
	if isHTMLContent(contentType) {
		return true
	}
	return contentType == "" && looksLikeHTML(body)
}

// extractArticle runs readability over an HTML page. A page that is not
// an article (documentation index, settings screen, login wall) is not
// an error: ok=false routes the caller to full-page rendering.
func extractArticle(body []byte, pageURL string) (readability.Article, bool) {
	u, err := url.Parse(pageURL)
	if err != nil {
		return readability.Article{}, false
	}
	article, err := readability.FromReader(bytes.NewReader(body), u)
	if err != nil || article.Node == nil || strings.TrimSpace(article.TextContent) == "" {
		return readability.Article{}, false
	}
	return article, true
}

// articleHeader prefixes converted markdown with the source metadata a
// model needs to cite what it fetched. Only fields the page provides
// appear.
func articleHeader(a readability.Article) string {
	parts := make([]string, 0, 2)
	if title := strings.TrimSpace(a.Title); title != "" {
		parts = append(parts, "**"+title+"**")
	}
	var meta []string
	if a.Byline != "" {
		meta = append(meta, strings.TrimSpace(a.Byline))
	}
	if a.SiteName != "" {
		meta = append(meta, strings.TrimSpace(a.SiteName))
	}
	if a.PublishedTime != nil {
		meta = append(meta, "published "+a.PublishedTime.UTC().Format("2006-01-02"))
	}
	if len(meta) > 0 {
		parts = append(parts, strings.Join(meta, " · "))
	}
	if len(parts) == 0 {
		return ""
	}
	return "> " + strings.Join(parts, " — ") + "\n\n"
}

var (
	// wsRunRe collapses whitespace runs inside a text node to single
	// spaces, the way HTML rendering collapses them.
	wsRunRe = regexp.MustCompile(`\s+`)
	// trailingWSRe removes the spaces a collapsed text node can leave at
	// a line end after a block boundary.
	trailingWSRe = regexp.MustCompile(`[ \t]+\n`)
	// blankLinesRe collapses the runs of blank lines block boundaries
	// produce.
	blankLinesRe = regexp.MustCompile(`\n{3,}`)
)

// domPlainText extracts the visible text of an HTML document with a DOM
// walk: script, style, and other non-displayed subtrees never reach the
// output, and block elements end lines. It is the fallback when neither
// readability nor markdown conversion applies. Preformatted content is
// recorded as protected spans: the trailing-space and blank-line cleanup
// tidies everything around it but never rewrites a byte inside it.
func domPlainText(body []byte) string {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return string(body)
	}
	var w plainTextWalker
	w.walk(doc)
	buf := w.b.String()
	var out strings.Builder
	last := 0
	for _, span := range w.preSpans {
		out.WriteString(cleanPlainTextSegment(buf[last:span[0]]))
		out.WriteString(buf[span[0]:span[1]])
		last = span[1]
	}
	out.WriteString(cleanPlainTextSegment(buf[last:]))
	return strings.TrimSpace(out.String())
}

// cleanPlainTextSegment tidies one non-preformatted segment of a
// plain-text render: block boundaries can leave trailing spaces and runs
// of blank lines that no reader wants.
func cleanPlainTextSegment(seg string) string {
	seg = trailingWSRe.ReplaceAllString(seg, "\n")
	return blankLinesRe.ReplaceAllString(seg, "\n\n")
}

// hiddenTextTags are elements whose content is not displayed.
var hiddenTextTags = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true,
	"head": true, "iframe": true, "svg": true, "math": true, "canvas": true,
}

// blockTextTags are elements that render on their own line. Table cells
// are included so adjacent td/th content never concatenates into one
// word-soup line.
var blockTextTags = map[string]bool{
	"p": true, "div": true, "br": true, "li": true, "ul": true, "ol": true,
	"table": true, "tr": true, "td": true, "th": true, "pre": true,
	"blockquote": true,
	"h1":         true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"section": true, "article": true, "header": true, "footer": true,
	"nav": true, "aside": true, "main": true, "hr": true,
	"dl": true, "dt": true, "dd": true, "figure": true, "figcaption": true,
	"form": true, "fieldset": true, "address": true, "option": true,
}

// plainTextWalker assembles the visible text of a DOM subtree, one
// block element per line, recording the byte ranges of preformatted
// content so the caller can keep them out of the whitespace cleanup.
type plainTextWalker struct {
	b        strings.Builder
	preSpans [][2]int
}

// walk appends the subtree rooted at n to the walker's buffer.
func (w *plainTextWalker) walk(n *html.Node) {
	w.walkPre(n, false)
}

// walkPre carries whether the walk is inside a preformatted element:
// inside <pre> the document's own formatting is the content, so
// whitespace runs and newlines are kept verbatim and recorded as
// protected spans.
func (w *plainTextWalker) walkPre(n *html.Node, pre bool) {
	if n.Type == html.ElementNode && hiddenTextTags[n.Data] {
		return
	}
	if n.Type == html.TextNode {
		if pre {
			start := w.b.Len()
			w.b.WriteString(n.Data)
			w.preSpans = append(w.preSpans, [2]int{start, w.b.Len()})
			return
		}
		// Collapse whitespace runs the way HTML rendering collapses them,
		// keeping single spaces at the node's edges so adjacent inline
		// nodes stay separated.
		w.b.WriteString(wsRunRe.ReplaceAllString(n.Data, " "))
		return
	}
	if n.Type == html.ElementNode && n.Data == "pre" {
		pre = true
	}
	if n.Type == html.ElementNode && blockTextTags[n.Data] {
		w.b.WriteString("\n")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.walkPre(c, pre)
	}
	if n.Type == html.ElementNode && blockTextTags[n.Data] {
		w.b.WriteString("\n")
	}
}
