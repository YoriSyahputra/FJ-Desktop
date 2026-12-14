package main

import (
	"image/color"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

const (
	ThemeDark  = "dark"
	ThemeLight = "light"
)

// Palette mendefinisikan token warna untuk komponen custom UI (Card, Chart, Sidebar, Toast).
type Palette struct {
	Mode       string
	Canvas     color.NRGBA
	Surface    color.NRGBA
	SurfaceAlt color.NRGBA
	Border     color.NRGBA
	Primary    color.NRGBA
	Success    color.NRGBA
	Warning    color.NRGBA
	Info       color.NRGBA
	Text       color.NRGBA
	Muted      color.NRGBA
	InputBg    color.NRGBA
	Hover      color.NRGBA
	Shadow     color.NRGBA
	GridLine   color.NRGBA
}

var (
	darkPalette = Palette{
		Mode:       ThemeDark,
		Canvas:     color.NRGBA{R: 0x0F, G: 0x17, B: 0x2A, A: 0xFF}, // #0F172A
		Surface:    color.NRGBA{R: 0x1E, G: 0x29, B: 0x3B, A: 0xFF}, // #1E293B
		SurfaceAlt: color.NRGBA{R: 0x26, G: 0x34, B: 0x49, A: 0xFF},
		Border:     color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xFF}, // #334155
		Primary:    color.NRGBA{R: 0xEF, G: 0x44, B: 0x44, A: 0xFF}, // #EF4444
		Success:    color.NRGBA{R: 0x10, G: 0xB9, B: 0x81, A: 0xFF}, // #10B981
		Warning:    color.NRGBA{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF}, // #F59E0B
		Info:       color.NRGBA{R: 0x3B, G: 0x82, B: 0xF6, A: 0xFF}, // #3B82F6
		Text:       color.NRGBA{R: 0xF8, G: 0xFA, B: 0xFC, A: 0xFF}, // #F8FAFC
		Muted:      color.NRGBA{R: 0x94, G: 0xA3, B: 0xB8, A: 0xFF}, // #94A3B8
		InputBg:    color.NRGBA{R: 0x0F, G: 0x17, B: 0x2A, A: 0xFF}, // #0F172A
		Hover:      color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xFF}, // #334155
		Shadow:     color.NRGBA{R: 0x02, G: 0x06, B: 0x17, A: 0x70},
		GridLine:   color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0x99},
	}

	lightPalette = Palette{
		Mode:       ThemeLight,
		Canvas:     color.NRGBA{R: 0xF1, G: 0xF5, B: 0xF9, A: 0xFF}, // #F1F5F9
		Surface:    color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}, // #FFFFFF
		SurfaceAlt: color.NRGBA{R: 0xE2, G: 0xE8, B: 0xF0, A: 0xFF},
		Border:     color.NRGBA{R: 0xCB, G: 0xD5, B: 0xE1, A: 0xFF}, // #CBD5E1
		Primary:    color.NRGBA{R: 0xDC, G: 0x26, B: 0x26, A: 0xFF}, // #DC2626
		Success:    color.NRGBA{R: 0x05, G: 0x96, B: 0x69, A: 0xFF}, // #059669
		Warning:    color.NRGBA{R: 0xD9, G: 0x77, B: 0x06, A: 0xFF}, // #D97706
		Info:       color.NRGBA{R: 0x25, G: 0x63, B: 0xEB, A: 0xFF}, // #2563EB
		Text:       color.NRGBA{R: 0x0F, G: 0x17, B: 0x2A, A: 0xFF}, // #0F172A
		Muted:      color.NRGBA{R: 0x47, G: 0x55, B: 0x69, A: 0xFF}, // #475569
		InputBg:    color.NRGBA{R: 0xF8, G: 0xFA, B: 0xFC, A: 0xFF}, // #F8FAFC
		Hover:      color.NRGBA{R: 0xE2, G: 0xE8, B: 0xF0, A: 0xFF}, // #E2E8F0
		Shadow:     color.NRGBA{R: 0x0F, G: 0x17, B: 0x2A, A: 0x22},
		GridLine:   color.NRGBA{R: 0xCB, G: 0xD5, B: 0xE1, A: 0xAA},
	}
)

// PaletteForMode mengembalikan palet warna sesuai mode ("dark" atau "light").
func PaletteForMode(mode string) Palette {
	if mode == ThemeLight {
		return lightPalette
	}
	return darkPalette
}

// fjTheme mengimplementasikan fyne.Theme dengan dukungan switch Dark/Light Mode secara dinamis.
type fjTheme struct {
	mu   sync.RWMutex
	mode string
	base fyne.Theme
}

func newFJTheme(mode string) *fjTheme {
	if mode != ThemeLight {
		mode = ThemeDark
	}
	return &fjTheme{
		mode: mode,
		base: theme.DefaultTheme(),
	}
}

func (t *fjTheme) SetMode(mode string) {
	if mode != ThemeLight {
		mode = ThemeDark
	}
	t.mu.Lock()
	t.mode = mode
	t.mu.Unlock()
}

func (t *fjTheme) Mode() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.mode
}

func (t *fjTheme) Palette() Palette {
	return PaletteForMode(t.Mode())
}

func (t *fjTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	p := t.Palette()
	variant := theme.VariantDark
	if p.Mode == ThemeLight {
		variant = theme.VariantLight
	}

	switch name {
	case theme.ColorNameBackground:
		return p.Canvas
	case theme.ColorNameOverlayBackground, theme.ColorNameMenuBackground, theme.ColorNameHeaderBackground:
		return p.Surface
	case theme.ColorNameButton:
		return p.SurfaceAlt
	case theme.ColorNameDisabledButton:
		return p.Border
	case theme.ColorNamePrimary:
		return p.Primary
	case theme.ColorNameError:
		return p.Primary
	case theme.ColorNameSuccess:
		return p.Success
	case theme.ColorNameWarning:
		return p.Warning
	case theme.ColorNameForeground:
		return p.Text
	case theme.ColorNamePlaceHolder, theme.ColorNameDisabled:
		return p.Muted
	case theme.ColorNameInputBackground:
		return p.InputBg
	case theme.ColorNameInputBorder, theme.ColorNameSeparator:
		return p.Border
	case theme.ColorNameHover:
		return p.Hover
	case theme.ColorNamePressed:
		return color.NRGBA{R: p.Primary.R, G: p.Primary.G, B: p.Primary.B, A: 0x38}
	case theme.ColorNameFocus:
		return p.Primary
	case theme.ColorNameSelection:
		return color.NRGBA{R: p.Primary.R, G: p.Primary.G, B: p.Primary.B, A: 0x45}
	case theme.ColorNameScrollBar:
		return p.Border
	case theme.ColorNameScrollBarBackground:
		return p.Canvas
	case theme.ColorNameShadow:
		return p.Shadow
	case theme.ColorNameForegroundOnPrimary, theme.ColorNameForegroundOnSuccess, theme.ColorNameForegroundOnError:
		return color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	case theme.ColorNameForegroundOnWarning:
		return color.NRGBA{R: 0x0F, G: 0x17, B: 0x2A, A: 0xFF}
	default:
		return t.base.Color(name, variant)
	}
}

func (t *fjTheme) Font(style fyne.TextStyle) fyne.Resource {
	return t.base.Font(style)
}

func (t *fjTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}

func (t *fjTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNameCardRadius:
		return 12
	case theme.SizeNameButtonRadius:
		return 8
	case theme.SizeNameInputRadius:
		return 8
	case theme.SizeNameSelectionRadius:
		return 8
	case theme.SizeNamePadding:
		return 6
	case theme.SizeNameInnerPadding:
		return 10
	default:
		return t.base.Size(name)
	}
}
