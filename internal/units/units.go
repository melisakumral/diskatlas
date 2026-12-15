// Package units formats and parses byte sizes and file ages.
package units

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Size multipliers (binary, as file managers on most systems show them).
const (
	KiB int64 = 1 << 10
	MiB int64 = 1 << 20
	GiB int64 = 1 << 30
	TiB int64 = 1 << 40
)

// FormatSize renders n bytes as a short human string such as "4.2 GB".
// Units are powers of 1024 but printed with the familiar KB/MB/GB labels.
func FormatSize(n int64) string {
	if n < 0 {
		return "-" + FormatSize(-n)
	}
	if n < KiB {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	v := float64(n) / float64(KiB)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	switch {
	case v >= 100:
		return fmt.Sprintf("%.0f %s", v, units[i])
	case v >= 10:
		return fmt.Sprintf("%.1f %s", v, units[i])
	}
	return fmt.Sprintf("%.2f %s", v, units[i])
}

// ParseSize reads sizes like "512", "64k", "1.5MB", "2 GiB" or "1g".
// Suffixes are case-insensitive and always binary.
func ParseSize(s string) (int64, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "" {
		return 0, fmt.Errorf("empty size")
	}
	i := len(t)
	for i > 0 && (t[i-1] < '0' || t[i-1] > '9') && t[i-1] != '.' {
		i--
	}
	num, suf := strings.TrimSpace(t[:i]), strings.TrimSpace(t[i:])
	var mult int64
	switch strings.TrimSuffix(strings.TrimSuffix(suf, "ib"), "b") {
	case "":
		mult = 1
	case "k":
		mult = KiB
	case "m":
		mult = MiB
	case "g":
		mult = GiB
	case "t":
		mult = TiB
	default:
		return 0, fmt.Errorf("unknown size unit %q in %q", suf, s)
	}
	v, err := strconv.ParseFloat(num, 64)
	if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, fmt.Errorf("bad size %q", s)
	}
	out := v * float64(mult)
	if out > math.MaxInt64/2 {
		return 0, fmt.Errorf("size %q is too large", s)
	}
	return int64(out), nil
}

// ParseAge reads an age such as "90d", "6w", "2y", "18mo" or a Go duration
// like "36h". A day is 24 hours, a month 30 days and a year 365 days.
func ParseAge(s string) (time.Duration, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "" || t == "0" {
		return 0, nil
	}
	day := 24 * time.Hour
	for _, u := range []struct {
		suf  string
		unit time.Duration
	}{{"mo", 30 * day}, {"d", day}, {"w", 7 * day}, {"y", 365 * day}} {
		if n, ok := strings.CutSuffix(t, u.suf); ok {
			v, err := strconv.ParseFloat(n, 64)
			if err != nil || v < 0 {
				return 0, fmt.Errorf("bad age %q", s)
			}
			return time.Duration(v * float64(u.unit)), nil
		}
	}
	d, err := time.ParseDuration(t)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("bad age %q (want e.g. 90d, 6w, 18mo, 2y)", s)
	}
	return d, nil
}

// FormatAge renders a duration in the coarsest sensible unit: "3 years",
// "5 months", "12 days", "4 hours".
func FormatAge(d time.Duration) string {
	day := 24 * time.Hour
	plural := func(n int64, w string) string {
		if n == 1 {
			return "1 " + w
		}
		return fmt.Sprintf("%d %ss", n, w)
	}
	switch {
	case d >= 365*day:
		return plural(int64(d/(365*day)), "year")
	case d >= 30*day:
		return plural(int64(d/(30*day)), "month")
	case d >= day:
		return plural(int64(d/day), "day")
	case d >= time.Hour:
		return plural(int64(d/time.Hour), "hour")
	}
	return "just now"
}

// Percent returns part/total as a percentage, 0 when total is 0.
func Percent(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(part) * 100 / float64(total)
}
