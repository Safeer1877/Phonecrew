package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows does these in its own way. The other half is in system_unix.go.

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")
)

// outliving lets a program go on after Phonecrew, without a black window of its
// own. ownGroup keeps a Ctrl-C in the terminal away from it.
func outliving() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW}
}

func ownGroup() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

// lockAt is a place far behind the end of any file here. Windows keeps others
// from reading what is locked, and only the lock itself is wanted.
const lockAt = 1 << 30

func lockFile(f *os.File, alone bool) error {
	how := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if alone {
		how |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	err := windows.LockFileEx(windows.Handle(f.Fd()), how, 0, 1, 0, &windows.Overlapped{Offset: lockAt})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return errLocked
	}
	return err
}

// askToEnd is the same as endNow, because Windows has no way to ask a program
// without a window. Those that can be asked in another way are asked before.
func askToEnd(pid int) error { return endNow(pid) }

// endNow ends a process and those it started: the emulator, for one, is a small
// program that starts the real one.
func endNow(pid int) error {
	parents := map[uint32]uint32{}
	if snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0); err == nil {
		defer windows.CloseHandle(snap)
		e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
		for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
			parents[e.ProcessID] = e.ParentProcessID
		}
	}
	family := []uint32{uint32(pid)}
	for i := 0; i < len(family); i++ {
		for child, parent := range parents {
			if parent == family[i] && !slices.Contains(family, child) && startedAfter(child, parent) {
				family = append(family, child)
			}
		}
	}
	var problem error
	for _, one := range family {
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, one)
		if err != nil {
			if one == uint32(pid) && !errors.Is(err, windows.ERROR_INVALID_PARAMETER) { // that would mean it is gone
				problem = err
			}
			continue
		}
		err = windows.TerminateProcess(h, 1)
		windows.CloseHandle(h)
		if err != nil && one == uint32(pid) && commandLine(pid) != "" {
			problem = err
		}
	}
	return problem
}

// startedAfter guards against reused numbers: a parent may be long gone, and
// its number may belong to somebody else now.
func startedAfter(child, parent uint32) bool {
	c, ok := startTime(child)
	p, ok2 := startTime(parent)
	return ok && ok2 && c >= p
}

func startTime(pid uint32) (int64, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)
	var made, ended, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &made, &ended, &kernel, &user); err != nil {
		return 0, false
	}
	return made.Nanoseconds(), true
}

// interrupt asks a program that Phonecrew started to stop.
func interrupt(p *os.Process) error { return endNow(p.Pid) }

func freeDiskMB(dir string) (int, error) {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(path, &free, nil, nil); err != nil {
		return 0, err
	}
	return int(free >> 20), nil
}

// memoryStatus is Windows' MEMORYSTATUSEX.
type memoryStatus struct {
	size, load                                uint32
	total, free, totalPage, freePage, _, _, _ uint64
}

func askMemory() (memoryStatus, error) {
	m := memoryStatus{size: uint32(unsafe.Sizeof(memoryStatus{}))}
	if ok, _, err := kernel32.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m))); ok == 0 {
		return m, err
	}
	return m, nil
}

func readMemory(context.Context) (Memory, error) {
	m, err := askMemory()
	if err != nil || m.total == 0 {
		return Memory{}, errNoMemory
	}
	// Windows doesn't say how much it has moved to the disk. What was promised to
	// programs beyond the real memory comes closest, and grows in the same way.
	var swap uint64
	if used := m.totalPage - m.freePage; used > m.total {
		swap = used - m.total
	}
	return Memory{FreePercent: int(m.free * 100 / m.total), SwapMB: int(swap >> 20)}, nil
}

func totalMemoryMB() int {
	m, _ := askMemory()
	return int(m.total >> 20)
}

// cpuPercent measures for a while how busy the whole processor is.
func cpuPercent(ctx context.Context, during time.Duration) (int, error) {
	idle, all, err := cpuTimes()
	if err != nil {
		return 0, err
	}
	if err := pause(ctx, during); err != nil {
		return 0, err
	}
	idle2, all2, err := cpuTimes()
	if err != nil || all2 <= all {
		return 0, errNoCPU
	}
	return int(100 - (idle2-idle)*100/(all2-all)), nil
}

func cpuTimes() (idle, all int64, err error) {
	var i, k, u windows.Filetime
	if ok, _, err := kernel32.NewProc("GetSystemTimes").Call(uintptr(unsafe.Pointer(&i)), uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u))); ok == 0 {
		return 0, 0, err
	}
	count := func(t windows.Filetime) int64 { return int64(t.HighDateTime)<<32 | int64(t.LowDateTime) }
	return count(i), count(k) + count(u), nil // the time of the kernel has the idle time in it
}

// commandLine is what a process of this person was started with, each word
// followed by a zero byte. It is empty when there is no such process.
//
// Windows keeps the line in the memory of the process itself: one record leads
// to the next, as described in winternl.h.
func commandLine(pid int) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	if state, err := windows.WaitForSingleObject(h, 0); err != nil || state == windows.WAIT_OBJECT_0 {
		return "" // it has ended, and somebody still holds on to it
	}
	var about windows.PROCESS_BASIC_INFORMATION
	if err := windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&about), uint32(unsafe.Sizeof(about)), nil); err != nil {
		return ""
	}
	read := func(from unsafe.Pointer, to unsafe.Pointer, size uintptr) bool {
		var got uintptr
		return windows.ReadProcessMemory(h, uintptr(from), (*byte)(to), size, &got) == nil && got == size
	}
	var process windows.PEB
	var started windows.RTL_USER_PROCESS_PARAMETERS
	if !read(unsafe.Pointer(about.PebBaseAddress), unsafe.Pointer(&process), unsafe.Sizeof(process)) ||
		!read(unsafe.Pointer(process.ProcessParameters), unsafe.Pointer(&started), unsafe.Sizeof(started)) || started.CommandLine.Length == 0 {
		return ""
	}
	line := make([]uint16, started.CommandLine.Length/2)
	if !read(unsafe.Pointer(started.CommandLine.Buffer), unsafe.Pointer(&line[0]), uintptr(len(line)*2)) {
		return ""
	}
	words, err := windows.DecomposeCommandLine(windows.UTF16ToString(line))
	if err != nil || len(words) == 0 {
		return ""
	}
	return strings.Join(words, "\x00") + "\x00"
}

// keepAwake keeps the computer from falling asleep in the middle of a job. The
// wish belongs to a thread, so one thread is kept for it.
func keepAwake(ctx context.Context) {
	const goOn, system = 0x80000000, 0x00000001
	go func() {
		runtime.LockOSThread()
		set := kernel32.NewProc("SetThreadExecutionState")
		set.Call(goOn | system)
		<-ctx.Done()
		set.Call(goOn)
	}()
}

// useTerminal lets Phonecrew write into the terminal it was started from.
// Windows gives a program without a window of its own no place to write to.
//
// Without a terminal it asks for one that nobody sees. The tools for Android are
// made for terminals, and each of them would open a black window otherwise.
func useTerminal() {
	_, err := os.Stdout.Stat()
	redirected := err == nil // it goes to a file or another program
	const parent = ^uintptr(0)
	if ok, _, _ := kernel32.NewProc("AttachConsole").Call(parent); ok != 0 {
		if out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil && !redirected {
			os.Stdout, os.Stderr = out, out
		}
		if in, err := os.OpenFile("CONIN$", os.O_RDONLY, 0); err == nil {
			if _, err := os.Stdin.Stat(); err != nil {
				os.Stdin = in
			}
		}
		return
	}
	if !redirected {
		return // opened by hand: this program only shows the page and ends
	}
	if ok, _, _ := kernel32.NewProc("AllocConsole").Call(); ok != 0 {
		if window, _, _ := kernel32.NewProc("GetConsoleWindow").Call(); window != 0 {
			user32.NewProc("ShowWindow").Call(window, windows.SW_HIDE)
		}
	}
}

// showLink opens an address in the person's browser.
func showLink(_ context.Context, link string) error {
	open, _ := windows.UTF16PtrFromString("open")
	what, err := windows.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, open, what, nil, nil, windows.SW_SHOWNORMAL)
}

// showProblem says what went wrong in a window, to somebody who sees no terminal.
func showProblem(_ context.Context, problem error) error {
	title, _ := windows.UTF16PtrFromString("Phonecrew did not open")
	text, err := windows.UTF16PtrFromString(problem.Error())
	if err != nil {
		return err
	}
	_, err = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
	return err
}

// openFileName is Windows' OPENFILENAMEW.
type openFileName struct {
	size                  uint32
	owner, instance       windows.Handle
	filter, custom        *uint16
	customSize, index     uint32
	file                  *uint16
	fileSize              uint32
	name                  *uint16
	nameSize              uint32
	folder, title         *uint16
	flags                 uint32
	fileAt, extensionAt   uint16
	extension             *uint16
	data, hook            uintptr
	template              *uint16
	reserved              uintptr
	reservedNumber, flag2 uint32
}

// chooseFile opens Windows' own window for files.
func chooseFile(_ context.Context, platform string) (string, error) {
	if platform != "android" {
		return "", errors.New("iPhone apps run on a Mac only")
	}
	runtime.LockOSThread() // a window belongs to a thread
	defer runtime.UnlockOSThread()
	buf := make([]uint16, 32<<10)
	// Pairs of a name and what fits it, each closed by a zero, and one more zero.
	var filter []uint16
	for _, s := range []string{"Android apps (*.apk)", "*.apk", ""} {
		filter = append(filter, windows.StringToUTF16(s)...)
	}
	title, _ := windows.UTF16PtrFromString("Choose your Android app")
	const mustExist, noFolderChange, explorer = 0x1000, 0x8, 0x80000
	o := openFileName{filter: &filter[0], file: &buf[0], fileSize: uint32(len(buf)), title: title, flags: mustExist | noFolderChange | explorer}
	o.size = uint32(unsafe.Sizeof(o))
	// Without a window to belong to, it would open behind the browser.
	o.owner = windows.Handle(windows.GetForegroundWindow())
	if ok, _, _ := comdlg32.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&o))); ok == 0 {
		return "", nil // Cancel
	}
	return windows.UTF16ToString(buf), nil
}

// copyFolder copies a folder. Windows itself shares what is the same on the
// drives that can do that (ReFS), and copies it on all others (NTFS).
func copyFolder(ctx context.Context, from, to string) error {
	return filepath.WalkDir(from, func(path string, e fs.DirEntry, err error) error {
		if err = errors.Join(err, ctx.Err()); err != nil {
			return err
		}
		inside, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, inside)
		if e.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		a, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		b, err := windows.UTF16PtrFromString(target)
		if err != nil {
			return err
		}
		if ok, _, err := kernel32.NewProc("CopyFileW").Call(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), 0); ok == 0 {
			return &fs.PathError{Op: "copy", Path: path, Err: err}
		}
		return nil
	})
}

// noVirtual explains why virtual machines are not possible here.
func noVirtual() (why string, fixable bool) {
	return "Android needs Windows' support for virtual machines, which is switched off. Phonecrew can switch it on, in Settings: Windows asks for an administrator, and wants to be restarted afterwards. If it still doesn't work then, virtualization is switched off in the computer's own settings (BIOS or UEFI).", true
}

// switchOnVirtual switches on that part of Windows. Windows itself asks the
// person whether it may.
func switchOnVirtual() error {
	as, _ := windows.UTF16PtrFromString("runas")
	program, _ := windows.UTF16PtrFromString("dism.exe")
	args, _ := windows.UTF16PtrFromString("/online /enable-feature /featurename:HypervisorPlatform /all /norestart")
	err := windows.ShellExecute(0, as, program, args, nil, windows.SW_SHOWNORMAL)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return errors.New("Windows was told not to change this")
	}
	return err
}

// movesLate tells whether a file could not be moved or deleted only because
// somebody still has it open, which matters on Windows only.
func movesLate(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}

// portTaken tells whether another program has the port.
func portTaken(err error) bool { return errors.Is(err, windows.WSAEADDRINUSE) }

// onlyMine keeps other people who use this computer away from a file, or from a
// folder and all that will be in it. The modes of files say nothing on Windows.
func onlyMine(path string) error {
	who, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	const all = "(A;OICI;FA;;;%s)"                                    // everything, also inside
	rules := "D:P"                                                    // and nothing from the folder above
	for _, one := range []string{who.User.Sid.String(), "SY", "BA"} { // this person, Windows, and administrators
		rules += strings.Replace(all, "%s", one, 1)
	}
	parsed, err := windows.SecurityDescriptorFromString(rules)
	if err != nil {
		return err
	}
	list, _, err := parsed.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, list, nil)
}

// hideWindows starts a program that must not show itself.
func hideWindows(cmd *exec.Cmd) {
	cmd.SysProcAttr = outliving()
	cmd.SysProcAttr.HideWindow = true
}
