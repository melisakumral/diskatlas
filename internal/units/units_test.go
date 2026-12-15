package units

import (
	"testing"
	"time"
)

func TestFormatSize(t *testing.T) {
	cases := map[int64]string{
		0:             "0 B",
		512:           "512 B",
		1024:          "1.00 KB",
		1536:          "1.50 KB",
		10 * MiB:      "10.0 MB",
		250 * MiB:     "250 MB",
		3*GiB + GiB/2: "3.50 GB",
		2 * TiB:       "2.00 TB",
		-2048:         "-2.00 KB",
	}
	for n, want := range cases {
		if got := FormatSize(n); got != want {
			t.Errorf("FormatSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"0":      0,
		"512":    512,
		"64k":    64 * KiB,
		"64KB":   64 * KiB,
		"1.5MB":  MiB + MiB/2,
		"2 GiB":  2 * GiB,
		"1g":     GiB,
		" 3t ":   3 * TiB,
		"100b":   100,
		"0.5kib": 512,
	}
	for in, want := range cases {
		got, err := ParseSize(in)
		if err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "MB", "12q", "-3k", "1..2m", "99999999999t"} {
		if _, err := ParseSize(bad); err == nil {
			t.Errorf("ParseSize(%q) accepted", bad)
		}
	}
}

func TestParseAge(t *testing.T) {
	day := 24 * time.Hour
	cases := map[string]time.Duration{
		"":     0,
		"0":    0,
		"90d":  90 * day,
		"6w":   42 * day,
		"18mo": 540 * day,
		"2y":   730 * day,
		"36h":  36 * time.Hour,
		"1.5y": time.Duration(1.5 * float64(365*day)),
	}
	for in, want := range cases {
		got, err := ParseAge(in)
		if err != nil || got != want {
			t.Errorf("ParseAge(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"soon", "-3d", "xd", "-1h"} {
		if _, err := ParseAge(bad); err == nil {
			t.Errorf("ParseAge(%q) accepted", bad)
		}
	}
}

func TestFormatAge(t *testing.T) {
	day := 24 * time.Hour
	cases := map[time.Duration]string{
		time.Minute:   "just now",
		3 * time.Hour: "3 hours",
		day:           "1 day",
		45 * day:      "1 month",
		400 * day:     "1 year",
		1200 * day:    "3 years",
	}
	for d, want := range cases {
		if got := FormatAge(d); got != want {
			t.Errorf("FormatAge(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestPercent(t *testing.T) {
	if Percent(1, 0) != 0 || Percent(1, 4) != 25 {
		t.Error("Percent")
	}
}
