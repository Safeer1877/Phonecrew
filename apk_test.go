package main

import (
	"archive/zip"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// manifest packs an AndroidManifest.xml the way Android's build tools do.
func manifest(utf8 bool, element string, attrs ...string) []byte {
	le := binary.LittleEndian
	texts := append([]string{element}, attrs...)
	var data, offsets []byte
	for _, s := range texts {
		offsets = le.AppendUint32(offsets, uint32(len(data)))
		units := utf16.Encode([]rune(s))
		if utf8 {
			for _, n := range []int{len(units), len(s)} {
				if n > 127 {
					data = append(data, byte(n>>8)|0x80)
				}
				data = append(data, byte(n))
			}
			data = append(append(data, s...), 0)
			continue
		}
		data = le.AppendUint16(data, uint16(len(units)))
		for _, u := range append(units, 0) {
			data = le.AppendUint16(data, u)
		}
	}
	for len(data)%4 != 0 {
		data = append(data, 0)
	}
	piece := func(kind, head int, body []byte) []byte {
		out := le.AppendUint16(nil, uint16(kind))
		out = le.AppendUint16(out, uint16(head))
		return append(le.AppendUint32(out, uint32(8+len(body))), body...)
	}
	flags := 0
	if utf8 {
		flags = textsUTF8
	}
	var pool []byte
	for _, n := range []int{len(texts), 0, flags, 28 + len(offsets), 0} {
		pool = le.AppendUint32(pool, uint32(n))
	}
	pool = piece(chunkTexts, 28, append(append(pool, offsets...), data...))

	tag := make([]byte, 8)              // the line, and no comment
	tag = le.AppendUint32(tag, 1<<32-1) // no namespace
	tag = le.AppendUint32(tag, 0)
	for _, n := range []int{20, 20, len(attrs) / 2, 0, 0, 0} {
		tag = le.AppendUint16(tag, uint16(n))
	}
	for i := 0; i < len(attrs); i += 2 {
		for _, n := range []uint32{1<<32 - 1, uint32(i + 1), uint32(i + 2), 0x03000008, uint32(i + 2)} {
			tag = le.AppendUint32(tag, n)
		}
	}
	return piece(chunkFile, 8, append(pool, piece(chunkElement, 16, tag)...))
}

func TestReadPackage(t *testing.T) {
	long := "com.example." + strings.Repeat("very", 40) + ".long"
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"utf-8":            {manifest(true, "manifest", "versionName", "1.0", "package", "com.example.crew"), "com.example.crew"},
		"utf-16":           {manifest(false, "manifest", "package", "com.example.crew"), "com.example.crew"},
		"long utf-8":       {manifest(true, "manifest", "package", long), long},
		"no package":       {manifest(true, "manifest", "versionName", "1.0"), ""},
		"something else":   {manifest(true, "resources", "package", "com.example.crew"), ""},
		"plain text":       {[]byte(`<manifest package="com.example.crew"/>`), ""},
		"empty":            {nil, ""},
		"cut off":          {manifest(true, "manifest", "package", "com.example.crew")[:60], ""},
		"lies about sizes": {[]byte{3, 0, 8, 0, 16, 0, 0, 0, 1, 0, 255, 255, 255, 255, 255, 255}, ""},
	} {
		if got := manifestPackage(tc.data); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}

	file := filepath.Join(t.TempDir(), "crew.apk")
	f, _ := os.Create(file)
	z := zip.NewWriter(f)
	w, _ := z.Create("AndroidManifest.xml")
	w.Write(manifest(false, "manifest", "package", "com.example.crew"))
	z.Close()
	f.Close()
	if got, err := readPackage(file); got != "com.example.crew" || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
	os.WriteFile(file, []byte("no zip"), 0o600)
	if _, err := readPackage(file); err != errNotAPK {
		t.Errorf("a broken file: %v", err)
	}
}

// Whatever is in a file that somebody chose, Phonecrew must go on running.
func FuzzManifest(f *testing.F) {
	f.Add(manifest(true, "manifest", "package", "com.example.crew"))
	f.Add(manifest(false, "manifest", "package", "com.example.crew"))
	f.Fuzz(func(_ *testing.T, data []byte) { manifestPackage(data) })
}
