package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func grid() *Grid {
	return &Grid{
		Title:   "Largest files",
		Columns: []Column{{Name: "Size", Right: true}, {Name: "Path"}},
		Rows: [][]string{
			{"4.00 GB", "videos/trip.mp4"},
			{"12 B", "a|b.txt"},
		},
		Notes: []string{"2 files"},
	}
}

func TestParseFormat(t *testing.T) {
	cases := map[string]Format{"": Table, "table": Table, "TXT": Table, "json": JSON, "md": Markdown, "markdown": Markdown}
	for in, want := range cases {
		got, err := ParseFormat(in)
		if err != nil || got != want {
			t.Errorf("ParseFormat(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseFormat("xml"); err == nil {
		t.Error("xml accepted")
	}
}

func TestText(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, Table, grid(), nil); err != nil {
		t.Fatal(err)
	}
	want := "Largest files\n\n" +
		"   SIZE  PATH\n" +
		"4.00 GB  videos/trip.mp4\n" +
		"   12 B  a|b.txt\n" +
		"\n2 files\n"
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
	b.Reset()
	empty := &Grid{Columns: []Column{{Name: "x"}}}
	_ = Write(&b, Table, empty, nil)
	if !strings.Contains(b.String(), "(nothing found)") {
		t.Errorf("empty: %q", b.String())
	}
}

func TestMarkdown(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, Markdown, grid(), nil); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, want := range []string{"## Largest files", "| Size | Path |", "| ---: | --- |", `a\|b.txt`, "2 files"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
}

func TestJSONUsesValue(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, JSON, grid(), map[string]int64{"size": 4294967296}); err != nil {
		t.Fatal(err)
	}
	var v map[string]int64
	if err := json.Unmarshal(b.Bytes(), &v); err != nil || v["size"] != 4294967296 {
		t.Errorf("json: %s %v", b.String(), err)
	}
}

func TestBar(t *testing.T) {
	cases := map[float64]string{0: "", 1: "████", 0.5: "██", 0.125: "▌", 2: "████", -1: ""}
	for f, want := range cases {
		if got := Bar(f, 4); got != want {
			t.Errorf("Bar(%v) = %q, want %q", f, got, want)
		}
	}
}
