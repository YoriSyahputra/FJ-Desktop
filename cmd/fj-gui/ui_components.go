package main

import (
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// ElevatedCard adalah kartu permukaan modern ber-CornerRadius 12px dengan border halus dan shadow.
type ElevatedCard struct {
	bg       *canvas.Rectangle
	titleTxt *canvas.Text
	subTxt   *canvas.Text
	Root     fyne.CanvasObject
}

// NewElevatedCard membungkus content di dalam kartu berlapis non-flat.
func NewElevatedCard(p Palette, title, subtitle string, content fyne.CanvasObject) *ElevatedCard {
	bg := canvas.NewRectangle(p.Surface)
	bg.CornerRadius = 12
	bg.StrokeColor = p.Border
	bg.StrokeWidth = 1
	bg.Shadow = canvas.Shadow{
		Color:      p.Shadow,
		BlurRadius: 8,
		Offset:     fyne.NewPos(0, 2),
		Variant:    canvas.DropShadow,
	}

	c := &ElevatedCard{bg: bg}

	var bodyItems []fyne.CanvasObject
	if title != "" || subtitle != "" {
		var hdrItems []fyne.CanvasObject
		if title != "" {
			c.titleTxt = canvas.NewText(title, p.Text)
			c.titleTxt.TextSize = 15
			c.titleTxt.TextStyle = fyne.TextStyle{Bold: true}
			hdrItems = append(hdrItems, c.titleTxt)
		}
		if subtitle != "" {
			c.subTxt = canvas.NewText(subtitle, p.Muted)
			c.subTxt.TextSize = 12
			hdrItems = append(hdrItems, c.subTxt)
		}
		bodyItems = append(bodyItems, container.NewVBox(hdrItems...))
	}
	if content != nil {
		bodyItems = append(bodyItems, content)
	}

	var inner fyne.CanvasObject
	if len(bodyItems) == 1 {
		inner = bodyItems[0]
	} else {
		inner = container.NewBorder(bodyItems[0], nil, nil, nil, bodyItems[1])
	}

	padded := container.New(layout.NewCustomPaddedLayout(14, 14, 16, 16), inner)
	c.Root = container.NewStack(bg, padded)
	return c
}

// NewElevatedCardVBox membuat ElevatedCard dengan konten VBox agar tinggi kartu menyesuaikan isi.
func NewElevatedCardVBox(p Palette, title, subtitle string, content fyne.CanvasObject) *ElevatedCard {
	bg := canvas.NewRectangle(p.Surface)
	bg.CornerRadius = 12
	bg.StrokeColor = p.Border
	bg.StrokeWidth = 1
	bg.Shadow = canvas.Shadow{
		Color:      p.Shadow,
		BlurRadius: 8,
		Offset:     fyne.NewPos(0, 2),
		Variant:    canvas.DropShadow,
	}

	c := &ElevatedCard{bg: bg}

	var items []fyne.CanvasObject
	if title != "" {
		c.titleTxt = canvas.NewText(title, p.Text)
		c.titleTxt.TextSize = 15
		c.titleTxt.TextStyle = fyne.TextStyle{Bold: true}
		items = append(items, c.titleTxt)
	}
	if subtitle != "" {
		c.subTxt = canvas.NewText(subtitle, p.Muted)
		c.subTxt.TextSize = 12
		items = append(items, c.subTxt)
	}
	if content != nil {
		items = append(items, content)
	}

	padded := container.New(layout.NewCustomPaddedLayout(14, 14, 16, 16), container.NewVBox(items...))
	c.Root = container.NewStack(bg, padded)
	return c
}

// ApplyTheme memperbarui warna kartu saat pengguna berpindah Dark/Light Mode.
func (c *ElevatedCard) ApplyTheme(p Palette) {
	if c == nil {
		return
	}
	c.bg.FillColor = p.Surface
	c.bg.StrokeColor = p.Border
	c.bg.Shadow.Color = p.Shadow
	c.bg.Refresh()

	if c.titleTxt != nil {
		c.titleTxt.Color = p.Text
		c.titleTxt.Refresh()
	}
	if c.subTxt != nil {
		c.subTxt.Color = p.Muted
		c.subTxt.Refresh()
	}
}

// KPICard menampilkan metrik ringkas dengan garis aksen berwarna di bagian atas kartu.
type KPICard struct {
	bg          *canvas.Rectangle
	accentStrip *canvas.Rectangle
	titleTxt    *canvas.Text
	valueTxt    *canvas.Text
	hintTxt     *canvas.Text
	accentColor color.NRGBA
	Root        fyne.CanvasObject
}

// NewKPICard membuat kartu KPI berwarna untuk Dashboard.
func NewKPICard(p Palette, title, value, hint string, accent color.NRGBA) *KPICard {
	bg := canvas.NewRectangle(p.Surface)
	bg.CornerRadius = 12
	bg.StrokeColor = p.Border
	bg.StrokeWidth = 1
	bg.Shadow = canvas.Shadow{
		Color:      p.Shadow,
		BlurRadius: 8,
		Offset:     fyne.NewPos(0, 2),
		Variant:    canvas.DropShadow,
	}

	strip := canvas.NewRectangle(accent)
	strip.CornerRadius = 2
	strip.SetMinSize(fyne.NewSize(0, 4))

	tLbl := canvas.NewText(title, p.Muted)
	tLbl.TextSize = 12
	tLbl.TextStyle = fyne.TextStyle{Bold: true}

	vLbl := canvas.NewText(value, p.Text)
	vLbl.TextSize = 24
	vLbl.TextStyle = fyne.TextStyle{Bold: true}

	hLbl := canvas.NewText(hint, accent)
	hLbl.TextSize = 11

	content := container.NewVBox(strip, tLbl, vLbl, hLbl)
	padded := container.New(layout.NewCustomPaddedLayout(12, 12, 14, 14), content)

	return &KPICard{
		bg:          bg,
		accentStrip: strip,
		titleTxt:    tLbl,
		valueTxt:    vLbl,
		hintTxt:     hLbl,
		accentColor: accent,
		Root:        container.NewStack(bg, padded),
	}
}

func (k *KPICard) SetValue(value string) {
	if k == nil || k.valueTxt == nil {
		return
	}
	k.valueTxt.Text = value
	k.valueTxt.Refresh()
}

func (k *KPICard) ApplyTheme(p Palette, newAccent color.NRGBA) {
	if k == nil {
		return
	}
	k.accentColor = newAccent
	k.bg.FillColor = p.Surface
	k.bg.StrokeColor = p.Border
	k.bg.Shadow.Color = p.Shadow
	k.bg.Refresh()

	k.accentStrip.FillColor = newAccent
	k.accentStrip.Refresh()

	k.titleTxt.Color = p.Muted
	k.titleTxt.Refresh()

	k.valueTxt.Color = p.Text
	k.valueTxt.Refresh()

	k.hintTxt.Color = newAccent
	k.hintTxt.Refresh()
}

// StatusPill menampilkan status koneksi daemon dalam bentuk kapsul berwarna.
type StatusPill struct {
	bg     *canvas.Rectangle
	dot    *canvas.Circle
	label  *canvas.Text
	online bool
	Root   fyne.CanvasObject
}

func NewStatusPill(p Palette) *StatusPill {
	bg := canvas.NewRectangle(color.NRGBA{R: p.Primary.R, G: p.Primary.G, B: p.Primary.B, A: 0x26})
	bg.CornerRadius = 999
	bg.StrokeColor = p.Primary
	bg.StrokeWidth = 1

	dot := canvas.NewCircle(p.Primary)
	dotBox := container.NewGridWrap(fyne.NewSize(10, 10), dot)

	lbl := canvas.NewText("OFFLINE • Menghubungkan...", p.Text)
	lbl.TextSize = 12
	lbl.TextStyle = fyne.TextStyle{Bold: true}

	inner := container.New(layout.NewCustomPaddedLayout(6, 6, 12, 14),
		container.NewHBox(container.NewCenter(dotBox), lbl),
	)

	return &StatusPill{
		bg:    bg,
		dot:   dot,
		label: lbl,
		Root:  container.NewStack(bg, inner),
	}
}

func (s *StatusPill) SetOnline(online bool, p Palette) {
	if s == nil {
		return
	}
	s.online = online
	accent := p.Primary
	text := "OFFLINE • Menyambung ulang..."
	if online {
		accent = p.Success
		text = "ONLINE • Perlindungan Aktif"
	}

	s.bg.FillColor = color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: 0x24}
	s.bg.StrokeColor = accent
	s.bg.Refresh()

	s.dot.FillColor = accent
	s.dot.Refresh()

	s.label.Text = text
	s.label.Color = p.Text
	s.label.Refresh()
}

func (s *StatusPill) ApplyTheme(p Palette) {
	s.SetOnline(s.online, p)
}

// SourceBadgeColor mengembalikan warna badge berdasarkan sumber deteksi blokir.
func SourceBadgeColor(source string) color.NRGBA {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "blocklist":
		return color.NRGBA{R: 0x25, G: 0x63, B: 0xEB, A: 0xFF} // Biru
	case "inspector":
		return color.NRGBA{R: 0x7C, G: 0x3A, B: 0xED, A: 0xFF} // Ungu
	case "judol-infra":
		return color.NRGBA{R: 0xEA, G: 0x58, B: 0x0C, A: 0xFF} // Oranye
	case "dns-correlation":
		return color.NRGBA{R: 0xE1, G: 0x1D, B: 0x48, A: 0xFF} // Crimson
	case "compromised-official":
		return color.NRGBA{R: 0xD9, G: 0x77, B: 0x06, A: 0xFF} // Amber
	default:
		return color.NRGBA{R: 0xEF, G: 0x44, B: 0x44, A: 0xFF} // Merah FJ
	}
}

// SourceDisplayLabel menghasilkan label ringkas untuk badge sumber event.
func SourceDisplayLabel(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "blocklist":
		return "BLOCKLIST"
	case "inspector":
		return "INSPECTOR"
	case "judol-infra":
		return "JUDOL-INFRA"
	case "dns-correlation":
		return "DNS-CORRELATION"
	case "compromised-official":
		return "SITUS RESMI"
	case "dns", "":
		return "DNS"
	default:
		return strings.ToUpper(source)
	}
}

// SourceBadge adalah pill warna kompak untuk menampilkan sumber blokir pada Live Monitor.
type SourceBadge struct {
	bg   *canvas.Rectangle
	txt  *canvas.Text
	Root fyne.CanvasObject
}

func NewSourceBadge(source string) *SourceBadge {
	bg := canvas.NewRectangle(SourceBadgeColor(source))
	bg.CornerRadius = 6

	txt := canvas.NewText(SourceDisplayLabel(source), color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF})
	txt.TextSize = 10
	txt.TextStyle = fyne.TextStyle{Bold: true}

	padded := container.New(layout.NewCustomPaddedLayout(3, 3, 8, 8), container.NewCenter(txt))
	return &SourceBadge{
		bg:   bg,
		txt:  txt,
		Root: container.NewStack(bg, padded),
	}
}

func (b *SourceBadge) SetSource(source string) {
	if b == nil {
		return
	}
	b.bg.FillColor = SourceBadgeColor(source)
	b.bg.Refresh()
	b.txt.Text = SourceDisplayLabel(source)
	b.txt.Refresh()
}

// SidebarItem mendefinisikan satu entri navigasi di Left Sidebar.
type SidebarItem struct {
	Label string
	Icon  fyne.Resource
}

type sidebarRow struct {
	indicator *canvas.Rectangle
	bg        *canvas.Rectangle
	btn       *widget.Button
}

// Sidebar menyediakan panel navigasi vertikal di sisi kiri jendela aplikasi.
type Sidebar struct {
	palette   Palette
	bg        *canvas.Rectangle
	border    *canvas.Rectangle
	brandTxt  *canvas.Text
	verTxt    *canvas.Text
	footerTxt *canvas.Text
	rows      []*sidebarRow
	activeIdx int
	Root      fyne.CanvasObject
}

func NewSidebar(p Palette, iconRes fyne.Resource, items []SidebarItem, onSelect func(idx int)) *Sidebar {
	bg := canvas.NewRectangle(p.Surface)
	border := canvas.NewRectangle(p.Border)
	border.SetMinSize(fyne.NewSize(1, 0))

	brandTxt := canvas.NewText("FJ-Desktop", p.Text)
	brandTxt.TextSize = 17
	brandTxt.TextStyle = fyne.TextStyle{Bold: true}

	verTxt := canvas.NewText("v0.3.0 • Zero-Extension", p.Muted)
	verTxt.TextSize = 11

	footerTxt := canvas.NewText("DNS Sinkhole + Inspector", p.Muted)
	footerTxt.TextSize = 11

	var header fyne.CanvasObject
	if iconRes != nil {
		logo := canvas.NewImageFromResource(iconRes)
		logo.FillMode = canvas.ImageFillContain
		logo.SetMinSize(fyne.NewSize(34, 34))
		header = container.NewHBox(
			container.NewCenter(logo),
			container.NewVBox(brandTxt, verTxt),
		)
	} else {
		header = container.NewVBox(brandTxt, verTxt)
	}

	s := &Sidebar{
		palette:   p,
		bg:        bg,
		border:    border,
		brandTxt:  brandTxt,
		verTxt:    verTxt,
		footerTxt: footerTxt,
		rows:      make([]*sidebarRow, len(items)),
	}

	navCol := container.NewVBox()
	for i, item := range items {
		idx := i
		rowBg := canvas.NewRectangle(color.Transparent)
		rowBg.CornerRadius = 8

		ind := canvas.NewRectangle(color.Transparent)
		ind.CornerRadius = 2
		ind.SetMinSize(fyne.NewSize(4, 24))

		btn := widget.NewButtonWithIcon(item.Label, item.Icon, func() {
			s.SetActive(idx, s.palette)
			if onSelect != nil {
				onSelect(idx)
			}
		})
		btn.Importance = widget.LowImportance
		btn.Alignment = widget.ButtonAlignLeading

		row := &sidebarRow{indicator: ind, bg: rowBg, btn: btn}
		s.rows[i] = row

		rowContent := container.NewBorder(nil, nil, container.NewCenter(ind), nil, btn)
		navCol.Add(container.NewStack(rowBg, rowContent))
	}

	body := container.NewBorder(
		container.New(layout.NewCustomPaddedLayout(16, 16, 14, 14), header),
		container.New(layout.NewCustomPaddedLayout(12, 14, 14, 14), footerTxt),
		nil,
		nil,
		container.New(layout.NewCustomPaddedLayout(4, 8, 10, 10), navCol),
	)

	// Lebar minimum sidebar 215px dengan pemisah vertikal 1px di sisi kanan.
	panel := container.NewStack(bg, body)
	sized := container.NewBorder(nil, nil, nil, border, panel)
	minWidthSpacer := canvas.NewRectangle(color.Transparent)
	minWidthSpacer.SetMinSize(fyne.NewSize(215, 0))
	s.Root = container.NewStack(minWidthSpacer, sized)

	s.SetActive(0, p)
	return s
}

func (s *Sidebar) SetActive(idx int, p Palette) {
	if s == nil || idx < 0 || idx >= len(s.rows) {
		return
	}
	s.palette = p
	s.activeIdx = idx
	s.refreshRows(p)
}

func (s *Sidebar) ApplyTheme(p Palette) {
	if s == nil {
		return
	}
	s.palette = p
	s.bg.FillColor = p.Surface
	s.bg.Refresh()
	s.border.FillColor = p.Border
	s.border.Refresh()
	s.brandTxt.Color = p.Text
	s.brandTxt.Refresh()
	s.verTxt.Color = p.Muted
	s.verTxt.Refresh()
	s.footerTxt.Color = p.Muted
	s.footerTxt.Refresh()
	s.refreshRows(p)
}

func (s *Sidebar) refreshRows(p Palette) {
	for i, row := range s.rows {
		if i == s.activeIdx {
			row.bg.FillColor = color.NRGBA{R: p.Primary.R, G: p.Primary.G, B: p.Primary.B, A: 0x24}
			row.indicator.FillColor = p.Primary
		} else {
			row.bg.FillColor = color.Transparent
			row.indicator.FillColor = color.Transparent
		}
		row.bg.Refresh()
		row.indicator.Refresh()
		row.btn.Refresh()
	}
}
