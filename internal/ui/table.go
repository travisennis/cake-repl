package ui

import (
	"bytes"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	mdansi "charm.land/glamour/v2/ansi"
	"charm.land/lipgloss/v2"
	lgtable "charm.land/lipgloss/v2/table"
	"github.com/charmbracelet/colorprofile"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	astext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

const (
	tableLinkRegular = iota
	tableLinkAuto
	tableLinkImage
)

var (
	mdTableParser = goldmark.New(goldmark.WithExtensions(extension.GFM))
	inlineEscaper = strings.NewReplacer(
		"\\\\", "\\",
		"\\`", "`",
		"\\*", "*",
		"\\_", "_",
		"\\{", "{",
		"\\}", "}",
		"\\[", "[",
		"\\]", "]",
		"\\<", "<",
		"\\>", ">",
		"\\(", "(",
		"\\)", ")",
		"\\#", "#",
		"\\+", "+",
		"\\-", "-",
		"\\.", ".",
		"\\!", "!",
		"\\|", "|",
	)
	autolinkShorteners = []struct {
		re    *regexp.Regexp
		short func([]string) string
	}{
		{
			regexp.MustCompile(`^https?://github\.com/([A-z0-9_-]+)/([A-z0-9_-]+)/(issues?|pulls?|discussions?)/([0-9]+)$`),
			func(m []string) string { return fmt.Sprintf("%s/%s#%s", m[1], m[2], m[4]) },
		},
		{
			regexp.MustCompile(`^https?://github\.com/([A-z0-9_-]+)/([A-z0-9_-]+)/(issues?|pulls?|discussions?)/([0-9]+)#issuecomment-[0-9]+$`),
			func(m []string) string { return fmt.Sprintf("%s/%s#%s (comment)", m[1], m[2], m[4]) },
		},
		{
			regexp.MustCompile(`^https?://github\.com/([A-z0-9_-]+)/([A-z0-9_-]+)/pulls?/([0-9]+)#discussion_r[0-9]+$`),
			func(m []string) string { return fmt.Sprintf("%s/%s#%s (comment)", m[1], m[2], m[3]) },
		},
		{
			regexp.MustCompile(`^https?://github\.com/([A-z0-9_-]+)/([A-z0-9_-]+)/pulls?/([0-9]+)#pullrequestreview-[0-9]+$`),
			func(m []string) string { return fmt.Sprintf("%s/%s#%s (review)", m[1], m[2], m[3]) },
		},
		{
			regexp.MustCompile(`^https?://github\.com/([A-z0-9_-]+)/([A-z0-9_-]+)/discussions/([0-9]+)#discussioncomment-[0-9]+$`),
			func(m []string) string { return fmt.Sprintf("%s/%s#%s (comment)", m[1], m[2], m[3]) },
		},
		{
			regexp.MustCompile(`^https?://github\.com/([A-z0-9_-]+)/([A-z0-9_-]+)/commit/([A-z0-9]{7,})(#.*)?$`),
			func(m []string) string { return fmt.Sprintf("%s/%s@%s", m[1], m[2], m[3][:7]) },
		},
		{
			regexp.MustCompile(`^https?://github\.com/([A-z0-9_-]+)/([A-z0-9_-]+)/pulls?/[0-9]+/commits/([A-z0-9]{7,})(#.*)?$`),
			func(m []string) string { return fmt.Sprintf("%s/%s@%s", m[1], m[2], m[3][:7]) },
		},
	}
)

type mdTable struct {
	token  string
	node   *astext.Table
	source []byte
	start  int
	end    int
	prefix string
	links  []tableLink
	images []tableLink
}

type tableLink struct {
	href     string
	title    string
	content  string
	linkType int
}

func markdownTables(source string) (string, []mdTable) {
	if !strings.Contains(source, "|") {
		return source, nil
	}
	src := []byte(source)
	doc := mdTableParser.Parser().Parse(text.NewReader(src))
	var found []*astext.Table
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			if table, ok := node.(*astext.Table); ok {
				found = append(found, table)
			}
		}
		return ast.WalkContinue, nil
	})
	if len(found) == 0 {
		return source, nil
	}
	used := make(map[rune]bool)
	tables := make([]mdTable, 0, len(found))
	for _, table := range found {
		firstPos := table.Pos()
		lastPos := firstPos
		if last := table.LastChild(); last != nil && last.Pos() >= 0 {
			lastPos = last.Pos()
		}
		start := mdLineStart(src, firstPos)
		end := mdLineEnd(src, lastPos)
		if start < 0 || end < start || end > len(src) {
			continue
		}
		links, images := collectTableLinks(table, src)
		tables = append(tables, mdTable{
			token:  string(pickTableToken(source, used)),
			node:   table,
			source: src,
			start:  start,
			end:    end,
			prefix: string(src[start:firstPos]),
			links:  links,
			images: images,
		})
	}
	if len(tables) == 0 {
		return source, nil
	}
	sort.Slice(tables, func(i, j int) bool {
		return tables[i].start < tables[j].start
	})
	out := source
	for i := len(tables) - 1; i >= 0; i-- {
		table := tables[i]
		out = out[:table.start] + table.prefix + table.token + out[table.end:]
	}
	return out, tables
}

func mdLineStart(src []byte, pos int) int {
	if pos < 0 {
		return 0
	}
	if pos > len(src) {
		pos = len(src)
	}
	return bytes.LastIndexByte(src[:pos], '\n') + 1
}

func mdLineEnd(src []byte, pos int) int {
	if pos < 0 {
		pos = 0
	}
	if pos > len(src) {
		pos = len(src)
	}
	if i := bytes.IndexByte(src[pos:], '\n'); i >= 0 {
		return pos + i
	}
	return len(src)
}

func pickTableToken(source string, used map[rune]bool) rune {
	for r := rune(0xE000); r <= 0xF8FF; r++ {
		if !used[r] && !strings.ContainsRune(source, r) {
			used[r] = true
			return r
		}
	}
	for r := rune(0xE000); r <= 0xF8FF; r++ {
		if !used[r] {
			used[r] = true
			return r
		}
	}
	return '\uE000'
}

func collectTableLinks(table *astext.Table, source []byte) ([]tableLink, []tableLink) {
	var links, images []tableLink
	_ = ast.Walk(table, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.AutoLink:
			uri := string(n.URL(source))
			content := linkDomain(uri)
			if short, ok := shortenAutolink(uri); ok {
				content = short
			}
			links = append(links, tableLink{href: uri, content: content, linkType: tableLinkAuto})
		case *ast.Image:
			href := string(n.Destination)
			content := tableNodeContent(n, source)
			if content == "" {
				content = linkDomain(href)
			}
			images = append(images, tableLink{href: href, title: string(n.Title), content: content, linkType: tableLinkImage})
		case *ast.Link:
			links = append(links, tableLink{href: string(n.Destination), title: string(n.Title), content: tableNodeContent(n, source), linkType: tableLinkRegular})
		}
		return ast.WalkContinue, nil
	})
	return uniqTableLinks(links), uniqTableLinks(images)
}

func uniqTableLinks(in []tableLink) []tableLink {
	if len(in) < 2 {
		return in
	}
	out := make([]tableLink, 0, len(in))
	for _, item := range in {
		seen := false
		for _, existing := range out {
			if existing == item {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, item)
		}
	}
	return out
}

func tableNodeContent(node ast.Node, source []byte) string {
	var b strings.Builder
	var walk func(ast.Node)
	walk = func(n ast.Node) {
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			if t, ok := child.(*ast.Text); ok {
				b.WriteString(html.UnescapeString(string(t.Segment.Value(source))))
				continue
			}
			walk(child)
		}
	}
	walk(node)
	return b.String()
}

func rawInlineText(node ast.Node, source []byte) string {
	var b strings.Builder
	var walk func(ast.Node)
	walk = func(n ast.Node) {
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			if t, ok := child.(*ast.Text); ok {
				b.Write(t.Segment.Value(source))
			} else {
				walk(child)
			}
			if sb, ok := child.(interface{ SoftLineBreak() bool }); ok && sb.SoftLineBreak() {
				b.WriteByte('\n')
			}
		}
	}
	walk(node)
	return b.String()
}

func linkDomain(href string) string {
	uri, err := url.Parse(href)
	if err != nil {
		return "link"
	}
	return uri.Hostname()
}

func shortenAutolink(u string) (string, bool) {
	for _, pattern := range autolinkShorteners {
		if m := pattern.re.FindStringSubmatch(u); len(m) > 0 {
			return pattern.short(m), true
		}
	}
	return "", false
}

func tableLinkLabel(link tableLink, list []tableLink) string {
	for i, item := range list {
		if item == link {
			return fmt.Sprintf("%s[%d]", link.content, i+1)
		}
	}
	return link.content
}

func renderTables(out string, tables []mdTable, width int, profile colorprofile.Profile, appearance Appearance, style mdansi.StyleConfig) (string, bool) {
	for _, table := range tables {
		idx := strings.Index(out, table.token)
		if idx < 0 {
			return "", false
		}
		lineStart := strings.LastIndexByte(out[:idx], '\n') + 1
		lineEnd := len(out)
		if i := strings.IndexByte(out[idx:], '\n'); i >= 0 {
			lineEnd = idx + i
		}
		visible := xansi.Strip(out[lineStart:idx])
		prefix := visible
		extra := ""
		if !tableContainerPrefix(visible) {
			prefix = leadingWhitespace(visible)
			extra = strings.TrimRight(visible, " ") + "\n"
		}
		block, ok := renderTableBlock(table, prefix, width, profile, appearance, style)
		if !ok {
			return "", false
		}
		out = out[:lineStart] + extra + block + out[lineEnd:]
	}
	return out, true
}

func tableContainerPrefix(s string) bool {
	for _, r := range s {
		switch r {
		case ' ', '\t', '|', '│', '>':
		default:
			return false
		}
	}
	return true
}

func leadingWhitespace(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[:i]
}

func renderTableBlock(table mdTable, prefix string, width int, profile colorprofile.Profile, appearance Appearance, style mdansi.StyleConfig) (string, bool) {
	rightMargin := 0
	if style.Document.Margin != nil {
		rightMargin = int(*style.Document.Margin)
	}
	avail := width - xansi.StringWidth(prefix) - rightMargin
	if avail < 1 {
		avail = 1
	}
	headers, rows, alignments, ok := renderTableRows(table, profile, style)
	if !ok {
		return "", false
	}
	border := lipgloss.NormalBorder()
	if profile <= colorprofile.Ascii {
		border = lipgloss.Border{Top: "-", Bottom: "-", Left: "|", Right: "|", Middle: "+"}
	}
	borderStyle := lipgloss.NewStyle()
	if profile > colorprofile.Ascii {
		palette := paletteFor(appearance)
		if color := paletteColor(profile, palette.neutral, palette.muted); color != "" {
			borderStyle = borderStyle.Foreground(lipgloss.Color(color))
		}
	}
	rendered := lgtable.New().
		Headers(headers...).
		Border(border).
		BorderStyle(borderStyle).
		BorderTop(false).
		BorderBottom(false).
		BorderLeft(false).
		BorderRight(false).
		BorderHeader(true).
		BorderColumn(true).
		BorderRow(true).
		Width(avail).
		Wrap(true).
		StyleFunc(tableCellStyle(alignments))
	if len(rows) > 0 {
		rendered = rendered.Rows(rows...)
	}
	lines := strings.Split(rendered.String(), "\n")
	if footers := tableLinkLines(table.links, table.images, style, avail); len(footers) > 0 {
		lines = append(lines, "")
		lines = append(lines, footers...)
	}
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n"), true
}

func renderTableRows(table mdTable, profile colorprofile.Profile, style mdansi.StyleConfig) ([]string, [][]string, []astext.Alignment, bool) {
	headerNode := table.node.FirstChild()
	if headerNode == nil {
		return nil, nil, nil, false
	}
	cols := len(table.node.Alignments)
	if count := headerNode.ChildCount(); count > cols {
		cols = count
	}
	alignments := append([]astext.Alignment(nil), table.node.Alignments...)
	for len(alignments) < cols {
		alignments = append(alignments, astext.AlignNone)
	}
	headerBase := mdansi.StylePrimitive{}
	if profile > colorprofile.Ascii {
		headerBase = mdansi.StylePrimitive{Color: style.Heading.Color, Bold: style.Heading.Bold}
	}
	headers := make([]string, 0, cols)
	for cell := headerNode.FirstChild(); cell != nil; cell = cell.NextSibling() {
		headers = append(headers, renderTableCell(cell, table, style, headerBase))
	}
	for len(headers) < cols {
		headers = append(headers, "")
	}
	if len(headers) > cols {
		headers = headers[:cols]
	}
	var rows [][]string
	for rowNode := headerNode.NextSibling(); rowNode != nil; rowNode = rowNode.NextSibling() {
		row := make([]string, 0, cols)
		for cell := rowNode.FirstChild(); cell != nil; cell = cell.NextSibling() {
			row = append(row, renderTableCell(cell, table, style, style.Table.StylePrimitive))
		}
		for len(row) < cols {
			row = append(row, "")
		}
		if len(row) > cols {
			row = row[:cols]
		}
		rows = append(rows, row)
	}
	return headers, rows, alignments, true
}

func tableCellStyle(alignments []astext.Alignment) lgtable.StyleFunc {
	return func(_, col int) lipgloss.Style {
		st := lipgloss.NewStyle().Inline(false).Margin(0, 1)
		if col >= len(alignments) {
			return st
		}
		switch alignments[col] {
		case astext.AlignLeft:
			st = st.Align(lipgloss.Left).PaddingRight(0)
		case astext.AlignCenter:
			st = st.Align(lipgloss.Center)
		case astext.AlignRight:
			st = st.Align(lipgloss.Right).PaddingLeft(0)
		}
		return st
	}
}

func renderTableCell(cell ast.Node, table mdTable, style mdansi.StyleConfig, base mdansi.StylePrimitive) string {
	var b strings.Builder
	for child := cell.FirstChild(); child != nil; child = child.NextSibling() {
		b.WriteString(renderTableCellNode(child, table, style, base))
	}
	return b.String()
}

func renderTableCellNode(node ast.Node, table mdTable, style mdansi.StyleConfig, inherited mdansi.StylePrimitive) string {
	switch n := node.(type) {
	case *ast.Text:
		token := string(n.Segment.Value(table.source))
		if n.HardLineBreak() || n.SoftLineBreak() {
			token += "\n"
		}
		st := cascadeStylePrimitive(inherited, style.Text)
		return renderBaseStyle(st, inlineEscaper.Replace(html.UnescapeString(token)))
	case *ast.String:
		st := cascadeStylePrimitive(inherited, style.Text)
		return renderBaseStyle(st, inlineEscaper.Replace(html.UnescapeString(string(n.Value))))
	case *ast.CodeSpan:
		token := html.UnescapeString(rawInlineText(n, table.source))
		st := cascadeStylePrimitive(inherited, style.Code.StylePrimitive)
		return renderCodeStyle(st, inlineEscaper.Replace(token))
	case *ast.Emphasis:
		st := style.Emph
		if n.Level > 1 {
			st = style.Strong
		}
		next := cascadeStylePrimitive(inherited, st)
		var b strings.Builder
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			b.WriteString(renderTableCellNode(child, table, style, next))
		}
		return b.String()
	case *astext.Strikethrough:
		token := html.UnescapeString(rawInlineText(n, table.source))
		st := cascadeStylePrimitive(inherited, style.Strikethrough)
		return renderBaseStyle(st, inlineEscaper.Replace(token))
	case *ast.Link:
		link := tableLink{
			href:     string(n.Destination),
			title:    string(n.Title),
			content:  tableNodeContent(n, table.source),
			linkType: tableLinkRegular,
		}
		st := cascadeStylePrimitive(inherited, style.LinkText)
		return renderBaseStyle(st, inlineEscaper.Replace(tableLinkLabel(link, table.links)))
	case *ast.AutoLink:
		uri := string(n.URL(table.source))
		content := linkDomain(uri)
		if short, ok := shortenAutolink(uri); ok {
			content = short
		}
		link := tableLink{href: uri, content: content, linkType: tableLinkAuto}
		st := cascadeStylePrimitive(inherited, style.LinkText)
		return renderBaseStyle(st, inlineEscaper.Replace(tableLinkLabel(link, table.links)))
	case *ast.Image:
		href := string(n.Destination)
		content := tableNodeContent(n, table.source)
		if content == "" {
			content = linkDomain(href)
		}
		link := tableLink{href: href, title: string(n.Title), content: content, linkType: tableLinkImage}
		st := style.ImageText
		st.Format = strings.TrimSuffix(st.Format, " →")
		st = cascadeStylePrimitive(inherited, st)
		return renderBaseStyle(st, inlineEscaper.Replace(tableLinkLabel(link, table.images)))
	case *ast.RawHTML:
		st := cascadeStylePrimitive(inherited, style.HTMLSpan.StylePrimitive)
		return renderBaseStyle(st, inlineEscaper.Replace(stripRawHTML(string(n.Segments.Value(table.source)))))
	default:
		var b strings.Builder
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			b.WriteString(renderTableCellNode(child, table, style, inherited))
		}
		return b.String()
	}
}

func stripRawHTML(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return html.UnescapeString(b.String())
}

func cascadeStylePrimitive(parent, child mdansi.StylePrimitive) mdansi.StylePrimitive {
	st := parent
	if child.Color != nil {
		st.Color = child.Color
	}
	if child.BackgroundColor != nil {
		st.BackgroundColor = child.BackgroundColor
	}
	if child.Underline != nil {
		st.Underline = child.Underline
	}
	if child.Bold != nil {
		st.Bold = child.Bold
	}
	if child.Upper != nil {
		st.Upper = child.Upper
	}
	if child.Lower != nil {
		st.Lower = child.Lower
	}
	if child.Title != nil {
		st.Title = child.Title
	}
	if child.Italic != nil {
		st.Italic = child.Italic
	}
	if child.CrossedOut != nil {
		st.CrossedOut = child.CrossedOut
	}
	if child.Faint != nil {
		st.Faint = child.Faint
	}
	if child.Conceal != nil {
		st.Conceal = child.Conceal
	}
	if child.Inverse != nil {
		st.Inverse = child.Inverse
	}
	if child.Blink != nil {
		st.Blink = child.Blink
	}
	if child.BlockPrefix != "" {
		st.BlockPrefix = child.BlockPrefix
	}
	if child.BlockSuffix != "" {
		st.BlockSuffix = child.BlockSuffix
	}
	if child.Prefix != "" {
		st.Prefix = child.Prefix
	}
	if child.Suffix != "" {
		st.Suffix = child.Suffix
	}
	if child.Format != "" {
		st.Format = child.Format
	}
	return st
}

func renderBaseStyle(st mdansi.StylePrimitive, token string) string {
	text := token
	if st.Format != "" {
		text = strings.ReplaceAll(st.Format, "{{.text}}", token)
	}
	return st.BlockPrefix + applyPrimitiveStyle(st, st.Prefix+text+st.Suffix) + st.BlockSuffix
}

func renderCodeStyle(st mdansi.StylePrimitive, token string) string {
	return applyPrimitiveStyle(st, st.Prefix+token+st.Suffix)
}

func applyPrimitiveStyle(st mdansi.StylePrimitive, text string) string {
	if text == "" {
		return ""
	}
	if st.Upper != nil && *st.Upper {
		text = strings.ToUpper(text)
	}
	if st.Lower != nil && *st.Lower {
		text = strings.ToLower(text)
	}
	var style xansi.Style
	if st.Color != nil {
		style = style.ForegroundColor(lipgloss.Color(*st.Color))
	}
	if st.BackgroundColor != nil {
		style = style.BackgroundColor(lipgloss.Color(*st.BackgroundColor))
	}
	if st.Underline != nil && *st.Underline {
		style = style.Underline(true)
	}
	if st.Bold != nil && *st.Bold {
		style = style.Bold()
	}
	if st.Italic != nil && *st.Italic {
		style = style.Italic(true)
	}
	if st.CrossedOut != nil && *st.CrossedOut {
		style = style.Strikethrough(true)
	}
	if st.Inverse != nil && *st.Inverse {
		style = style.Reverse(true)
	}
	if st.Blink != nil && *st.Blink {
		style = style.Blink(true)
	}
	if st.Faint != nil && *st.Faint {
		style = style.Faint()
	}
	return style.Styled(text)
}

func tableLinkLines(links, images []tableLink, style mdansi.StyleConfig, width int) []string {
	var lines []string
	if len(links) > 0 {
		lines = append(lines, tableLinkListLines(links, style, width, false)...)
	}
	if len(images) > 0 {
		if len(links) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, tableLinkListLines(images, style, width, true)...)
	}
	return lines
}

func tableLinkListLines(list []tableLink, style mdansi.StyleConfig, width int, image bool) []string {
	lines := make([]string, 0, len(list))
	for i, link := range list {
		position := i + 1
		padding := tableLinkPadding(len(list), position)
		var text string
		hrefStyle := style.Link
		if image {
			st := style.ImageText
			st.Prefix = fmt.Sprintf("[%d]: %s", position, st.Prefix)
			text = renderBaseStyle(st, inlineEscaper.Replace(strings.Repeat(" ", padding)+link.content))
			hrefStyle = style.Image
		} else {
			token := strings.Repeat(" ", padding) + fmt.Sprintf("[%d]: %s", position, link.content)
			text = renderBaseStyle(style.LinkText, inlineEscaper.Replace(token))
		}
		linkMaxWidth := width - xansi.StringWidth(text) - 1
		if linkMaxWidth < 0 {
			linkMaxWidth = 0
		}
		href := renderBaseStyle(hrefStyle, inlineEscaper.Replace(xansi.Truncate(link.href, linkMaxWidth, "…")))
		lines = append(lines, text+" "+href)
	}
	return lines
}

func tableLinkPadding(total, position int) int {
	totalSize := len(strconv.Itoa(total))
	positionSize := len(strconv.Itoa(position))
	if totalSize <= positionSize {
		return 0
	}
	return totalSize - positionSize
}
