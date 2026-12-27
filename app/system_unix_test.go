//go:build unix

package main

import (
	"os"
	"testing"
)

// readers says who else can read a file, or nothing when nobody can.
func readers(t *testing.T, file string) string {
	t.Helper()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 == 0 {
		return ""
	}
	return info.Mode().String()
}
