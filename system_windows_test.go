package main

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// readers says who else can read a file, or nothing when nobody can.
func readers(t *testing.T, file string) string {
	t.Helper()
	if windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil {
		return "" // Wine takes the rules for who may read a file, and then doesn't keep them
	}
	info, err := windows.GetNamedSecurityInfo(file, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range strings.Split(info.String(), "(")[1:] {
		who := strings.TrimSuffix(rule[strings.LastIndex(rule, ";")+1:], ")")
		if strings.HasPrefix(rule, "A;") && who != "SY" && who != "BA" && who != "LA" && who != me.User.Sid.String() {
			return info.String()
		}
	}
	return ""
}
