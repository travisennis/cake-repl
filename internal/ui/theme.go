package ui

import (
	"fmt"
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

type Appearance uint8

const (
	AppearanceNeutral Appearance = iota
	AppearanceLight
	AppearanceDark
)

type RGB struct {
	R uint8
	G uint8
	B uint8
}

func AppearanceFromRGB(c RGB) Appearance {
	luma := 299*int(c.R) + 587*int(c.G) + 114*int(c.B)
	if luma >= 128000 {
		return AppearanceLight
	}
	return AppearanceDark
}

type Theme struct {
	ToolColor  bool
	Appearance Appearance
	Profile    colorprofile.Profile

	TerminalBackground color.Color
	TerminalForeground color.Color

	UserAccent  lipgloss.Style
	UserSurface color.Color
	Assistant   lipgloss.Style
	ToolHeader  lipgloss.Style
	ToolArgs    lipgloss.Style
	ToolDetail  lipgloss.Style
	ToolOutput  lipgloss.Style
	Hook        lipgloss.Style
	Complete    lipgloss.Style
	Error       lipgloss.Style
	Warning     lipgloss.Style
	Info        lipgloss.Style
	Debug       lipgloss.Style

	Activity     lipgloss.Style
	Emphasis     lipgloss.Style
	ModelName    lipgloss.Style
	PromptBorder lipgloss.Style
	PromptHint   lipgloss.Style
	Placeholder  lipgloss.Style
}

type colorValue struct {
	trueColor string
	ansi256   string
	ansi      string
}

type themePalette struct {
	neutral bool

	text        colorValue
	stringColor colorValue
	accent      colorValue
	surface     colorValue
	assistant   colorValue
	toolHeader  colorValue
	hook        colorValue
	info        colorValue
	errorColor  colorValue
	warning     colorValue
	muted       colorValue
}

var lightPalette = themePalette{
	text:        colorValue{trueColor: "#24211E", ansi256: "235", ansi: "0"},
	stringColor: colorValue{trueColor: "#2F6F44", ansi256: "28", ansi: "2"},
	accent:      colorValue{trueColor: "#8A4D16", ansi256: "94", ansi: "3"},
	surface:     colorValue{trueColor: "#F4EFE8", ansi256: "254", ansi: "7"},
	assistant:   colorValue{trueColor: "#006D70", ansi256: "30", ansi: "6"},
	toolHeader:  colorValue{trueColor: "#664593", ansi256: "54", ansi: "5"},
	hook:        colorValue{trueColor: "#8E3B78", ansi256: "126", ansi: "5"},
	info:        colorValue{trueColor: "#1E5AA8", ansi256: "25", ansi: "4"},
	errorColor:  colorValue{trueColor: "#B42318", ansi256: "124", ansi: "1"},
	warning:     colorValue{trueColor: "#8A5A00", ansi256: "130", ansi: "3"},
	muted:       colorValue{trueColor: "#5F5750", ansi256: "240", ansi: "8"},
}

var darkPalette = themePalette{
	text:        colorValue{trueColor: "#E6DFD7", ansi256: "254", ansi: "15"},
	stringColor: colorValue{trueColor: "#9AD7A5", ansi256: "114", ansi: "10"},
	accent:      colorValue{trueColor: "#EDBA83", ansi256: "222", ansi: "3"},
	surface:     colorValue{trueColor: "#2D2823", ansi256: "236", ansi: "8"},
	assistant:   colorValue{trueColor: "#78CDC5", ansi256: "116", ansi: "6"},
	toolHeader:  colorValue{trueColor: "#C5A8EB", ansi256: "183", ansi: "5"},
	hook:        colorValue{trueColor: "#E0A6D8", ansi256: "182", ansi: "13"},
	info:        colorValue{trueColor: "#8CB4FF", ansi256: "111", ansi: "12"},
	errorColor:  colorValue{trueColor: "#FF8A80", ansi256: "210", ansi: "9"},
	warning:     colorValue{trueColor: "#F5D76E", ansi256: "221", ansi: "11"},
	muted:       colorValue{trueColor: "#A39B93", ansi256: "246", ansi: "8"},
}

var neutralPalette = themePalette{
	neutral:     true,
	stringColor: colorValue{ansi: "2"},
	accent:      colorValue{ansi: "3"},
	assistant:   colorValue{ansi: "6"},
	toolHeader:  colorValue{ansi: "5"},
	hook:        colorValue{ansi: "5"},
	info:        colorValue{ansi: "4"},
	errorColor:  colorValue{ansi: "1"},
	warning:     colorValue{ansi: "3"},
	muted:       colorValue{ansi: "8"},
}

func paletteFor(appearance Appearance) themePalette {
	switch appearance {
	case AppearanceLight:
		return lightPalette
	case AppearanceDark:
		return darkPalette
	default:
		return neutralPalette
	}
}

func paletteColor(profile colorprofile.Profile, neutral bool, c colorValue) string {
	if profile <= colorprofile.ASCII {
		return ""
	}
	if neutral {
		return c.ansi
	}
	switch profile {
	case colorprofile.TrueColor:
		return c.trueColor
	case colorprofile.ANSI256:
		return c.ansi256
	case colorprofile.ANSI:
		return c.ansi
	default:
		return ""
	}
}

func mutedStyle(profile colorprofile.Profile, palette themePalette) lipgloss.Style {
	style := lipgloss.NewStyle()
	switch {
	case profile <= colorprofile.ASCII:
		return style
	case profile == colorprofile.ANSI:
		return style.Faint(true)
	default:
		return style.Foreground(lipgloss.Color(paletteColor(profile, palette.neutral, palette.muted)))
	}
}

func userSurface(profile colorprofile.Profile, appearance Appearance, palette themePalette, background *RGB) color.Color {
	if profile <= colorprofile.ASCII || palette.neutral {
		return nil
	}
	if profile == colorprofile.TrueColor {
		if background != nil && AppearanceFromRGB(*background) == appearance {
			s := deriveSurface(*background, appearance)
			if AppearanceFromRGB(s) == appearance {
				return lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", s.R, s.G, s.B))
			}
		}
		if palette.surface.trueColor == "" {
			return nil
		}
		return lipgloss.Color(palette.surface.trueColor)
	}
	if profile != colorprofile.ANSI256 {
		return nil
	}
	value := paletteColor(profile, false, palette.surface)
	if value == "" {
		return nil
	}
	return lipgloss.Color(value)
}

func deriveSurface(background RGB, appearance Appearance) RGB {
	target := RGB{R: 0x2D, G: 0x28, B: 0x23}
	percent := 7
	if appearance == AppearanceDark {
		target = RGB{R: 0xF4, G: 0xEF, B: 0xE8}
		percent = 16
	}
	return RGB{
		R: blendComponent(background.R, target.R, percent),
		G: blendComponent(background.G, target.G, percent),
		B: blendComponent(background.B, target.B, percent),
	}
}

func blendComponent(from, to uint8, percent int) uint8 {
	value := (int(from)*(100-percent) + int(to)*percent + 50) / 100
	if value < 0 {
		return 0
	}
	if value > 255 {
		return 255
	}
	return uint8(value)
}

func NewTheme(appearance Appearance, background *RGB, profile colorprofile.Profile) Theme {
	if profile <= colorprofile.ASCII {
		return Theme{Appearance: appearance, Profile: profile}
	}
	palette := paletteFor(appearance)
	plain := lipgloss.NewStyle()
	foreground := func(style lipgloss.Style, c colorValue) lipgloss.Style {
		value := paletteColor(profile, palette.neutral, c)
		if value == "" {
			return style
		}
		return style.Foreground(lipgloss.Color(value))
	}
	muted := mutedStyle(profile, palette)
	var terminalBackground, terminalForeground color.Color
	switch appearance {
	case AppearanceLight:
		terminalBackground = lipgloss.Color("#FFFFFF")
		terminalForeground = lipgloss.Color(palette.text.trueColor)
	case AppearanceDark:
		terminalBackground = lipgloss.Color("#171512")
		terminalForeground = lipgloss.Color(palette.text.trueColor)
	}
	return Theme{
		Appearance:         appearance,
		Profile:            profile,
		TerminalBackground: terminalBackground,
		TerminalForeground: terminalForeground,
		UserAccent:         foreground(plain, palette.accent).Bold(true),
		UserSurface:        userSurface(profile, appearance, palette, background),
		Assistant:          foreground(plain, palette.assistant).Bold(true),
		ToolHeader:         foreground(plain, palette.toolHeader),
		ToolArgs:           plain,
		ToolDetail:         muted,
		ToolOutput:         plain,
		Hook:               foreground(plain, palette.hook),
		Complete:           muted,
		Error:              foreground(plain, palette.errorColor).Bold(true),
		Warning:            foreground(plain, palette.warning),
		Info:               foreground(plain, palette.info),
		Debug:              muted,
		Activity:           foreground(plain, palette.toolHeader).Bold(true),
		Emphasis:           plain.Bold(true),
		ModelName:          foreground(plain, palette.assistant),
		PromptBorder:       muted,
		PromptHint:         muted,
		Placeholder:        muted,
	}
}
