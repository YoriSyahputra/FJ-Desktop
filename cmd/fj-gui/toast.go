package main

import (
	"fmt"
	"image/color"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

const (
	NotifyCustomPopup = "custom_popup"
	NotifyInAppOnly   = "in_app"
	NotifyOSNative    = "os_native"
	NotifyDisabled    = "disabled"

	toastDebounceDuration = 10 * time.Second
	toastAutoDismiss      = 4 * time.Second
	maxActiveToasts       = 3
)

func notifyModeLabel(mode string) string {
	switch mode {
	case NotifyInAppOnly:
		return "In-App Toast Only"
	case NotifyOSNative:
		return "OS Native"
	case NotifyDisabled:
		return "Nonaktif"
	default:
		return "Custom Popup + In-App (Default)"
	}
}

func notifyModeFromLabel(label string) string {
	switch label {
	case "In-App Toast Only":
		return NotifyInAppOnly
	case "OS Native":
		return NotifyOSNative
	case "Nonaktif":
		return NotifyDisabled
	default:
		return NotifyCustomPopup
	}
}

type activeToast struct {
	id   uint64
	card fyne.CanvasObject
}

// ToastManager mengelola Custom Styled Toast (in-app & floating popup) dengan debounce 10 detik
// dan antrean maksimal 3 toast aktif bersamaan.
type ToastManager struct {
	app     fyne.App
	iconRes fyne.Resource

	mu           sync.Mutex
	mode         string
	palette      Palette
	windowHidden bool
	lastNotified map[string]time.Time
	nextID       uint64
	active       []activeToast

	toastBox  *fyne.Container
	overlay   fyne.CanvasObject
	splashWin fyne.Window
	splashSeq uint64
}

func NewToastManager(a fyne.App, iconRes fyne.Resource, p Palette, mode string) *ToastManager {
	if mode != NotifyInAppOnly && mode != NotifyOSNative && mode != NotifyDisabled {
		mode = NotifyCustomPopup
	}

	toastBox := container.NewVBox()
	// Tempatkan tumpukan toast di pojok kanan bawah jendela tanpa menahan interaksi area lain.
	bottomRight := container.NewBorder(nil, container.NewHBox(layout.NewSpacer(), toastBox), nil, nil)
	overlay := container.New(layout.NewCustomPaddedLayout(16, 16, 16, 16), bottomRight)

	return &ToastManager{
		app:          a,
		iconRes:      iconRes,
		mode:         mode,
		palette:      p,
		lastNotified: make(map[string]time.Time),
		toastBox:     toastBox,
		overlay:      overlay,
	}
}

func (m *ToastManager) Overlay() fyne.CanvasObject {
	return m.overlay
}

func (m *ToastManager) SetMode(mode string) {
	if mode != NotifyInAppOnly && mode != NotifyOSNative && mode != NotifyDisabled {
		mode = NotifyCustomPopup
	}
	m.mu.Lock()
	m.mode = mode
	m.mu.Unlock()
}

func (m *ToastManager) Mode() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mode
}

func (m *ToastManager) SetWindowHidden(hidden bool) {
	m.mu.Lock()
	m.windowHidden = hidden
	m.mu.Unlock()
}

func (m *ToastManager) ApplyTheme(p Palette) {
	m.mu.Lock()
	m.palette = p
	m.mu.Unlock()
}

// ShouldNotify memeriksa debounce 10 detik per domain untuk mencegah banjir notifikasi saat ledakan DNS.
func (m *ToastManager) ShouldNotify(domain string, now time.Time) bool {
	key := strings.ToLower(strings.TrimSpace(domain))
	if key == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if last, ok := m.lastNotified[key]; ok && now.Sub(last) < toastDebounceDuration {
		return false
	}
	m.lastNotified[key] = now
	return true
}

// Notify memicu notifikasi sesuai mode aktif dengan debounce per domain.
func (m *ToastManager) Notify(ev BlockEvent) {
	m.mu.Lock()
	mode := m.mode
	m.mu.Unlock()

	if mode == NotifyDisabled {
		return
	}
	if !m.ShouldNotify(ev.Domain, time.Now()) {
		return
	}
	m.dispatch(ev, mode)
}

// ShowPreview menampilkan notifikasi uji dari halaman Settings tanpa terkena debounce.
func (m *ToastManager) ShowPreview() {
	m.mu.Lock()
	mode := m.mode
	m.mu.Unlock()

	if mode == NotifyDisabled {
		return
	}
	ev := BlockEvent{
		Time:   time.Now().Format(time.RFC3339),
		Domain: "contoh-judol.site",
		Source: "dns-correlation",
		Reason: "Pratinjau notifikasi kustom FJ-Desktop",
	}
	m.dispatch(ev, mode)
}

func (m *ToastManager) dispatch(ev BlockEvent, mode string) {
	title, body := formatToastText(ev)
	if mode == NotifyOSNative {
		if m.app != nil {
			fyne.Do(func() {
				m.app.SendNotification(fyne.NewNotification(title, body))
			})
		}
		return
	}

	fyne.Do(func() {
		m.pushInAppToast(ev)
		if mode == NotifyCustomPopup {
			m.mu.Lock()
			hidden := m.windowHidden
			m.mu.Unlock()
			if hidden {
				m.showFloatingPopup(ev)
			}
		}
	})
}

func (m *ToastManager) pushInAppToast(ev BlockEvent) {
	m.mu.Lock()
	m.nextID++
	id := m.nextID
	p := m.palette

	card := m.buildToastCard(ev, p, func() {
		m.dismissToast(id)
	})

	if len(m.active) >= maxActiveToasts {
		// Buang toast terlama agar antrean tetap ringkas (maks 3 aktif).
		m.active = append(m.active[1:], activeToast{id: id, card: card})
	} else {
		m.active = append(m.active, activeToast{id: id, card: card})
	}
	m.rebuildBoxLocked()
	m.mu.Unlock()

	time.AfterFunc(toastAutoDismiss, func() {
		fyne.Do(func() {
			m.dismissToast(id)
		})
	})
}

func (m *ToastManager) dismissToast(id uint64) {
	m.mu.Lock()
	changed := false
	next := make([]activeToast, 0, len(m.active))
	for _, item := range m.active {
		if item.id == id {
			changed = true
			continue
		}
		next = append(next, item)
	}
	if changed {
		m.active = next
		m.rebuildBoxLocked()
	}
	m.mu.Unlock()
}

func (m *ToastManager) rebuildBoxLocked() {
	objs := make([]fyne.CanvasObject, 0, len(m.active))
	for _, item := range m.active {
		objs = append(objs, item.card)
	}
	m.toastBox.Objects = objs
	m.toastBox.Refresh()
}

func (m *ToastManager) buildToastCard(ev BlockEvent, p Palette, onClose func()) fyne.CanvasObject {
	title, _ := formatToastText(ev)
	accentCol := p.Primary
	if ev.Source == "compromised-official" {
		accentCol = p.Warning
	}

	bg := canvas.NewRectangle(p.Surface)
	bg.CornerRadius = 10
	bg.StrokeColor = p.Border
	bg.StrokeWidth = 1
	bg.Shadow = canvas.Shadow{
		Color:      p.Shadow,
		BlurRadius: 10,
		Offset:     fyne.NewPos(0, 3),
		Variant:    canvas.DropShadow,
	}

	accentBar := canvas.NewRectangle(accentCol)
	accentBar.CornerRadius = 2
	accentBar.SetMinSize(fyne.NewSize(4, 44))

	titleTxt := canvas.NewText(title, p.Text)
	titleTxt.TextSize = 13
	titleTxt.TextStyle = fyne.TextStyle{Bold: true}

	domainTxt := canvas.NewText(ev.Domain, accentCol)
	domainTxt.TextSize = 12
	domainTxt.TextStyle = fyne.TextStyle{Bold: true}

	badge := NewSourceBadge(ev.Source)
	metaRow := container.NewHBox(domainTxt, badge.Root)

	var iconObj fyne.CanvasObject
	if m.iconRes != nil {
		img := canvas.NewImageFromResource(m.iconRes)
		img.FillMode = canvas.ImageFillContain
		img.SetMinSize(fyne.NewSize(24, 24))
		iconObj = container.NewCenter(img)
	}

	closeBtn := widget.NewButton("x", func() {
		if onClose != nil {
			onClose()
		}
	})
	closeBtn.Importance = widget.LowImportance

	textCol := container.NewVBox(titleTxt, metaRow)
	var center fyne.CanvasObject
	if iconObj != nil {
		center = container.NewBorder(nil, nil, iconObj, closeBtn, textCol)
	} else {
		center = container.NewBorder(nil, nil, nil, closeBtn, textCol)
	}

	row := container.NewBorder(nil, nil, accentBar, nil, center)
	padded := container.New(layout.NewCustomPaddedLayout(10, 10, 10, 12), row)

	minWidth := canvas.NewRectangle(color.Transparent)
	minWidth.SetMinSize(fyne.NewSize(340, 0))
	return container.NewStack(minWidth, bg, padded)
}

func (m *ToastManager) showFloatingPopup(ev BlockEvent) {
	if m.app == nil {
		return
	}
	drv, ok := m.app.Driver().(desktop.Driver)
	if !ok {
		return
	}

	// Gunakan recover agar tetap aman pada Window Manager/driver yang tidak mendukung splash window.
	defer func() {
		_ = recover()
	}()

	m.mu.Lock()
	if m.splashWin == nil {
		m.splashWin = drv.CreateSplashWindow()
	}
	win := m.splashWin
	m.splashSeq++
	seq := m.splashSeq
	p := m.palette
	m.mu.Unlock()

	if win == nil {
		return
	}

	card := m.buildToastCard(ev, p, func() {
		win.Hide()
	})
	win.SetContent(card)
	win.Resize(fyne.NewSize(360, 76))
	win.Show()

	time.AfterFunc(toastAutoDismiss, func() {
		fyne.Do(func() {
			m.mu.Lock()
			current := m.splashSeq
			m.mu.Unlock()
			if current == seq {
				win.Hide()
			}
		})
	})
}

func formatToastText(ev BlockEvent) (string, string) {
	title := "Judol Diblokir"
	if ev.Source == "compromised-official" {
		title = "Peringatan Situs Resmi"
	}
	src := SourceDisplayLabel(ev.Source)
	body := fmt.Sprintf("%s [%s]", ev.Domain, src)
	if ev.Reason != "" {
		body = fmt.Sprintf("%s [%s] — %s", ev.Domain, src, ev.Reason)
	}
	return title, body
}
