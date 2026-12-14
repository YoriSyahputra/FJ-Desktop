package main

import (
	"context"
	"flag"
	"fmt"
	"image/color"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/YoriSyahputra/FJ-Desktop/assets"
)

const (
	maxMonitorRows = 100

	prefKeyTheme      = "fj.theme"
	prefKeyChartStyle = "fj.chart_style"
	prefKeyChartRange = "fj.chart_range"
	prefKeyNotifyMode = "fj.notify_mode"
)

type guiApp struct {
	app    fyne.App
	win    fyne.Window
	client *Client
	theme  *fjTheme
	ctx    context.Context
	cancel context.CancelFunc

	// State tampilan yang dimutasi di thread UI melalui fyne.Do.
	logs              []BlockEvent
	allBlacklist      []string
	filteredBlacklist []string
	allWhitelist      []string
	filteredWhitelist []string

	// Elemen shell & tema dinamis
	canvasBg     *canvas.Rectangle
	sidebar      *Sidebar
	contentStack *fyne.Container
	pages        []fyne.CanvasObject
	cards        []*ElevatedCard
	kpiCards     [4]*KPICard
	statusPill   *StatusPill
	chartPanel   *ChartPanel
	toastMgr     *ToastManager

	// Elemen halaman Dashboard
	quickFeedback *widget.Label

	// Elemen halaman List
	monitorList     *widget.List
	blacklistSearch *widget.Entry
	blacklistList   *widget.List
	blacklistStatus *widget.Label
	whitelistSearch *widget.Entry
	whitelistList   *widget.List
	whitelistStatus *widget.Label

	// Elemen halaman Settings (disinkronkan dengan shortcut di Dashboard)
	settingsMu         sync.Mutex
	updatingSettingsUI bool
	themeRadio         *widget.RadioGroup
	chartStyleSelect   *widget.Select
	chartRangeSelect   *widget.Select
	notifyModeRadio    *widget.RadioGroup
}

func main() {
	apiAddr := flag.String("api-addr", defaultAPIURL, "alamat endpoint HTTP API daemon FJ-Desktop")
	flag.Parse()

	a := app.NewWithID("com.yorisyahputra.fjdesktop")
	iconRes := fyne.NewStaticResource("icon.png", assets.IconPNG)
	a.SetIcon(iconRes)

	prefs := a.Preferences()
	initThemeMode := prefs.StringWithFallback(prefKeyTheme, ThemeDark)
	initChartStyle := prefs.StringWithFallback(prefKeyChartStyle, ChartStyleArea)
	initChartRange := prefs.StringWithFallback(prefKeyChartRange, RangeDay)
	initNotifyMode := prefs.StringWithFallback(prefKeyNotifyMode, NotifyCustomPopup)

	fjTh := newFJTheme(initThemeMode)
	a.Settings().SetTheme(fjTh)

	w := a.NewWindow("FJ-Desktop v0.3.0 — Anti-Judol DNS Blocker")
	w.SetIcon(iconRes)
	w.Resize(fyne.NewSize(1080, 720))

	ctx, cancel := context.WithCancel(context.Background())
	p := fjTh.Palette()

	ui := &guiApp{
		app:      a,
		win:      w,
		client:   NewClient(*apiAddr),
		theme:    fjTh,
		ctx:      ctx,
		cancel:   cancel,
		canvasBg: canvas.NewRectangle(p.Canvas),
		toastMgr: NewToastManager(a, iconRes, p, initNotifyMode),
	}

	ui.setupSystemTray(iconRes)

	// Menutup jendela menyembunyikan ke System Tray agar monitoring & popup tetap berjalan.
	w.SetCloseIntercept(func() {
		ui.toastMgr.SetWindowHidden(true)
		w.Hide()
	})

	ui.pages = []fyne.CanvasObject{
		ui.buildDashboardPage(p, initChartRange, initChartStyle),
		ui.buildMonitorPage(p),
		ui.buildBlacklistPage(p),
		ui.buildWhitelistPage(p),
		ui.buildSettingsPage(p, initThemeMode, initChartStyle, initChartRange, initNotifyMode),
	}

	ui.contentStack = container.NewStack(ui.pages...)
	ui.showPage(0)

	ui.sidebar = NewSidebar(p, iconRes, []SidebarItem{
		{Label: "Dashboard", Icon: theme.HomeIcon()},
		{Label: "Live Monitor", Icon: theme.VisibilityIcon()},
		{Label: "Blacklist", Icon: theme.CancelIcon()},
		{Label: "Whitelist", Icon: theme.ConfirmIcon()},
		{Label: "Settings", Icon: theme.SettingsIcon()},
	}, func(idx int) {
		ui.showPage(idx)
	})

	mainSplit := container.NewBorder(
		nil,
		nil,
		ui.sidebar.Root,
		nil,
		container.New(layout.NewCustomPaddedLayout(16, 16, 18, 18), ui.contentStack),
	)

	root := container.NewStack(ui.canvasBg, mainSplit, ui.toastMgr.Overlay())
	w.SetContent(root)

	ui.startBackgroundLoops()
	w.ShowAndRun()
	cancel()
}

func (g *guiApp) showPage(idx int) {
	for i, page := range g.pages {
		if i == idx {
			page.Show()
		} else {
			page.Hide()
		}
	}
}

func (g *guiApp) setupSystemTray(iconRes fyne.Resource) {
	desk, ok := g.app.(desktop.App)
	if !ok {
		return
	}

	desk.SetSystemTrayIcon(iconRes)
	menu := fyne.NewMenu(
		"FJ-Desktop",
		fyne.NewMenuItem("Buka Dashboard", func() {
			g.toastMgr.SetWindowHidden(false)
			g.win.Show()
			g.win.RequestFocus()
		}),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Keluar", func() {
			g.cancel()
			g.app.Quit()
		}),
	)
	desk.SetSystemTrayMenu(menu)
}

func (g *guiApp) buildDashboardPage(p Palette, initRange, initStyle string) fyne.CanvasObject {
	title := widget.NewLabel("Dashboard Perlindungan")
	title.TextStyle = fyne.TextStyle{Bold: true}

	g.statusPill = NewStatusPill(p)
	refreshBtn := widget.NewButtonWithIcon("Segarkan", theme.ViewRefreshIcon(), func() {
		go g.refreshAll()
	})

	topHeader := container.NewHBox(
		title,
		layout.NewSpacer(),
		g.statusPill.Root,
		refreshBtn,
	)

	g.kpiCards[0] = NewKPICard(p, "BLACKLIST LOKAL", "0", "Domain diblokir manual / otomatis", p.Primary)
	g.kpiCards[1] = NewKPICard(p, "BLOCKLIST KOMUNITAS", "0", "Daftar HaGeZi Gambling sinkron", p.Info)
	g.kpiCards[2] = NewKPICard(p, "TOTAL PERLINDUNGAN", "0", "Gabungan blokir DNS aktif", p.Success)
	g.kpiCards[3] = NewKPICard(p, "DIBLOKIR SESI INI", "0", "Kejadian real-time sesi aktif", p.Warning)

	kpiGrid := container.NewGridWithColumns(
		4,
		g.kpiCards[0].Root,
		g.kpiCards[1].Root,
		g.kpiCards[2].Root,
		g.kpiCards[3].Root,
	)

	topSection := container.NewVBox(topHeader, kpiGrid)

	g.chartPanel = NewChartPanel(
		p,
		initRange,
		initStyle,
		func(rangeType, dateStr string) {
			go g.refreshAnalytics(rangeType, dateStr)
		},
		func(selectedStyle string) {
			g.app.Preferences().SetString(prefKeyChartStyle, selectedStyle)
			g.syncChartStyleSetting(selectedStyle)
		},
	)

	domainInput := widget.NewEntry()
	domainInput.SetPlaceHolder("Contoh: slotgacor88.site")
	g.quickFeedback = widget.NewLabel("")

	submitBlock := func() {
		domain := strings.TrimSpace(domainInput.Text)
		if domain == "" {
			g.quickFeedback.SetText("Masukkan nama domain terlebih dahulu.")
			return
		}
		g.quickFeedback.SetText("Mengirim permintaan blokir...")
		go func() {
			ctx, cancel := context.WithTimeout(g.ctx, 4*time.Second)
			defer cancel()
			err := g.client.BlockDomain(ctx, domain, "manual via gui")
			fyne.Do(func() {
				if err != nil {
					g.quickFeedback.SetText("Gagal memblokir: " + err.Error())
					return
				}
				domainInput.SetText("")
				g.quickFeedback.SetText("Berhasil memblokir domain: " + domain)
			})
			if err == nil {
				g.refreshAll()
			}
		}()
	}

	domainInput.OnSubmitted = func(_ string) { submitBlock() }
	blockBtn := widget.NewButton("Blokir Sekarang", submitBlock)
	blockBtn.Importance = widget.HighImportance

	quickContent := container.NewVBox(
		container.NewBorder(nil, nil, nil, blockBtn, domainInput),
		g.quickFeedback,
	)
	quickCard := NewElevatedCardVBox(
		p,
		"Blokir Domain Manual",
		"Domain langsung ditambahkan ke DNS Sinkhole dan memutus akses seluruh browser.",
		quickContent,
	)
	g.cards = append(g.cards, quickCard)

	return container.NewBorder(
		container.New(layout.NewCustomPaddedLayout(0, 12, 0, 0), topSection),
		container.New(layout.NewCustomPaddedLayout(12, 0, 0, 0), quickCard.Root),
		nil,
		nil,
		g.chartPanel.Root,
	)
}

func (g *guiApp) buildMonitorPage(p Palette) fyne.CanvasObject {
	g.monitorList = widget.NewList(
		func() int {
			return len(g.logs)
		},
		func() fyne.CanvasObject {
			timeLbl := widget.NewLabel("00:00:00")
			domainLbl := widget.NewLabel("domain.example")
			domainLbl.TextStyle = fyne.TextStyle{Bold: true}
			badge := NewSourceBadge("dns")
			topRow := container.NewHBox(timeLbl, domainLbl, layout.NewSpacer(), badge.Root)

			reasonLbl := widget.NewLabel("Alasan deteksi")
			reasonLbl.Truncation = fyne.TextTruncateEllipsis

			return container.New(
				layout.NewCustomPaddedLayout(6, 6, 8, 8),
				container.NewVBox(topRow, reasonLbl),
			)
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < 0 || id >= len(g.logs) {
				return
			}
			ev := g.logs[id]
			padded := obj.(*fyne.Container)
			vbox := padded.Objects[0].(*fyne.Container)
			topRow := vbox.Objects[0].(*fyne.Container)
			reasonLbl := vbox.Objects[1].(*widget.Label)

			timeLbl := topRow.Objects[0].(*widget.Label)
			domainLbl := topRow.Objects[1].(*widget.Label)
			badgeStack := topRow.Objects[3].(*fyne.Container)

			timeLbl.SetText(formatEventTime(ev.Time))
			domainLbl.SetText(ev.Domain)
			updateBadgeStack(badgeStack, ev.Source)

			reason := ev.Reason
			if reason == "" {
				reason = "-"
			}
			reasonLbl.SetText("Alasan: " + reason)
		},
	)

	card := NewElevatedCard(
		p,
		"Live Monitor Blokir Real-Time",
		"Aliran event DNS Sinkhole, Community Blocklist, Inspector, Judol-Infra, dan DNS Correlation",
		g.monitorList,
	)
	g.cards = append(g.cards, card)
	return card.Root
}

func updateBadgeStack(stack *fyne.Container, source string) {
	if stack == nil || len(stack.Objects) < 2 {
		return
	}
	if bg, ok := stack.Objects[0].(*canvas.Rectangle); ok {
		bg.FillColor = SourceBadgeColor(source)
		bg.Refresh()
	}
	if pad, ok := stack.Objects[1].(*fyne.Container); ok && len(pad.Objects) > 0 {
		if center, ok := pad.Objects[0].(*fyne.Container); ok && len(center.Objects) > 0 {
			if txt, ok := center.Objects[0].(*canvas.Text); ok {
				txt.Text = SourceDisplayLabel(source)
				txt.Refresh()
			}
		}
	}
}

func (g *guiApp) buildBlacklistPage(p Palette) fyne.CanvasObject {
	g.blacklistSearch = widget.NewEntry()
	g.blacklistSearch.SetPlaceHolder("Cari domain di blacklist...")
	g.blacklistSearch.OnChanged = func(_ string) {
		g.applyBlacklistFilter()
	}

	addEntry := widget.NewEntry()
	addEntry.SetPlaceHolder("Tambah domain ke blacklist (misal: judol.site)")
	g.blacklistStatus = widget.NewLabel("")

	submitAdd := func() {
		domain := strings.TrimSpace(addEntry.Text)
		if domain == "" {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(g.ctx, 4*time.Second)
			defer cancel()
			err := g.client.BlockDomain(ctx, domain, "manual blacklist")
			fyne.Do(func() {
				if err != nil {
					g.blacklistStatus.SetText("Gagal menambah: " + err.Error())
					return
				}
				addEntry.SetText("")
				g.blacklistStatus.SetText("Ditambahkan ke blacklist: " + domain)
			})
			if err == nil {
				g.refreshAll()
			}
		}()
	}

	addEntry.OnSubmitted = func(_ string) { submitAdd() }
	addBtn := widget.NewButton("Tambah", submitAdd)
	addBtn.Importance = widget.HighImportance

	g.blacklistList = widget.NewList(
		func() int {
			return len(g.filteredBlacklist)
		},
		func() fyne.CanvasObject {
			lbl := widget.NewLabel("domain.example")
			btn := widget.NewButton("Hapus", nil)
			return container.New(
				layout.NewCustomPaddedLayout(4, 4, 6, 6),
				container.NewBorder(nil, nil, nil, btn, lbl),
			)
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < 0 || id >= len(g.filteredBlacklist) {
				return
			}
			domain := g.filteredBlacklist[id]
			padded := obj.(*fyne.Container)
			row := padded.Objects[0].(*fyne.Container)
			lbl := row.Objects[0].(*widget.Label)
			btn := row.Objects[1].(*widget.Button)
			lbl.SetText(domain)
			btn.OnTapped = func() {
				go func(target string) {
					ctx, cancel := context.WithTimeout(g.ctx, 4*time.Second)
					defer cancel()
					err := g.client.RemoveBlacklist(ctx, target)
					fyne.Do(func() {
						if err != nil {
							g.blacklistStatus.SetText("Gagal menghapus: " + err.Error())
						} else {
							g.blacklistStatus.SetText("Dihapus dari blacklist: " + target)
						}
					})
					if err == nil {
						g.refreshAll()
					}
				}(domain)
			}
		},
	)

	controls := container.NewVBox(
		g.blacklistSearch,
		container.NewBorder(nil, nil, nil, addBtn, addEntry),
		g.blacklistStatus,
	)
	topCard := NewElevatedCardVBox(p, "Kelola Blacklist Lokal", "Cari, tambah manual, atau cabut blokir domain tertentu", controls)
	listCard := NewElevatedCard(p, "Daftar Domain Terblokir", "", g.blacklistList)
	g.cards = append(g.cards, topCard, listCard)

	return container.NewBorder(
		container.New(layout.NewCustomPaddedLayout(0, 12, 0, 0), topCard.Root),
		nil,
		nil,
		nil,
		listCard.Root,
	)
}

func (g *guiApp) buildWhitelistPage(p Palette) fyne.CanvasObject {
	g.whitelistSearch = widget.NewEntry()
	g.whitelistSearch.SetPlaceHolder("Cari domain di whitelist...")
	g.whitelistSearch.OnChanged = func(_ string) {
		g.applyWhitelistFilter()
	}

	addEntry := widget.NewEntry()
	addEntry.SetPlaceHolder("Tambah domain pengecualian (misal: kampus.ac.id)")
	g.whitelistStatus = widget.NewLabel("")

	submitAdd := func() {
		domain := strings.TrimSpace(addEntry.Text)
		if domain == "" {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(g.ctx, 4*time.Second)
			defer cancel()
			err := g.client.AddWhitelist(ctx, domain)
			fyne.Do(func() {
				if err != nil {
					g.whitelistStatus.SetText("Gagal menambah whitelist: " + err.Error())
					return
				}
				addEntry.SetText("")
				g.whitelistStatus.SetText("Ditambahkan ke whitelist: " + domain)
			})
			if err == nil {
				g.refreshAll()
			}
		}()
	}

	addEntry.OnSubmitted = func(_ string) { submitAdd() }
	addBtn := widget.NewButton("Tambah Pengecualian", submitAdd)
	addBtn.Importance = widget.HighImportance

	g.whitelistList = widget.NewList(
		func() int {
			return len(g.filteredWhitelist)
		},
		func() fyne.CanvasObject {
			lbl := widget.NewLabel("domain.example")
			btn := widget.NewButton("Hapus", nil)
			return container.New(
				layout.NewCustomPaddedLayout(4, 4, 6, 6),
				container.NewBorder(nil, nil, nil, btn, lbl),
			)
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < 0 || id >= len(g.filteredWhitelist) {
				return
			}
			domain := g.filteredWhitelist[id]
			padded := obj.(*fyne.Container)
			row := padded.Objects[0].(*fyne.Container)
			lbl := row.Objects[0].(*widget.Label)
			btn := row.Objects[1].(*widget.Button)
			lbl.SetText(domain)
			btn.OnTapped = func() {
				go func(target string) {
					ctx, cancel := context.WithTimeout(g.ctx, 4*time.Second)
					defer cancel()
					err := g.client.RemoveWhitelist(ctx, target)
					fyne.Do(func() {
						if err != nil {
							g.whitelistStatus.SetText("Gagal menghapus: " + err.Error())
						} else {
							g.whitelistStatus.SetText("Dihapus dari whitelist: " + target)
						}
					})
					if err == nil {
						g.refreshAll()
					}
				}(domain)
			}
		},
	)

	controls := container.NewVBox(
		g.whitelistSearch,
		container.NewBorder(nil, nil, nil, addBtn, addEntry),
		g.whitelistStatus,
	)
	topCard := NewElevatedCardVBox(p, "Kelola Whitelist Pengecualian", "Domain di whitelist selalu diprioritaskan dan tidak pernah diblokir otomatis", controls)
	listCard := NewElevatedCard(p, "Daftar Domain Terkecualikan", "", g.whitelistList)
	g.cards = append(g.cards, topCard, listCard)

	return container.NewBorder(
		container.New(layout.NewCustomPaddedLayout(0, 12, 0, 0), topCard.Root),
		nil,
		nil,
		nil,
		listCard.Root,
	)
}

func (g *guiApp) buildSettingsPage(p Palette, initTheme, initStyle, initRange, initNotify string) fyne.CanvasObject {
	g.updatingSettingsUI = true

	g.themeRadio = widget.NewRadioGroup(
		[]string{"Dark Mode (Default)", "Light Mode"},
		func(selected string) {
			g.settingsMu.Lock()
			skip := g.updatingSettingsUI
			g.settingsMu.Unlock()
			if skip || selected == "" {
				return
			}
			mode := ThemeDark
			if selected == "Light Mode" {
				mode = ThemeLight
			}
			g.app.Preferences().SetString(prefKeyTheme, mode)
			g.applyTheme(mode)
		},
	)
	g.themeRadio.Horizontal = true
	if initTheme == ThemeLight {
		g.themeRadio.SetSelected("Light Mode")
	} else {
		g.themeRadio.SetSelected("Dark Mode (Default)")
	}

	g.chartStyleSelect = widget.NewSelect(
		[]string{ChartStyleLine, ChartStyleBar, ChartStyleArea, ChartStyleCandlestick},
		func(selected string) {
			g.settingsMu.Lock()
			skip := g.updatingSettingsUI
			g.settingsMu.Unlock()
			if skip || selected == "" {
				return
			}
			g.app.Preferences().SetString(prefKeyChartStyle, selected)
			if g.chartPanel != nil {
				g.chartPanel.SetStyle(selected)
			}
		},
	)
	g.chartStyleSelect.SetSelected(initStyle)

	g.chartRangeSelect = widget.NewSelect(
		[]string{"Hari (24 Jam)", "Minggu (7 Hari)", "Bulan (Kalender)", "Tahun (12 Bulan)"},
		func(selected string) {
			g.settingsMu.Lock()
			skip := g.updatingSettingsUI
			g.settingsMu.Unlock()
			if skip || selected == "" {
				return
			}
			r := rangeFromDisplayLabel(selected)
			g.app.Preferences().SetString(prefKeyChartRange, r)
			if g.chartPanel != nil {
				g.chartPanel.SetRange(r)
			}
		},
	)
	g.chartRangeSelect.SetSelected(displayLabelFromRange(initRange))

	g.notifyModeRadio = widget.NewRadioGroup(
		[]string{
			"Custom Popup + In-App (Default)",
			"In-App Toast Only",
			"OS Native",
			"Nonaktif",
		},
		func(selected string) {
			g.settingsMu.Lock()
			skip := g.updatingSettingsUI
			g.settingsMu.Unlock()
			if skip || selected == "" {
				return
			}
			mode := notifyModeFromLabel(selected)
			g.app.Preferences().SetString(prefKeyNotifyMode, mode)
			g.toastMgr.SetMode(mode)
		},
	)
	g.notifyModeRadio.SetSelected(notifyModeLabel(initNotify))

	g.updatingSettingsUI = false

	testToastBtn := widget.NewButtonWithIcon("Uji Notifikasi Toast", theme.InfoIcon(), func() {
		g.toastMgr.ShowPreview()
	})

	themeCard := NewElevatedCardVBox(
		p,
		"Tema Tampilan",
		"Pilih palet warna aplikasi (tersimpan otomatis)",
		g.themeRadio,
	)
	chartCard := NewElevatedCardVBox(
		p,
		"Preferensi Grafik Analitik",
		"Atur gaya visualisasi dan rentang kalender bawaan pada Dashboard",
		widget.NewForm(
			widget.NewFormItem("Gaya Chart", g.chartStyleSelect),
			widget.NewFormItem("Rentang Default", g.chartRangeSelect),
		),
	)
	notifyCard := NewElevatedCardVBox(
		p,
		"Sistem Notifikasi Kustom",
		"Debounce 10 detik per domain, maksimal 3 toast aktif, auto-dismiss 4 detik",
		container.NewVBox(
			g.notifyModeRadio,
			container.NewHBox(testToastBtn, layout.NewSpacer()),
		),
	)

	g.cards = append(g.cards, themeCard, chartCard, notifyCard)

	return container.NewVScroll(
		container.NewVBox(
			themeCard.Root,
			chartCard.Root,
			notifyCard.Root,
		),
	)
}

func (g *guiApp) syncChartStyleSetting(selectedStyle string) {
	if g.chartStyleSelect == nil {
		return
	}
	g.settingsMu.Lock()
	g.updatingSettingsUI = true
	g.settingsMu.Unlock()

	g.chartStyleSelect.SetSelected(selectedStyle)

	g.settingsMu.Lock()
	g.updatingSettingsUI = false
	g.settingsMu.Unlock()
}

func (g *guiApp) applyTheme(mode string) {
	g.theme.SetMode(mode)
	g.app.Settings().SetTheme(g.theme)

	p := g.theme.Palette()
	g.canvasBg.FillColor = p.Canvas
	g.canvasBg.Refresh()

	g.sidebar.ApplyTheme(p)
	g.statusPill.ApplyTheme(p)
	g.chartPanel.ApplyTheme(p)
	g.toastMgr.ApplyTheme(p)

	kpiAccents := [4]color.NRGBA{p.Primary, p.Info, p.Success, p.Warning}
	for i, kpi := range g.kpiCards {
		kpi.ApplyTheme(p, kpiAccents[i])
	}
	for _, card := range g.cards {
		card.ApplyTheme(p)
	}
	g.win.Content().Refresh()
}

func (g *guiApp) startBackgroundLoops() {
	go g.refreshAll()

	// Stream SSE real-time dengan auto-reconnect jika daemon restart.
	go g.client.StreamEvents(g.ctx, func(online bool) {
		g.setDaemonStatus(online)
		if online {
			g.refreshAll()
		}
	}, func(ev BlockEvent) {
		g.handleIncomingEvent(ev)
	})

	// Sinkronisasi berkala statistik dan grafik agar tetap akurat saat blokir latar belakang berlangsung.
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-g.ctx.Done():
				return
			case <-ticker.C:
				g.refreshStatsAndAnalytics()
			}
		}
	}()
}

func (g *guiApp) setDaemonStatus(online bool) {
	fyne.Do(func() {
		g.statusPill.SetOnline(online, g.theme.Palette())
	})
}

func (g *guiApp) refreshStatsAndAnalytics() {
	ctx, cancel := context.WithTimeout(g.ctx, 4*time.Second)
	defer cancel()

	stats, err := g.client.GetStats(ctx)
	if err != nil {
		g.setDaemonStatus(false)
		return
	}

	rangeType, dateStr := g.chartPanel.CurrentQueryParams()
	rep, errRep := g.client.GetAnalytics(ctx, rangeType, dateStr)

	fyne.Do(func() {
		g.statusPill.SetOnline(true, g.theme.Palette())
		g.kpiCards[0].SetValue(fmt.Sprintf("%d", stats.LocalBlacklistCount))
		g.kpiCards[1].SetValue(fmt.Sprintf("%d", stats.CommunityBlockCount))
		g.kpiCards[2].SetValue(fmt.Sprintf("%d", stats.TotalBlockedDomains))
		g.kpiCards[3].SetValue(fmt.Sprintf("%d", stats.SessionBlockedCount))
		if errRep == nil {
			g.chartPanel.UpdateReport(rep)
		}
	})
}

func (g *guiApp) refreshAnalytics(rangeType, dateStr string) {
	ctx, cancel := context.WithTimeout(g.ctx, 4*time.Second)
	defer cancel()

	rep, err := g.client.GetAnalytics(ctx, rangeType, dateStr)
	if err != nil {
		return
	}
	fyne.Do(func() {
		g.chartPanel.UpdateReport(rep)
	})
}

func (g *guiApp) refreshAll() {
	ctx, cancel := context.WithTimeout(g.ctx, 4*time.Second)
	defer cancel()

	stats, errStats := g.client.GetStats(ctx)
	logs, errLogs := g.client.GetLogs(ctx)
	bl, errBL := g.client.GetBlacklist(ctx)
	wl, errWL := g.client.GetWhitelist(ctx)

	rangeType, dateStr := g.chartPanel.CurrentQueryParams()
	rep, errRep := g.client.GetAnalytics(ctx, rangeType, dateStr)

	if errStats != nil {
		g.setDaemonStatus(false)
		return
	}

	// Urutkan log terbaru di baris paling atas untuk Live Monitor.
	var reversedLogs []BlockEvent
	if errLogs == nil {
		reversedLogs = make([]BlockEvent, len(logs))
		for i := range logs {
			reversedLogs[i] = logs[len(logs)-1-i]
		}
	}

	fyne.Do(func() {
		g.statusPill.SetOnline(true, g.theme.Palette())
		g.kpiCards[0].SetValue(fmt.Sprintf("%d", stats.LocalBlacklistCount))
		g.kpiCards[1].SetValue(fmt.Sprintf("%d", stats.CommunityBlockCount))
		g.kpiCards[2].SetValue(fmt.Sprintf("%d", stats.TotalBlockedDomains))
		g.kpiCards[3].SetValue(fmt.Sprintf("%d", stats.SessionBlockedCount))

		if errRep == nil {
			g.chartPanel.UpdateReport(rep)
		}
		if errLogs == nil {
			g.logs = reversedLogs
			g.monitorList.Refresh()
		}
		if errBL == nil {
			g.allBlacklist = bl
			g.applyBlacklistFilter()
		}
		if errWL == nil {
			g.allWhitelist = wl
			g.applyWhitelistFilter()
		}
	})
}

func (g *guiApp) handleIncomingEvent(ev BlockEvent) {
	fyne.Do(func() {
		updated := make([]BlockEvent, 0, min(len(g.logs)+1, maxMonitorRows))
		updated = append(updated, ev)
		for i := 0; i < len(g.logs) && len(updated) < maxMonitorRows; i++ {
			updated = append(updated, g.logs[i])
		}
		g.logs = updated
		g.monitorList.Refresh()
	})

	g.toastMgr.Notify(ev)
	go g.refreshAll()
}

func (g *guiApp) applyBlacklistFilter() {
	query := strings.ToLower(strings.TrimSpace(g.blacklistSearch.Text))
	g.filteredBlacklist = filterDomains(g.allBlacklist, query)
	g.blacklistList.Refresh()
}

func (g *guiApp) applyWhitelistFilter() {
	query := strings.ToLower(strings.TrimSpace(g.whitelistSearch.Text))
	g.filteredWhitelist = filterDomains(g.allWhitelist, query)
	g.whitelistList.Refresh()
}

func filterDomains(items []string, query string) []string {
	if query == "" {
		out := make([]string, len(items))
		copy(out, items)
		return out
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if strings.Contains(strings.ToLower(item), query) {
			out = append(out, item)
		}
	}
	return out
}

func formatEventTime(raw string) string {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	return t.Local().Format("15:04:05")
}
