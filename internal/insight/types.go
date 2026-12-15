// Package insight turns a scan into answers: the largest files and
// folders, files nobody has touched in years, how space splits by file
// type and by age.
package insight

import (
	"sort"

	"github.com/melisakumral/diskatlas/internal/scan"
)

// Categories, in the order the dashboard lists them.
const (
	Video     = "video"
	Image     = "image"
	Audio     = "audio"
	Archive   = "archive"
	DiskImage = "disk image"
	Document  = "document"
	Code      = "code"
	Data      = "data"
	Other     = "other"
)

var kinds = map[string]string{}

func init() {
	add := func(kind string, exts ...string) {
		for _, e := range exts {
			kinds[e] = kind
		}
	}
	add(Video, "mp4", "mkv", "mov", "avi", "webm", "m4v", "wmv", "flv", "mpg", "mpeg", "3gp")
	add(Image, "jpg", "jpeg", "png", "gif", "heic", "heif", "webp", "bmp", "tif", "tiff", "raw", "cr2", "nef", "arw", "dng", "psd", "svg", "ico")
	add(Audio, "mp3", "flac", "wav", "aac", "m4a", "ogg", "opus", "wma", "aiff")
	add(Archive, "zip", "tar", "gz", "tgz", "bz2", "xz", "zst", "7z", "rar", "lz4")
	add(DiskImage, "iso", "dmg", "img", "vhd", "vhdx", "vmdk", "qcow2", "msi", "exe", "pkg", "deb", "rpm", "apk", "appimage")
	add(Document, "pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "odt", "ods", "odp", "rtf", "txt", "md", "epub", "csv")
	add(Code, "go", "js", "ts", "tsx", "jsx", "py", "rb", "rs", "c", "h", "cpp", "hpp", "java", "kt", "swift", "cs", "php", "sh", "html", "css", "scss", "vue", "lua", "sql", "yml", "yaml", "toml", "json", "xml", "map", "o", "a", "so", "dll", "class", "jar", "pyc", "wasm")
	add(Data, "db", "sqlite", "sqlite3", "parquet", "bin", "dat", "log", "bak", "pack", "idx", "npy", "h5", "pt", "onnx", "safetensors", "gguf")
}

// Kind returns the category of a lower-case extension.
func Kind(ext string) string {
	if k, ok := kinds[ext]; ok {
		return k
	}
	return Other
}

// CategoryOrder lists every category in display order.
func CategoryOrder() []string {
	return []string{Video, Image, Audio, Archive, DiskImage, Document, Code, Data, Other}
}

// ExtStat is the space taken by one extension.
type ExtStat struct {
	Ext   string `json:"ext"` // "" for files without one
	Kind  string `json:"kind"`
	Bytes int64  `json:"bytes"`
	Files int64  `json:"files"`
}

// KindStat is the space taken by one category.
type KindStat struct {
	Kind  string    `json:"kind"`
	Bytes int64     `json:"bytes"`
	Files int64     `json:"files"`
	Top   []ExtStat `json:"top"` // largest extensions in the category
}

// TypeReport splits space by category and by extension.
type TypeReport struct {
	Kinds      []KindStat `json:"kinds"`      // largest first, empty ones left out
	Extensions []ExtStat  `json:"extensions"` // largest first
}

// Types groups files by extension and category.
func Types(files []scan.File) TypeReport {
	byExt := map[string]*ExtStat{}
	for _, f := range files {
		e := f.Ext()
		s := byExt[e]
		if s == nil {
			s = &ExtStat{Ext: e, Kind: Kind(e)}
			byExt[e] = s
		}
		s.Bytes += f.Size
		s.Files++
	}
	var rep TypeReport
	byKind := map[string]*KindStat{}
	for _, s := range byExt {
		rep.Extensions = append(rep.Extensions, *s)
		k := byKind[s.Kind]
		if k == nil {
			k = &KindStat{Kind: s.Kind}
			byKind[s.Kind] = k
		}
		k.Bytes += s.Bytes
		k.Files += s.Files
		k.Top = append(k.Top, *s)
	}
	sortExts(rep.Extensions)
	for _, name := range CategoryOrder() {
		if k := byKind[name]; k != nil {
			sortExts(k.Top)
			if len(k.Top) > 6 {
				k.Top = k.Top[:6]
			}
			rep.Kinds = append(rep.Kinds, *k)
		}
	}
	sort.SliceStable(rep.Kinds, func(i, j int) bool { return rep.Kinds[i].Bytes > rep.Kinds[j].Bytes })
	return rep
}

func sortExts(s []ExtStat) {
	sort.Slice(s, func(i, j int) bool {
		if s[i].Bytes != s[j].Bytes {
			return s[i].Bytes > s[j].Bytes
		}
		return s[i].Ext < s[j].Ext
	})
}
