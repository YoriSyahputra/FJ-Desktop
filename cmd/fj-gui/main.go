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

const maxMonitorRows = 100

var (
	colorOnline  = color.NRGBA{R: 34, G: 197, B: 94, A: 255}
	colorOffline = color.NRGBA{R: 239, G: 68, B: 68, A: 255}
)

type guiApp struct {
	app    fyne.App
	win    fyne.Window
	client *Client
	ctx    context.Context
	cancel context.CancelFunc

	// State tampilan yang hanya dimutasi di thread UI melalui fyne.Do.
	logs              []BlockEvent
	allBlacklist      []string
	filteredBlacklist []string
	allWhitelist      []string
	filteredWhitelist []string

	// Elemen Dashboard
	statusDot         *canvas.Circle
	statusLabel       *widget.Label
	localCountLabel   *widget.Label
	commCountLabel    *widget.Label
	sessionCountLabel *widget.Label
	quickFeedback     *widget.Label

	// Elemen List per tab
	monitorList     *widget.List
	blacklistSearch *widget.Entry
	blacklistList   *widget.List
	blacklistStatus *widget.Label
	whitelistSearch *widget.Entry
	whitelistList   *widget.List
	whitelistStatus *widget.Label

	notifyMu     sync.Mutex
	lastNotified map[string]time.Time
}

func main() {
	apiAddr := flag.String("api-addr", defaultAPIURL, "alamat endpoint HTTP API daemon FJ-Desktop")
	flag.Parse()

	a := app.NewWithID("com.yorisyahputra.fjdesktop")
	iconRes := fyne.NewStaticResource("icon.png", assets.IconPNG)
	a.SetIcon(iconRes)

	w := a.NewWindow("FJ-Desktop — Anti-Judol DNS Blocker")
	w.SetIcon(iconRes)
	w.Resize(fyne.NewSize(880, 600))

	ctx, cancel := context.WithCancel(context.Background())
	ui := &guiApp{
		app:          a,
		win:          w,
		client:       NewClient(*apiAddr),
		ctx:          ctx,
		cancel:       cancel,
		lastNotified: make(map[string]time.Time),
	}

	ui.setupSystemTray(iconRes)

	// Menutup jendela hanya menyembunyikannya ke System Tray agar monitoring tetap berjalan.
	w.SetCloseIntercept(func() {
		w.Hide()
	})

	tabs := container.NewAppTabs(
		container.NewTabItemWithIcon("Dashboard", theme.HomeIcon(), ui.buildDashboardTab()),
		container.NewTabItemWithIcon("Live Monitor", theme.VisibilityIcon(), ui.buildMonitorTab()),
		container.NewTabItemWithIcon("Blacklist", theme.CancelIcon(), ui.buildBlacklistTab()),
		container.NewTabItemWithIcon("Whitelist", theme.ConfirmIcon(), ui.buildWhitelistTab()),
	)
	tabs.SetTabLocation(container.TabLocationTop)

	w.SetContent(tabs)
	ui.startBackgroundLoops()
	w.ShowAndRun()
	cancel()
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

func (g *guiApp) buildDashboardTab() fyne.CanvasObject {
	g.statusDot = canvas.NewCircle(colorOffline)
	dotBox := container.NewGridWrap(fyne.NewSize(14, 14), g.statusDot)
	g.statusLabel = widget.NewLabel("Status Daemon: Menghubungkan...")
	g.statusLabel.TextStyle = fyne.TextStyle{Bold: true}

	refreshBtn := widget.NewButtonWithIcon("Segarkan Data", theme.ViewRefreshIcon(), func() {
		go g.refreshAll()
	})

	statusRow := container.NewHBox(
		container.NewCenter(dotBox),
		g.statusLabel,
		layout.NewSpacer(),
		refreshBtn,
	)

	g.localCountLabel = widget.NewLabel("0")
	g.commCountLabel = widget.NewLabel("0")
	g.sessionCountLabel = widget.NewLabel("0")

	statsGrid := container.NewGridWithColumns(
		3,
		makeStatCard("Total Blacklist Lokal", g.localCountLabel),
		makeStatCard("Total Blocklist Komunitas", g.commCountLabel),
		makeStatCard("Total Diblokir Sesi Ini", g.sessionCountLabel),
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

	quickBlockCard := widget.NewCard(
		"Blokir Domain Manual",
		"Domain langsung ditambahkan ke DNS Sinkhole dan memutus akses seluruh browser.",
		container.NewVBox(
			container.NewBorder(nil, nil, nil, blockBtn, domainInput),
			g.quickFeedback,
		),
	)

	return container.NewPadded(
		container.NewVBox(
			widget.NewCard("", "", statusRow),
			statsGrid,
			quickBlockCard,
		),
	)
}

func makeStatCard(title string, valueLabel *widget.Label) fyne.CanvasObject {
	valueLabel.TextStyle = fyne.TextStyle{Bold: true}
	valueLabel.Alignment = fyne.TextAlignCenter
	return widget.NewCard(title, "", container.NewPadded(valueLabel))
}

func (g *guiApp) buildMonitorTab() fyne.CanvasObject {
	g.monitorList = widget.NewList(
		func() int {
			return len(g.logs)
		},
		func() fyne.CanvasObject {
			top := widget.NewLabel("00:00:00  |  domain.example  [DNS]")
			top.TextStyle = fyne.TextStyle{Bold: true}
			sub := widget.NewLabel("Alasan deteksi")
			sub.Truncation = fyne.TextTruncateEllipsis
			return container.NewPadded(container.NewVBox(top, sub))
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < 0 || id >= len(g.logs) {
				return
			}
			ev := g.logs[id]
			padded := obj.(*fyne.Container)
			vbox := padded.Objects[0].(*fyne.Container)
			top := vbox.Objects[0].(*widget.Label)
			sub := vbox.Objects[1].(*widget.Label)

			src := strings.ToUpper(ev.Source)
			if ev.Source == "compromised-official" {
				src = "PERINGATAN SITUS RESMI"
			} else if src == "" {
				src = "DNS"
			}
			top.SetText(fmt.Sprintf("%s  |  %s  [%s]", formatEventTime(ev.Time), ev.Domain, src))
			reason := ev.Reason
			if reason == "" {
				reason = "-"
			}
			sub.SetText("Alasan: " + reason)
		},
	)

	header := widget.NewLabel("Log Real-Time Domain Judol Terblokir (SSE Auto-Reconnect)")
	header.TextStyle = fyne.TextStyle{Bold: true}

	return container.NewPadded(
		container.NewBorder(header, nil, nil, nil, g.monitorList),
	)
}

func (g *guiApp) buildBlacklistTab() fyne.CanvasObject {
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

	g.blacklistList = widget.NewList(
		func() int {
			return len(g.filteredBlacklist)
		},
		func() fyne.CanvasObject {
			lbl := widget.NewLabel("domain.example")
			btn := widget.NewButton("Hapus", nil)
			return container.NewBorder(nil, nil, nil, btn, lbl)
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < 0 || id >= len(g.filteredBlacklist) {
				return
			}
			domain := g.filteredBlacklist[id]
			row := obj.(*fyne.Container)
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

	topBox := container.NewVBox(
		g.blacklistSearch,
		container.NewBorder(nil, nil, nil, addBtn, addEntry),
		g.blacklistStatus,
	)

	return container.NewPadded(
		container.NewBorder(topBox, nil, nil, nil, g.blacklistList),
	)
}

func (g *guiApp) buildWhitelistTab() fyne.CanvasObject {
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

	g.whitelistList = widget.NewList(
		func() int {
			return len(g.filteredWhitelist)
		},
		func() fyne.CanvasObject {
			lbl := widget.NewLabel("domain.example")
			btn := widget.NewButton("Hapus", nil)
			return container.NewBorder(nil, nil, nil, btn, lbl)
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < 0 || id >= len(g.filteredWhitelist) {
				return
			}
			domain := g.filteredWhitelist[id]
			row := obj.(*fyne.Container)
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

	topBox := container.NewVBox(
		g.whitelistSearch,
		container.NewBorder(nil, nil, nil, addBtn, addEntry),
		g.whitelistStatus,
	)

	return container.NewPadded(
		container.NewBorder(topBox, nil, nil, nil, g.whitelistList),
	)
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

	// Sinkronisasi berkala statistik dan daftar agar tetap konsisten saat community blocklist refresh.
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-g.ctx.Done():
				return
			case <-ticker.C:
				g.refreshStatsOnly()
			}
		}
	}()
}

func (g *guiApp) setDaemonStatus(online bool) {
	fyne.Do(func() {
		if online {
			g.statusDot.FillColor = colorOnline
			g.statusLabel.SetText("Status Daemon: ONLINE")
		} else {
			g.statusDot.FillColor = colorOffline
			g.statusLabel.SetText("Status Daemon: OFFLINE (mencoba menyambung ulang...)")
		}
		g.statusDot.Refresh()
	})
}

func (g *guiApp) refreshStatsOnly() {
	ctx, cancel := context.WithTimeout(g.ctx, 4*time.Second)
	defer cancel()

	stats, err := g.client.GetStats(ctx)
	if err != nil {
		g.setDaemonStatus(false)
		return
	}

	fyne.Do(func() {
		g.statusDot.FillColor = colorOnline
		g.statusLabel.SetText("Status Daemon: ONLINE")
		g.statusDot.Refresh()
		g.localCountLabel.SetText(fmt.Sprintf("%d", stats.LocalBlacklistCount))
		g.commCountLabel.SetText(fmt.Sprintf("%d", stats.CommunityBlockCount))
		g.sessionCountLabel.SetText(fmt.Sprintf("%d", stats.SessionBlockedCount))
	})
}

func (g *guiApp) refreshAll() {
	ctx, cancel := context.WithTimeout(g.ctx, 4*time.Second)
	defer cancel()

	stats, errStats := g.client.GetStats(ctx)
	logs, errLogs := g.client.GetLogs(ctx)
	bl, errBL := g.client.GetBlacklist(ctx)
	wl, errWL := g.client.GetWhitelist(ctx)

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
		g.statusDot.FillColor = colorOnline
		g.statusLabel.SetText("Status Daemon: ONLINE")
		g.statusDot.Refresh()
		g.localCountLabel.SetText(fmt.Sprintf("%d", stats.LocalBlacklistCount))
		g.commCountLabel.SetText(fmt.Sprintf("%d", stats.CommunityBlockCount))
		g.sessionCountLabel.SetText(fmt.Sprintf("%d", stats.SessionBlockedCount))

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

	g.maybeSendNotification(ev)
	go g.refreshAll()
}

func (g *guiApp) maybeSendNotification(ev BlockEvent) {
	now := time.Now()
	g.notifyMu.Lock()
	last, seen := g.lastNotified[ev.Domain]
	if seen && now.Sub(last) < 2*time.Second {
		g.notifyMu.Unlock()
		return
	}
	g.lastNotified[ev.Domain] = now
	g.notifyMu.Unlock()

	title := "FJ-Desktop: Judol Diblokir"
	if ev.Source == "compromised-official" {
		title = "FJ-Desktop: Peringatan Situs Resmi Terinjeksi"
	}
	body := ev.Domain
	if ev.Reason != "" {
		body = fmt.Sprintf("%s — %s", ev.Domain, ev.Reason)
	}
	fyne.Do(func() {
		g.app.SendNotification(fyne.NewNotification(title, body))
	})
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
