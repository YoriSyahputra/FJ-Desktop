package analytics

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCalendarRangesAndLeapYear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analytics.json")
	st, err := New(path, WithFlushDelay(20*time.Millisecond))
	if err != nil {
		t.Fatalf("gagal membuat analytics store: %v", err)
	}
	defer func() { _ = st.Close() }()

	// Uji Februari tahun kabisat (2024-02 = 29 hari) vs non-kabisat (2026-02 = 28 hari),
	// April (30 hari), Desember (31 hari), day (24 jam), week (7 hari), year (12 bulan).
	cases := []struct {
		rangeType  string
		date       string
		wantLen    int
		firstLabel string
		lastLabel  string
	}{
		{"day", "2026-02-15", 24, "00", "23"},
		{"week", "2026-02-15", 7, "09 Feb", "15 Feb"},
		{"month", "2024-02-10", 29, "01", "29"},
		{"month", "2026-02-10", 28, "01", "28"},
		{"month", "2026-04-01", 30, "01", "30"},
		{"month", "2026-12-20", 31, "01", "31"},
		{"year", "2026-06-01", 12, "Jan", "Des"},
	}

	for _, tc := range cases {
		rep, err := st.Query(tc.rangeType, tc.date)
		if err != nil {
			t.Fatalf("Query(%q, %q) gagal: %v", tc.rangeType, tc.date, err)
		}
		if len(rep.Buckets) != tc.wantLen {
			t.Errorf("Query(%q, %q) len(Buckets) = %d, ingin %d", tc.rangeType, tc.date, len(rep.Buckets), tc.wantLen)
		}
		if rep.Buckets[0].Label != tc.firstLabel {
			t.Errorf("Query(%q, %q) label pertama = %q, ingin %q", tc.rangeType, tc.date, rep.Buckets[0].Label, tc.firstLabel)
		}
		if rep.Buckets[len(rep.Buckets)-1].Label != tc.lastLabel {
			t.Errorf("Query(%q, %q) label terakhir = %q, ingin %q", tc.rangeType, tc.date, rep.Buckets[len(rep.Buckets)-1].Label, tc.lastLabel)
		}
		// Saat aktivitas 0, seluruh OHLC wajib 0.
		for _, b := range rep.Buckets {
			if b.Count != 0 || b.Open != 0 || b.High != 0 || b.Low != 0 || b.Close != 0 {
				t.Fatalf("bucket kosong harus memiliki OHLC=0: %+v", b)
			}
		}
	}

	if _, err := st.Query("invalid", "2026-02-10"); err == nil {
		t.Fatal("range invalid seharusnya mengembalikan error")
	}
	if _, err := st.Query("day", "10-02-2026"); err == nil {
		t.Fatal("format tanggal salah seharusnya mengembalikan error")
	}
}

func TestOHLCAndDebouncedPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analytics.json")
	st, err := New(path, WithFlushDelay(25*time.Millisecond))
	if err != nil {
		t.Fatalf("gagal membuat analytics store: %v", err)
	}

	// Isi sub-interval jam 14 pada 2024-02-29: Q1=2, Q2=5, Q3=1, Q4=3 (Total=11).
	recordN := func(hour, min, n int) {
		ts := time.Date(2024, time.February, 29, hour, min, 10, 0, time.Local)
		for i := 0; i < n; i++ {
			st.Record(ts)
		}
	}
	recordN(14, 5, 2)  // Q1 = 2
	recordN(14, 20, 5) // Q2 = 5
	recordN(14, 35, 1) // Q3 = 1
	recordN(14, 50, 3) // Q4 = 3

	// Tambah data di jam 00 (2) dan jam 23 (4) pada tanggal yang sama untuk menguji OHLC harian pada month/week.
	recordN(0, 10, 2)
	recordN(23, 10, 4)

	// Tunggu debounced flush menulis ke disk.
	deadline := time.Now().Add(time.Second)
	for {
		if _, statErr := os.Stat(path); statErr == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout menunggu debounced flush menulis analytics.json")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close gagal: %v", err)
	}

	// Muat ulang dari disk dan verifikasi seluruh agregasi & OHLC.
	reloaded, err := New(path)
	if err != nil {
		t.Fatalf("gagal reload analytics.json: %v", err)
	}

	dayRep, err := reloaded.Query("day", "2024-02-29")
	if err != nil {
		t.Fatalf("Query day gagal: %v", err)
	}
	b14 := dayRep.Buckets[14]
	if b14.Count != 11 || b14.Open != 2 || b14.High != 5 || b14.Low != 1 || b14.Close != 3 {
		t.Fatalf("OHLC jam 14 tidak sesuai: %+v, ingin Count=11 O=2 H=5 L=1 C=3", b14)
	}

	monthRep, err := reloaded.Query("month", "2024-02-01")
	if err != nil {
		t.Fatalf("Query month gagal: %v", err)
	}
	if len(monthRep.Buckets) != 29 {
		t.Fatalf("len(month 2024-02) = %d, ingin 29", len(monthRep.Buckets))
	}
	b29 := monthRep.Buckets[28] // tanggal 29
	// Jam 00 = 2, jam 14 = 11, jam 23 = 4, jam lain = 0 -> Total=17, O=2, H=11, L=0, C=4
	if b29.Count != 17 || b29.Open != 2 || b29.High != 11 || b29.Low != 0 || b29.Close != 4 {
		t.Fatalf("OHLC tanggal 29 Feb 2024 tidak sesuai: %+v", b29)
	}

	yearRep, err := reloaded.Query("year", "2024-01-01")
	if err != nil {
		t.Fatalf("Query year gagal: %v", err)
	}
	bFeb := yearRep.Buckets[1] // Feb
	// Hari 1..28 = 0, Hari 29 = 17 -> Total=17, O=0, H=17, L=0, C=17
	if bFeb.Label != "Feb" || bFeb.Count != 17 || bFeb.Open != 0 || bFeb.High != 17 || bFeb.Low != 0 || bFeb.Close != 17 {
		t.Fatalf("OHLC bulan Feb 2024 tidak sesuai: %+v", bFeb)
	}
}
