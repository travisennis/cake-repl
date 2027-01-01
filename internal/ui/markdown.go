package ui

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/travisennis/cake-repl/internal/ui/hyperlink"
)

var (
	mdMu         sync.Mutex
	mdRenderer   *glamour.TermRenderer
	mdWidth      int
	mdProfile    colorprofile.Profile
	mdAppearance Appearance
)

func RenderMarkdown(text string, width int, appearance Appearance, profile colorprofile.Profile) string {
	if strings.TrimSpace(text) == "" {
		return Sanitize(text)
	}
	if width < 8 {
		width = 8
	}

	mdMu.Lock()
	r := getRendererLocked(width, profile, appearance)
	if r == nil {
		mdMu.Unlock()
		return renderMarkdownFallback(text, width)
	}

	source, tables := markdownTables(text)
	out, err := r.Render(source)
	if err == nil && len(tables) > 0 {
		style := markdownStyle(profile, appearance)
		if restored, ok := renderTables(out, tables, width, profile, appearance, style); ok {
			out = restored
		} else {
			out, err = r.Render(text)
		}
	}
	mdMu.Unlock()

	if err != nil {
		return renderMarkdownFallback(text, width)
	}

	out = strings.TrimPrefix(out, "\n")
	out = strings.TrimSuffix(out, "\n")

	if profile <= colorprofile.Ascii {
		out = Sanitize(out)
		if strings.TrimSpace(out) == "" {
			out = Sanitize(text)
		}
		return lipgloss.NewStyle().Width(width).Render(out)
	}

	return hyperlink.Add(scrubKeepingSGR(out, ""), text)
}

func renderMarkdownFallback(text string, width int) string {
	return lipgloss.NewStyle().Width(width).Render(Sanitize(text))
}

func getRendererLocked(width int, profile colorprofile.Profile, appearance Appearance) *glamour.TermRenderer {
	if mdRenderer != nil && mdWidth == width && mdProfile == profile && mdAppearance == appearance {
		return mdRenderer
	}

	opts := []glamour.TermRendererOption{
		glamour.WithWordWrap(width),
		glamour.WithStyles(markdownStyle(profile, appearance)),
	}
	if profile > colorprofile.Ascii {
		opts = append(opts, glamour.WithChromaFormatter(chromaFormatter(profile, appearance)))
	}
	r, err := glamour.NewTermRenderer(opts...)
	if err != nil {
		return nil
	}

	mdRenderer = r
	mdWidth = width
	mdProfile = profile
	mdAppearance = appearance
	return r
}

func chromaFormatter(profile colorprofile.Profile, appearance Appearance) string {
	if appearance == AppearanceNeutral || profile == colorprofile.ANSI {
		return "terminal16"
	}
	if profile == colorprofile.ANSI256 {
		return "terminal256"
	}
	return "terminal16m"
}

func chromaPrimitive(profile colorprofile.Profile, palette themePalette, c colorValue) ansi.StylePrimitive {
	value := ""
	switch {
	case palette.neutral:
		value = ansi16ChromaHex(c.ansi)
	case profile == colorprofile.TrueColor:
		value = c.trueColor
	case profile == colorprofile.ANSI256:
		value = ansi256ChromaHex(c.ansi256)
	case profile == colorprofile.ANSI:
		value = ansi16ChromaHex(c.ansi)
	}
	if value == "" {
		return ansi.StylePrimitive{}
	}
	return ansi.StylePrimitive{Color: &value}
}

func ansi16ChromaHex(value string) string {
	index, err := strconv.Atoi(value)
	if err != nil || index < 0 || index > 15 {
		return ""
	}
	return ansi256ChromaHex(value)
}

func ansi256ChromaHex(value string) string {
	index, err := strconv.Atoi(value)
	if err != nil || index < 0 || index > 255 {
		return ""
	}
	table := [16]string{
		"#000000", "#800000", "#008000", "#808000",
		"#000080", "#800080", "#008080", "#c0c0c0",
		"#808080", "#ff0000", "#00ff00", "#ffff00",
		"#0000ff", "#ff00ff", "#00ffff", "#ffffff",
	}
	if index < len(table) {
		return table[index]
	}
	if index < 232 {
		index -= 16
		levels := [6]uint8{0, 95, 135, 175, 215, 255}
		r := levels[index/36]
		g := levels[(index/6)%6]
		b := levels[index%6]
		return fmt.Sprintf("#%02x%02x%02x", r, g, b)
	}
	gray := uint8(8 + 10*(index-232))
	return fmt.Sprintf("#%02x%02x%02x", gray, gray, gray)
}

func chromaPalette(profile colorprofile.Profile, palette themePalette) *ansi.Chroma {
	italic := true
	bold := true
	underline := true
	class := chromaPrimitive(profile, palette, palette.accent)
	class.Bold = &bold
	class.Underline = &underline
	return &ansi.Chroma{
		Text:                chromaPrimitive(profile, palette, palette.text),
		Error:               chromaPrimitive(profile, palette, palette.errorColor),
		Comment:             chromaPrimitive(profile, palette, palette.muted),
		CommentPreproc:      chromaPrimitive(profile, palette, palette.hook),
		Keyword:             chromaPrimitive(profile, palette, palette.toolHeader),
		KeywordReserved:     chromaPrimitive(profile, palette, palette.hook),
		KeywordNamespace:    chromaPrimitive(profile, palette, palette.info),
		KeywordType:         chromaPrimitive(profile, palette, palette.assistant),
		Operator:            chromaPrimitive(profile, palette, palette.warning),
		Punctuation:         chromaPrimitive(profile, palette, palette.muted),
		Name:                chromaPrimitive(profile, palette, palette.text),
		NameBuiltin:         chromaPrimitive(profile, palette, palette.assistant),
		NameTag:             chromaPrimitive(profile, palette, palette.toolHeader),
		NameAttribute:       chromaPrimitive(profile, palette, palette.info),
		NameClass:           class,
		NameConstant:        chromaPrimitive(profile, palette, palette.warning),
		NameDecorator:       chromaPrimitive(profile, palette, palette.hook),
		NameException:       chromaPrimitive(profile, palette, palette.errorColor),
		NameFunction:        chromaPrimitive(profile, palette, palette.assistant),
		NameOther:           chromaPrimitive(profile, palette, palette.text),
		Literal:             chromaPrimitive(profile, palette, palette.warning),
		LiteralNumber:       chromaPrimitive(profile, palette, palette.info),
		LiteralDate:         chromaPrimitive(profile, palette, palette.assistant),
		LiteralString:       chromaPrimitive(profile, palette, palette.stringColor),
		LiteralStringEscape: chromaPrimitive(profile, palette, palette.accent),
		GenericDeleted:      chromaPrimitive(profile, palette, palette.errorColor),
		GenericEmph:         ansi.StylePrimitive{Italic: &italic},
		GenericInserted:     chromaPrimitive(profile, palette, palette.stringColor),
		GenericStrong:       ansi.StylePrimitive{Bold: &bold},
		GenericSubheading:   chromaPrimitive(profile, palette, palette.muted),
		Background:          ansi.StylePrimitive{},
	}
}

func markdownStyle(profile colorprofile.Profile, appearance Appearance) ansi.StyleConfig {
	if profile <= colorprofile.Ascii {
		style := styles.ASCIIStyleConfig
		style.Code.Prefix = "`"
		style.Code.Suffix = "`"
		return style
	}

	style := styles.DarkStyleConfig
	if appearance == AppearanceLight {
		style = styles.LightStyleConfig
	}

	palette := paletteFor(appearance)
	accent := paletteColor(profile, palette.neutral, palette.assistant)
	info := paletteColor(profile, palette.neutral, palette.info)
	warning := paletteColor(profile, palette.neutral, palette.warning)
	muted := paletteColor(profile, palette.neutral, palette.muted)
	zero, one := uint(0), uint(1)
	bold, underline := true, true

	style.Document.Color = nil
	style.Document.BackgroundColor = nil
	style.Document.Faint = nil
	style.Document.Margin = &zero
	style.Heading.Color = &accent
	style.Heading.BackgroundColor = nil
	style.Heading.Faint = nil
	style.Heading.Bold = &bold
	style.H1.Color = &accent
	style.H1.BackgroundColor = nil
	style.H1.Prefix = "# "
	style.H1.Suffix = ""
	style.H1.Bold = &bold
	style.H2.Color = &accent
	style.H2.BackgroundColor = nil
	style.H3.Color = &accent
	style.H3.BackgroundColor = nil
	style.H4.Color = &accent
	style.H4.BackgroundColor = nil
	style.H5.Color = &accent
	style.H5.BackgroundColor = nil
	style.H6.Color = &accent
	style.H6.BackgroundColor = nil

	style.BlockQuote.StylePrimitive = ansi.StylePrimitive{Color: &muted}

	ruleFormat := style.HorizontalRule.Format
	style.HorizontalRule = ansi.StylePrimitive{Color: &muted, Format: ruleFormat}

	style.Link = ansi.StylePrimitive{Color: &info, Underline: &underline}
	style.LinkText = ansi.StylePrimitive{Color: &info, Bold: &bold}
	style.Image = ansi.StylePrimitive{Color: &info, Underline: &underline}
	imageFormat := style.ImageText.Format
	style.ImageText = ansi.StylePrimitive{Color: &muted, Format: imageFormat}
	style.Code.StylePrimitive = ansi.StylePrimitive{
		Prefix: "`",
		Suffix: "`",
		Color:  &warning,
	}
	style.CodeBlock.StylePrimitive = ansi.StylePrimitive{Color: &muted}
	style.CodeBlock.Margin = &one
	style.CodeBlock.Chroma = chromaPalette(profile, palette)
	return style
}
