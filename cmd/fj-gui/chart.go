package main

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	ChartStyleLine        = "Line"
	ChartStyleBar         = "Bar"
	ChartStyleArea        = "Area"
	ChartStyleCandlestick = "Candlestick"

	RangeDay   = "day"
	RangeWeek  = "week"
	RangeMonth = "month"
	RangeYear  = "year"
)

var (
	indonesianMonthsFull = [12]string{
		"Januari", "Februari", "Maret", "April", "Mei", "Juni",
		"Juli", "Agustus", "September", "Oktober", "November", "Desember",
	}
	indonesianMonthsShort = [12]string{
		"Jan", "Feb", "Mar", "Apr", "Mei", "Jun",
		"Jul", "Agu", "Sep", "Okt", "Nov", "Des",
	}
)

// FormatPeriodLabel membentuk label periode kalender aktif untuk header chart.
func FormatPeriodLabel(rangeType string, ref time.Time) string {
	locRef := ref.In(time.Local)
	switch rangeType {
	case RangeDay:
		return fmt.Sprintf("%d %s %d (24 jam)", locRef.Day(), indonesianMonthsFull[int(locRef.Month())-1], locRef.Year())
	case RangeWeek:
		start := locRef.AddDate(0, 0, -6)
		return fmt.Sprintf("%02d %s – %02d %s %d (7 hari)",
			start.Day(), indonesianMonthsShort[int(start.Month())-1],
			locRef.Day(), indonesianMonthsShort[int(locRef.Month())-1],
			locRef.Year())
	case RangeMonth:
		days := time.Date(locRef.Year(), locRef.Month()+1, 0, 0, 0, 0, 0, time.Local).Day()
		return fmt.Sprintf("%s %d (%d hari)", indonesianMonthsFull[int(locRef.Month())-1], locRef.Year(), days)
	case RangeYear:
		return fmt.Sprintf("Tahun %d (12 bulan)", locRef.Year())
	default:
		return locRef.Format("2006-01-02")
	}
}

// StepDate menggeser tanggal referensi kalender maju/mundur sesuai rentang aktif.
func StepDate(rangeType string, ref time.Time, delta int) time.Time {
	locRef := ref.In(time.Local)
	switch rangeType {
	case RangeDay:
		return locRef.AddDate(0, 0, delta)
	case RangeWeek:
		return locRef.AddDate(0, 0, 7*delta)
	case RangeMonth:
		first := time.Date(locRef.Year(), locRef.Month(), 1, 0, 0, 0, 0, time.Local)
		return first.AddDate(0, delta, 0)
	case RangeYear:
		return time.Date(locRef.Year()+delta, locRef.Month(), 1, 0, 0, 0, 0, time.Local)
	default:
		return locRef.AddDate(0, 0, delta)
	}
}

func rangeFromDisplayLabel(label string) string {
	switch {
	case strings.HasPrefix(label, "Hari"):
		return RangeDay
	case strings.HasPrefix(label, "Minggu"):
		return RangeWeek
	case strings.HasPrefix(label, "Bulan"):
		return RangeMonth
	case strings.HasPrefix(label, "Tahun"):
		return RangeYear
	default:
		return RangeDay
	}
}

func displayLabelFromRange(rangeType string) string {
	switch rangeType {
	case RangeWeek:
		return "Minggu (7 Hari)"
	case RangeMonth:
		return "Bulan (Kalender)"
	case RangeYear:
		return "Tahun (12 Bulan)"
	default:
		return "Hari (24 Jam)"
	}
}

// AnalyticsChart adalah widget grafik vektor kustom berbasis fyne/canvas
// yang mendukung gaya Line, Bar, Area, dan Candlestick (OHLC).
type AnalyticsChart struct {
	widget.BaseWidget

	mu      sync.RWMutex
	buckets []AnalyticsBucket
	style   string
	palette Palette
}

func NewAnalyticsChart(p Palette, style string) *AnalyticsChart {
	if style == "" {
		style = ChartStyleArea
	}
	c := &AnalyticsChart{
		style:   style,
		palette: p,
	}
	c.ExtendBaseWidget(c)
	return c
}

func (c *AnalyticsChart) SetData(buckets []AnalyticsBucket) {
	c.mu.Lock()
	c.buckets = append([]AnalyticsBucket(nil), buckets...)
	c.mu.Unlock()
	c.Refresh()
}

func (c *AnalyticsChart) SetStyle(style string) {
	if style == "" {
		return
	}
	c.mu.Lock()
	c.style = style
	c.mu.Unlock()
	c.Refresh()
}

func (c *AnalyticsChart) ApplyTheme(p Palette) {
	c.mu.Lock()
	c.palette = p
	c.mu.Unlock()
	c.Refresh()
}

func (c *AnalyticsChart) MinSize() fyne.Size {
	return fyne.NewSize(380, 220)
}

func (c *AnalyticsChart) CreateRenderer() fyne.WidgetRenderer {
	return &analyticsChartRenderer{chart: c}
}

type analyticsChartRenderer struct {
	chart   *AnalyticsChart
	objects []fyne.CanvasObject
	size    fyne.Size
}

func (r *analyticsChartRenderer) MinSize() fyne.Size {
	return r.chart.MinSize()
}

func (r *analyticsChartRenderer) Layout(size fyne.Size) {
	r.size = size
	r.rebuild()
}

func (r *analyticsChartRenderer) Refresh() {
	r.rebuild()
	canvas.Refresh(r.chart)
}

func (r *analyticsChartRenderer) Objects() []fyne.CanvasObject {
	return r.objects
}

func (r *analyticsChartRenderer) Destroy() {}

func (r *analyticsChartRenderer) rebuild() {
	w := r.size.Width
	h := r.size.Height
	if w <= 0 || h <= 0 {
		w = r.MinSize().Width
		h = r.MinSize().Height
	}

	r.chart.mu.RLock()
	buckets := append([]AnalyticsBucket(nil), r.chart.buckets...)
	style := r.chart.style
	p := r.chart.palette
	r.chart.mu.RUnlock()

	objs := make([]fyne.CanvasObject, 0, len(buckets)*6+16)

	const (
		leftPad   float32 = 42
		rightPad  float32 = 14
		topPad    float32 = 14
		bottomPad float32 = 28
	)

	plotW := w - leftPad - rightPad
	plotH := h - topPad - bottomPad
	if plotW < 40 || plotH < 40 {
		r.objects = objs
		return
	}

	// Hitung skala sumbu Y bulat ke kelipatan 4 agar 4 gridline horizontal selalu rapi.
	rawMax := 0
	for _, b := range buckets {
		if b.Count > rawMax {
			rawMax = b.Count
		}
		if style == ChartStyleCandlestick && b.High > rawMax {
			rawMax = b.High
		}
	}
	scaleMax := 4
	if rawMax > 4 {
		scaleMax = ((rawMax + 3) / 4) * 4
	}

	yForValue := func(val int) float32 {
		if val <= 0 {
			return topPad + plotH
		}
		ratio := float32(val) / float32(scaleMax)
		if ratio > 1 {
			ratio = 1
		}
		return topPad + plotH - ratio*plotH
	}

	// Gambar 4 gridline horizontal + baseline + label Y.
	for step := 0; step <= 4; step++ {
		val := (scaleMax * step) / 4
		y := yForValue(val)

		grid := canvas.NewLine(p.GridLine)
		grid.StrokeWidth = 1
		if step == 0 {
			grid.StrokeColor = p.Border
		}
		grid.Position1 = fyne.NewPos(leftPad, y)
		grid.Position2 = fyne.NewPos(leftPad+plotW, y)
		objs = append(objs, grid)

		yLbl := canvas.NewText(fmt.Sprintf("%d", val), p.Muted)
		yLbl.TextSize = 10
		yLbl.Alignment = fyne.TextAlignTrailing
		yLbl.Move(fyne.NewPos(4, y-7))
		yLbl.Resize(fyne.NewSize(leftPad-10, 14))
		objs = append(objs, yLbl)
	}

	n := len(buckets)
	if n == 0 {
		emptyTxt := canvas.NewText("Belum ada data analitik untuk periode ini", p.Muted)
		emptyTxt.TextSize = 12
		emptyTxt.Alignment = fyne.TextAlignCenter
		emptyTxt.Move(fyne.NewPos(leftPad, topPad+plotH/2-8))
		emptyTxt.Resize(fyne.NewSize(plotW, 18))
		objs = append(objs, emptyTxt)
		r.objects = objs
		return
	}

	slotW := plotW / float32(n)
	xCenter := func(idx int) float32 {
		return leftPad + (float32(idx)+0.5)*slotW
	}

	// Hitung jarak minimum label sumbu X agar tidak tumpang tindih pada 24 jam atau 31 hari.
	labelStep := 1
	for float32(n/labelStep)*34 > plotW && labelStep < n {
		labelStep++
	}
	for i, b := range buckets {
		if i%labelStep != 0 && i != n-1 {
			continue
		}
		// Hindari tabrakan label kedua terakhir dengan label terakhir.
		if i != n-1 && (n-1)%labelStep != 0 && float32(n-1-i)*slotW < 28 {
			continue
		}
		xLbl := canvas.NewText(b.Label, p.Muted)
		xLbl.TextSize = 10
		xLbl.Alignment = fyne.TextAlignCenter
		lblW := float32(math.Max(float64(slotW), 34))
		xLbl.Move(fyne.NewPos(xCenter(i)-lblW/2, topPad+plotH+6))
		xLbl.Resize(fyne.NewSize(lblW, 16))
		objs = append(objs, xLbl)
	}

	baselineY := topPad + plotH

	switch style {
	case ChartStyleBar:
		barW := slotW * 0.62
		if barW > 28 {
			barW = 28
		}
		if barW < 4 {
			barW = 4
		}
		for i, b := range buckets {
			if b.Count <= 0 {
				continue
			}
			yTop := yForValue(b.Count)
			barH := baselineY - yTop
			if barH < 2 {
				barH = 2
			}
			rect := canvas.NewRectangle(p.Primary)
			rect.CornerRadius = 4
			rect.Move(fyne.NewPos(xCenter(i)-barW/2, baselineY-barH))
			rect.Resize(fyne.NewSize(barW, barH))
			objs = append(objs, rect)
		}

	case ChartStyleArea:
		fillCol := color.NRGBA{R: p.Primary.R, G: p.Primary.G, B: p.Primary.B, A: 55}
		if n == 1 {
			yTop := yForValue(buckets[0].Count)
			if baselineY-yTop > 0 {
				col := canvas.NewRectangle(fillCol)
				col.Move(fyne.NewPos(xCenter(0)-10, yTop))
				col.Resize(fyne.NewSize(20, baselineY-yTop))
				objs = append(objs, col)
			}
		} else {
			// Interpolasi potongan kolom tipis di bawah garis agar kurva area terisi mulus tanpa library berat.
			stepsPerSeg := 120 / (n - 1)
			if stepsPerSeg < 2 {
				stepsPerSeg = 2
			}
			if stepsPerSeg > 12 {
				stepsPerSeg = 12
			}
			for i := 0; i < n-1; i++ {
				x1, y1 := xCenter(i), yForValue(buckets[i].Count)
				x2, y2 := xCenter(i+1), yForValue(buckets[i+1].Count)
				segW := (x2 - x1) / float32(stepsPerSeg)
				for s := 0; s < stepsPerSeg; s++ {
					t := (float32(s) + 0.5) / float32(stepsPerSeg)
					yInterp := y1 + (y2-y1)*t
					colH := baselineY - yInterp
					if colH <= 0.5 {
						continue
					}
					strip := canvas.NewRectangle(fillCol)
					strip.Move(fyne.NewPos(x1+float32(s)*segW, yInterp))
					strip.Resize(fyne.NewSize(segW+0.5, colH))
					objs = append(objs, strip)
				}
			}
		}
		objs = append(objs, drawLineAndNodes(buckets, xCenter, yForValue, p)...)

	case ChartStyleCandlestick:
		bodyW := slotW * 0.52
		if bodyW > 18 {
			bodyW = 18
		}
		if bodyW < 4 {
			bodyW = 4
		}
		for i, b := range buckets {
			cx := xCenter(i)
			if b.Count == 0 && b.High == 0 && b.Low == 0 && b.Open == 0 && b.Close == 0 {
				dash := canvas.NewRectangle(p.Border)
				dash.Move(fyne.NewPos(cx-bodyW/2, baselineY-1.5))
				dash.Resize(fyne.NewSize(bodyW, 2))
				objs = append(objs, dash)
				continue
			}

			candleCol := p.Success // Tren naik / stabil (Close >= Open)
			if b.Close < b.Open {
				candleCol = p.Primary // Tren turun (Close < Open)
			}

			yHigh := yForValue(b.High)
			yLow := yForValue(b.Low)
			wick := canvas.NewLine(candleCol)
			wick.StrokeWidth = 1.5
			wick.Position1 = fyne.NewPos(cx, yHigh)
			wick.Position2 = fyne.NewPos(cx, yLow)
			objs = append(objs, wick)

			yOpen := yForValue(b.Open)
			yClose := yForValue(b.Close)
			yTop := yOpen
			yBot := yClose
			if yClose < yOpen {
				yTop = yClose
				yBot = yOpen
			}
			bodyH := yBot - yTop
			if bodyH < 3 {
				bodyH = 3
				yTop -= 1.5
				if yTop+bodyH > baselineY {
					yTop = baselineY - bodyH
				}
			}

			body := canvas.NewRectangle(candleCol)
			body.CornerRadius = 2
			body.Move(fyne.NewPos(cx-bodyW/2, yTop))
			body.Resize(fyne.NewSize(bodyW, bodyH))
			objs = append(objs, body)
		}

	default: // ChartStyleLine
		objs = append(objs, drawLineAndNodes(buckets, xCenter, yForValue, p)...)
	}

	r.objects = objs
}

func drawLineAndNodes(buckets []AnalyticsBucket, xCenter func(int) float32, yForValue func(int) float32, p Palette) []fyne.CanvasObject {
	n := len(buckets)
	objs := make([]fyne.CanvasObject, 0, n*2)
	for i := 0; i < n-1; i++ {
		ln := canvas.NewLine(p.Primary)
		ln.StrokeWidth = 2.5
		ln.Position1 = fyne.NewPos(xCenter(i), yForValue(buckets[i].Count))
		ln.Position2 = fyne.NewPos(xCenter(i+1), yForValue(buckets[i+1].Count))
		objs = append(objs, ln)
	}
	for i, b := range buckets {
		dot := canvas.NewCircle(p.Primary)
		dot.StrokeColor = p.Surface
		dot.StrokeWidth = 1.5
		cx, cy := xCenter(i), yForValue(b.Count)
		dot.Move(fyne.NewPos(cx-4, cy-4))
		dot.Resize(fyne.NewSize(8, 8))
		objs = append(objs, dot)
	}
	return objs
}

// ChartPanel membungkus AnalyticsChart beserta pemilih periode, navigasi kalender, dan shortcut gaya chart.
type ChartPanel struct {
	mu           sync.Mutex
	rangeType    string
	refDate      time.Time
	style        string
	updatingUI   bool
	onQuery      func(rangeType string, dateStr string)
	onStyleSaved func(style string)

	chart       *AnalyticsChart
	rangeBtns   map[string]*widget.Button
	periodLbl   *widget.Label
	totalLbl    *widget.Label
	styleSelect *widget.Select
	card        *ElevatedCard
	Root        fyne.CanvasObject
}

func NewChartPanel(p Palette, initialRange, initialStyle string, onQuery func(rangeType, dateStr string), onStyleSaved func(style string)) *ChartPanel {
	if initialRange != RangeWeek && initialRange != RangeMonth && initialRange != RangeYear {
		initialRange = RangeDay
	}
	if initialStyle == "" {
		initialStyle = ChartStyleArea
	}

	cp := &ChartPanel{
		rangeType:    initialRange,
		refDate:      time.Now().In(time.Local),
		style:        initialStyle,
		onQuery:      onQuery,
		onStyleSaved: onStyleSaved,
		chart:        NewAnalyticsChart(p, initialStyle),
		rangeBtns:    make(map[string]*widget.Button),
	}

	cp.periodLbl = widget.NewLabel(FormatPeriodLabel(cp.rangeType, cp.refDate))
	cp.periodLbl.TextStyle = fyne.TextStyle{Bold: true}
	cp.totalLbl = widget.NewLabel("Total blokir: 0")

	rangeOrder := []struct {
		key   string
		label string
	}{
		{RangeDay, "Hari"},
		{RangeWeek, "Minggu"},
		{RangeMonth, "Bulan"},
		{RangeYear, "Tahun"},
	}

	rangeSeg := container.NewHBox()
	for _, r := range rangeOrder {
		key := r.key
		btn := widget.NewButton(r.label, func() {
			cp.SetRange(key)
		})
		cp.rangeBtns[key] = btn
		rangeSeg.Add(btn)
	}

	prevBtn := widget.NewButtonWithIcon("", theme.NavigateBackIcon(), func() {
		cp.step(-1)
	})
	nextBtn := widget.NewButtonWithIcon("", theme.NavigateNextIcon(), func() {
		cp.step(1)
	})
	todayBtn := widget.NewButton("Hari Ini", func() {
		cp.mu.Lock()
		cp.refDate = time.Now().In(time.Local)
		cp.mu.Unlock()
		cp.syncAndTrigger()
	})

	cp.styleSelect = widget.NewSelect(
		[]string{ChartStyleLine, ChartStyleBar, ChartStyleArea, ChartStyleCandlestick},
		func(selected string) {
			cp.mu.Lock()
			if cp.updatingUI || selected == "" || cp.style == selected {
				cp.mu.Unlock()
				return
			}
			cp.style = selected
			cb := cp.onStyleSaved
			cp.mu.Unlock()

			cp.chart.SetStyle(selected)
			if cb != nil {
				cb(selected)
			}
		},
	)
	cp.updatingUI = true
	cp.styleSelect.SetSelected(initialStyle)
	cp.updatingUI = false

	navRow := container.NewHBox(
		rangeSeg,
		widget.NewSeparator(),
		prevBtn,
		cp.periodLbl,
		nextBtn,
		todayBtn,
		layout.NewSpacer(),
		cp.totalLbl,
		cp.styleSelect,
	)

	cp.refreshRangeButtons()
	content := container.NewBorder(navRow, nil, nil, nil, cp.chart)
	cp.card = NewElevatedCard(p, "Aktivitas Pemblokiran Kalender", "Statistik historis berbasis kalender asli & OHLC", content)
	cp.Root = cp.card.Root
	return cp
}

func (cp *ChartPanel) CurrentQueryParams() (string, string) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	return cp.rangeType, cp.refDate.Format("2006-01-02")
}

func (cp *ChartPanel) SetRange(rangeType string) {
	if rangeType != RangeDay && rangeType != RangeWeek && rangeType != RangeMonth && rangeType != RangeYear {
		return
	}
	cp.mu.Lock()
	cp.rangeType = rangeType
	cp.mu.Unlock()
	cp.syncAndTrigger()
}

func (cp *ChartPanel) SetStyle(style string) {
	if style == "" {
		return
	}
	cp.mu.Lock()
	cp.style = style
	cp.updatingUI = true
	cp.mu.Unlock()

	cp.styleSelect.SetSelected(style)
	cp.chart.SetStyle(style)

	cp.mu.Lock()
	cp.updatingUI = false
	cp.mu.Unlock()
}

func (cp *ChartPanel) UpdateReport(rep AnalyticsReport) {
	cp.chart.SetData(rep.Buckets)
	cp.totalLbl.SetText(fmt.Sprintf("Total blokir: %d", rep.Total))
}

func (cp *ChartPanel) ApplyTheme(p Palette) {
	cp.card.ApplyTheme(p)
	cp.chart.ApplyTheme(p)
}

func (cp *ChartPanel) step(delta int) {
	cp.mu.Lock()
	cp.refDate = StepDate(cp.rangeType, cp.refDate, delta)
	cp.mu.Unlock()
	cp.syncAndTrigger()
}

func (cp *ChartPanel) syncAndTrigger() {
	cp.mu.Lock()
	rt := cp.rangeType
	rd := cp.refDate
	cb := cp.onQuery
	cp.mu.Unlock()

	cp.periodLbl.SetText(FormatPeriodLabel(rt, rd))
	cp.refreshRangeButtons()
	if cb != nil {
		cb(rt, rd.Format("2006-01-02"))
	}
}

func (cp *ChartPanel) refreshRangeButtons() {
	cp.mu.Lock()
	active := cp.rangeType
	cp.mu.Unlock()

	for key, btn := range cp.rangeBtns {
		if key == active {
			btn.Importance = widget.HighImportance
		} else {
			btn.Importance = widget.MediumImportance
		}
		btn.Refresh()
	}
}
