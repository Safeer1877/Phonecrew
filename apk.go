package main

import (
	"archive/zip"
	"encoding/binary"
	"errors"
	"io"
	"unicode/utf16"
)

// An Android app says its id in AndroidManifest.xml, which Android's build tools
// pack into a compact form. Reading that here saves everybody those tools.
//
// The form is a list of chunks. Each begins with its kind, the size of its head
// and its whole size. The first holds all texts, and the others refer to them by
// number. See ResourceTypes.h in Android's source.
const (
	chunkTexts   = 0x0001
	chunkFile    = 0x0003
	chunkElement = 0x0102
	textsUTF8    = 1 << 8
)

var errNotAPK = errors.New("this is not an Android app that can be read. Choose the .apk file itself")

// readPackage returns the id of the app in an .apk file.
func readPackage(file string) (string, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", errNotAPK
	}
	defer z.Close()
	f, err := z.Open("AndroidManifest.xml")
	if err != nil {
		return "", errNotAPK
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil {
		return "", errNotAPK
	}
	if id := manifestPackage(data); id != "" {
		return id, nil
	}
	return "", errNotAPK
}

// manifestPackage finds the attribute "package" of the element "manifest".
func manifestPackage(data []byte) string {
	kind, head, size := chunk(data)
	if kind != chunkFile || size > len(data) {
		return ""
	}
	var texts []byte
	for at := head; at < size; {
		c := data[at:size]
		kind, head, length := chunk(c)
		if length < head || head < 8 || length > len(c) {
			return ""
		}
		c = c[:length]
		switch kind {
		case chunkTexts:
			texts = c
		case chunkElement:
			// After the head: namespace, name, where the attributes start, how
			// long one is, and how many there are. An attribute: namespace, name,
			// its text, and the typed value.
			body := c[head:]
			if len(body) < 20 || textAt(texts, number(body, 4)) != "manifest" {
				return ""
			}
			start, each, count := int(binary.LittleEndian.Uint16(body[8:])), int(binary.LittleEndian.Uint16(body[10:])), int(binary.LittleEndian.Uint16(body[12:]))
			for i := range count {
				from := start + i*each
				if each < 20 || from+each > len(body) {
					return ""
				}
				if a := body[from:]; textAt(texts, number(a, 4)) == "package" {
					return textAt(texts, number(a, 8))
				}
			}
			return ""
		}
		at += length
	}
	return ""
}

func number(b []byte, at int) int { return int(int32(binary.LittleEndian.Uint32(b[at:]))) }

func chunk(b []byte) (kind, head, size int) {
	if len(b) < 8 {
		return 0, 0, 0
	}
	return int(binary.LittleEndian.Uint16(b)), int(binary.LittleEndian.Uint16(b[2:])), number(b, 4)
}

// textAt reads text number n, or returns "".
func textAt(texts []byte, n int) string {
	if len(texts) < 28 || n < 0 || n >= number(texts, 8) {
		return ""
	}
	_, head, _ := chunk(texts)
	if head+4*n+4 > len(texts) {
		return ""
	}
	at := number(texts, 20) + number(texts, head+4*n)
	if at < 0 || at > len(texts) {
		return ""
	}
	b := texts[at:]
	// The length comes first. A longer one has its first bit set and goes on in
	// the next byte, or in the next two.
	if number(texts, 16)&textsUTF8 != 0 {
		short := func() (n int) {
			if len(b) < 2 {
				b = nil
				return 0
			}
			if n = int(b[0]); n&0x80 != 0 {
				n = n&0x7f<<8 | int(b[1])
				b = b[1:]
			}
			b = b[1:]
			return n
		}
		short() // in letters
		if size := short(); size <= len(b) {
			return string(b[:size])
		}
		return ""
	}
	var size int
	if len(b) >= 2 {
		size, b = int(binary.LittleEndian.Uint16(b)), b[2:]
	}
	if size&0x8000 != 0 && len(b) >= 2 {
		size, b = size&0x7fff<<16|int(binary.LittleEndian.Uint16(b)), b[2:]
	}
	if size*2 > len(b) {
		return ""
	}
	letters := make([]uint16, size)
	for i := range letters {
		letters[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(letters))
}
