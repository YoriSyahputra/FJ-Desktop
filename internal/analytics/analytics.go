package analytics

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	DefaultFlushDelay = 2 * time.Second
	hourKeyLayout     = "2006-01-02 15"
	dateParamLayout   = "2006-01-02"
)

var shortMonthNamesID = [12]string{
	"Jan", "Feb", "Mar", "Apr", "Mei", "Jun",
	"Jul", "Agu", "Sep", "Okt", "Nov", "Des",
}

// HourBucket menyimpan jumlah blokir per jam beserta 4 sub-interval 15 menit (q1..q4).
type HourBucket struct {
	Total int `json:"total"`
	Q1    int `json:"q1"`
	Q2    int `json:"q2"`
	Q3    int `json:"q3"`
	Q4    int `json:"q4"`
}

// Bucket merepresentasikan satu titik data kalender beserta nilai OHLC untuk chart Candlestick/Bar.
type Bucket struct {
	Label string `json:"label"`
	Count int    `json:"count"`
	Open  int    `json:"open"`
	High  int    `json:"high"`
	Low   int    `json:"low"`
	Close int    `json:"close"`
}

// Report adalah payload hasil kueri analitik untuk rentang day|week|month|year.
type Report struct {
	Range   string   `json:"range"`
	Date    string   `json:"date"`
	Total   int      `json:"total"`
	Buckets []Bucket `json:"buckets"`
}

type filePayload struct {
	Hours map[string]HourBucket `json:"hours"`
}

// Option mengonfigurasi analytics.Store.
type Option func(*Store)

// WithFlushDelay mengatur jeda debounce penulisan ke disk (berguna untuk pengujian).
func WithFlushDelay(d time.Duration) Option {
	return func(s *Store) {
		if d > 0 {
			s.flushDelay = d
		}
	}
}

// Store mengelola statistik blokir persisten (analytics.json) dengan penulisan atomic + debounced flush.
type Store struct {
	filePath   string
	flushDelay time.Duration

	mu         sync.Mutex
	hours      map[string]HourBucket
	dirty      bool
	closed     bool
	flushTimer *time.Timer

	flushMu sync.Mutex
}

// New membuat instance analytics.Store dan memuat data dari analytics.json jika sudah ada.
func New(filePath string, opts ...Option) (*Store, error) {
	if strings.TrimSpace(filePath) == "" {
		return nil, errors.New("filePath analytics tidak boleh kosong")
	}

	s := &Store{
		filePath:   filePath,
		flushDelay: DefaultFlushDelay,
		hours:      make(map[string]HourBucket),
	}
	for _, opt := range opts {
		opt(s)
	}

	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// RecordNow mencatat +1 kejadian blokir pada waktu lokal saat ini.
func (s *Store) RecordNow() {
	s.Record(time.Now())
}

// Record mencatat +1 kejadian blokir pada timestamp tertentu (dikonversi ke timezone lokal OS).
func (s *Store) Record(t time.Time) {
	localTime := t.In(time.Local)
	key := localTime.Format(hourKeyLayout)
	minute := localTime.Minute()

	s.mu.Lock()
	b := s.hours[key]
	b.Total++
	switch {
	case minute < 15:
		b.Q1++
	case minute < 30:
		b.Q2++
	case minute < 45:
		b.Q3++
	default:
		b.Q4++
	}
	s.hours[key] = b
	s.dirty = true

	if !s.closed {
		if s.flushTimer != nil {
			s.flushTimer.Stop()
		}
		s.flushTimer = time.AfterFunc(s.flushDelay, func() {
			_ = s.Flush()
		})
	}
	s.mu.Unlock()
}

// Flush menulis perubahan tertunda ke disk secara atomic jika ada data baru (dirty).
func (s *Store) Flush() error {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()

	s.mu.Lock()
	if !s.dirty {
		s.mu.Unlock()
		return nil
	}
	snapshot := make(map[string]HourBucket, len(s.hours))
	for k, v := range s.hours {
		snapshot[k] = v
	}
	s.dirty = false
	s.mu.Unlock()

	if err := writeJSONAtomic(s.filePath, filePayload{Hours: snapshot}); err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
		return err
	}
	return nil
}

// Close menghentikan timer debounce dan memastikan seluruh data tersimpan ke disk.
func (s *Store) Close() error {
	s.mu.Lock()
	s.closed = true
	if s.flushTimer != nil {
		s.flushTimer.Stop()
		s.flushTimer = nil
	}
	s.mu.Unlock()

	return s.Flush()
}

// Query mengembalikan agregasi kalender & OHLC berdasarkan range (day|week|month|year) dan tanggal (YYYY-MM-DD).
func (s *Store) Query(rangeType, dateStr string) (Report, error) {
	r := strings.ToLower(strings.TrimSpace(rangeType))
	if r == "" {
		r = "day"
	}
	switch r {
	case "day", "week", "month", "year":
	default:
		return Report{}, fmt.Errorf("parameter range tidak valid: %q (gunakan day, week, month, atau year)", rangeType)
	}

	var ref time.Time
	trimmedDate := strings.TrimSpace(dateStr)
	if trimmedDate == "" {
		now := time.Now().In(time.Local)
		ref = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	} else {
		parsed, err := time.ParseInLocation(dateParamLayout, trimmedDate, time.Local)
		if err != nil {
			return Report{}, fmt.Errorf("format date harus YYYY-MM-DD: %w", err)
		}
		ref = parsed
	}

	s.mu.Lock()
	hoursCopy := make(map[string]HourBucket, len(s.hours))
	for k, v := range s.hours {
		hoursCopy[k] = v
	}
	s.mu.Unlock()

	report := Report{
		Range: r,
		Date:  ref.Format(dateParamLayout),
	}

	switch r {
	case "day":
		report.Buckets = buildDayBuckets(hoursCopy, ref)
	case "week":
		report.Buckets = buildWeekBuckets(hoursCopy, ref)
	case "month":
		report.Buckets = buildMonthBuckets(hoursCopy, ref)
	case "year":
		report.Buckets = buildYearBuckets(hoursCopy, ref)
	}

	for _, b := range report.Buckets {
		report.Total += b.Count
	}
	return report, nil
}

func buildDayBuckets(hours map[string]HourBucket, day time.Time) []Bucket {
	buckets := make([]Bucket, 24)
	datePrefix := day.Format(dateParamLayout)
	for h := 0; h < 24; h++ {
		key := fmt.Sprintf("%s %02d", datePrefix, h)
		hb := hours[key]
		// Gunakan total asli jika q1..q4 kosong, atau turunkan langsung dari q1..q4.
		subs := []int{hb.Q1, hb.Q2, hb.Q3, hb.Q4}
		total, open, high, low, closeVal := computeOHLC(subs)
		if total == 0 && hb.Total > 0 {
			total = hb.Total
		}
		buckets[h] = Bucket{
			Label: fmt.Sprintf("%02d", h),
			Count: total,
			Open:  open,
			High:  high,
			Low:   low,
			Close: closeVal,
		}
	}
	return buckets
}

func buildWeekBuckets(hours map[string]HourBucket, endDay time.Time) []Bucket {
	buckets := make([]Bucket, 7)
	startDay := endDay.AddDate(0, 0, -6)
	for i := 0; i < 7; i++ {
		d := startDay.AddDate(0, 0, i)
		hourly := dayHourlyCounts(hours, d)
		total, open, high, low, closeVal := computeOHLC(hourly)
		buckets[i] = Bucket{
			Label: fmt.Sprintf("%02d %s", d.Day(), shortMonthNamesID[int(d.Month())-1]),
			Count: total,
			Open:  open,
			High:  high,
			Low:   low,
			Close: closeVal,
		}
	}
	return buckets
}

func buildMonthBuckets(hours map[string]HourBucket, ref time.Time) []Bucket {
	days := daysInMonth(ref.Year(), ref.Month())
	buckets := make([]Bucket, days)
	for dayNum := 1; dayNum <= days; dayNum++ {
		d := time.Date(ref.Year(), ref.Month(), dayNum, 0, 0, 0, 0, time.Local)
		hourly := dayHourlyCounts(hours, d)
		total, open, high, low, closeVal := computeOHLC(hourly)
		buckets[dayNum-1] = Bucket{
			Label: fmt.Sprintf("%02d", dayNum),
			Count: total,
			Open:  open,
			High:  high,
			Low:   low,
			Close: closeVal,
		}
	}
	return buckets
}

func buildYearBuckets(hours map[string]HourBucket, ref time.Time) []Bucket {
	buckets := make([]Bucket, 12)
	for m := 1; m <= 12; m++ {
		month := time.Month(m)
		days := daysInMonth(ref.Year(), month)
		dailyTotals := make([]int, days)
		for dayNum := 1; dayNum <= days; dayNum++ {
			d := time.Date(ref.Year(), month, dayNum, 0, 0, 0, 0, time.Local)
			dailyTotals[dayNum-1] = dayTotal(hours, d)
		}
		total, open, high, low, closeVal := computeOHLC(dailyTotals)
		buckets[m-1] = Bucket{
			Label: shortMonthNamesID[m-1],
			Count: total,
			Open:  open,
			High:  high,
			Low:   low,
			Close: closeVal,
		}
	}
	return buckets
}

func daysInMonth(year int, month time.Month) int {
	// Hari ke-0 dari bulan berikutnya selalu jatuh pada hari terakhir bulan ini (termasuk kabisat).
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.Local).Day()
}

func dayHourlyCounts(hours map[string]HourBucket, d time.Time) []int {
	datePrefix := d.Format(dateParamLayout)
	out := make([]int, 24)
	for h := 0; h < 24; h++ {
		key := fmt.Sprintf("%s %02d", datePrefix, h)
		out[h] = hours[key].Total
	}
	return out
}

func dayTotal(hours map[string]HourBucket, d time.Time) int {
	datePrefix := d.Format(dateParamLayout)
	sum := 0
	for h := 0; h < 24; h++ {
		key := fmt.Sprintf("%s %02d", datePrefix, h)
		sum += hours[key].Total
	}
	return sum
}

// computeOHLC menurunkan nilai Open, High, Low, Close dari slice sub-interval nyata.
func computeOHLC(subs []int) (total, open, high, low, closeVal int) {
	if len(subs) == 0 {
		return 0, 0, 0, 0, 0
	}
	for _, v := range subs {
		total += v
	}
	if total == 0 {
		return 0, 0, 0, 0, 0
	}

	open = subs[0]
	closeVal = subs[len(subs)-1]
	high = subs[0]
	low = subs[0]
	for _, v := range subs[1:] {
		if v > high {
			high = v
		}
		if v < low {
			low = v
		}
	}
	return total, open, high, low, closeVal
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}

	var payload filePayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return err
	}
	if payload.Hours != nil {
		s.hours = payload.Hours
	}
	return nil
}

func writeJSONAtomic(path string, payload filePayload) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	tmpFile, err := os.CreateTemp(dir, "analytics-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}

	cleanup = false
	return nil
}
