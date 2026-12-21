package main

// Одна копия виджета. При запуске ищем и запущенный процесс, и файлы
// Widget.exe на всех локальных дисках. Текущий файл не удаляем.

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	mbYesNo          = 0x00000004
	mbIconWarning    = 0x00000030
	mbTopmost        = 0x00040000
	mbSetForeground  = 0x00010000
	idYes            = 6
	th32SnapProcess  = 0x00000002
	processTerminate = 0x0001
	processQueryInfo = 0x1000
	driveRemovable   = 2
	driveFixed       = 3
)

type runningCopy struct {
	path string
	pid  uint32
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, _ := filepath.Abs(a)
	bb, _ := filepath.Abs(b)
	return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}

func isWidgetFile(path string) bool {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() < 64 || st.Size() > 32<<20 {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return bytes.Contains(b, []byte("SvetWidgetWnd"))
}

func processPath(pid uint32) string {
	h := call(pOpenProcess, processQueryInfo, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer call(pCloseHandle, h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if call(pQueryImageName, h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))) == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

var (
	enumCopyPID uint32
	enumCopyCB  = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var buf [64]uint16
		call(pGetClassName, hwnd, uintptr(unsafe.Pointer(&buf[0])), 64)
		if syscall.UTF16ToString(buf[:]) != className {
			return 1
		}
		var pid uint32
		call(pGetWindowThreadProcessId, hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != 0 && pid != uint32(call(pGetCurrentProcessId)) {
			enumCopyPID = pid
			return 0
		}
		return 1
	})
)

func findRunningCopies() []runningCopy {
	selfPID := uint32(call(pGetCurrentProcessId))
	seen := map[uint32]bool{}
	var out []runningCopy
	add := func(pid uint32) {
		if pid == 0 || pid == selfPID || seen[pid] {
			return
		}
		seen[pid] = true
		out = append(out, runningCopy{path: processPath(pid), pid: pid})
	}

	enumCopyPID = 0
	call(pEnumWindows, enumCopyCB, 0)
	if enumCopyPID != 0 {
		add(enumCopyPID)
		return out
	}

	snap := call(pCreateToolhelp, th32SnapProcess, 0)
	if snap != 0 && snap != ^uintptr(0) {
		defer call(pCloseHandle, snap)
		var pe processEntry32
		pe.Size = uint32(unsafe.Sizeof(pe))
		ok := call(pProcess32First, snap, uintptr(unsafe.Pointer(&pe)))
		for ok != 0 {
			pid := pe.ProcessID
			name := syscall.UTF16ToString(pe.ExeFile[:])
			if pid != selfPID && strings.EqualFold(name, "Widget.exe") {
				path := processPath(pid)
				if path != "" && isWidgetFile(path) {
					add(pid)
				}
			}
			pe.Size = uint32(unsafe.Sizeof(pe))
			ok = call(pProcess32Next, snap, uintptr(unsafe.Pointer(&pe)))
		}
	}
	return out
}

func skipSearchDir(name string) bool {
	switch strings.ToLower(name) {
	case "windows", "$recycle.bin", "system volume information", "recovery",
		"winsxs", "node_modules", ".git", ".svn", "perflogs":
		return true
	}
	return false
}

func localDrives() []string {
	mask := call(pGetLogicalDrives)
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		t := call(pGetDriveType, wptr(root))
		if t == driveRemovable || t == driveFixed {
			out = append(out, root)
		}
	}
	return out
}

func findDiskCopies(self string) []string {
	var mu sync.Mutex
	seen := map[string]bool{}
	var out []string
	add := func(path string) {
		if path == "" || samePath(path, self) || !isWidgetFile(path) {
			return
		}
		key := strings.ToLower(filepath.Clean(path))
		mu.Lock()
		if !seen[key] {
			seen[key] = true
			out = append(out, path)
		}
		mu.Unlock()
	}

	var wg sync.WaitGroup
	for _, root := range localDrives() {
		wg.Add(1)
		go func(root string) {
			defer wg.Done()
			_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					if d != nil && d.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
				if d.IsDir() {
					if skipSearchDir(d.Name()) {
						return fs.SkipDir
					}
					return nil
				}
				if strings.EqualFold(d.Name(), "Widget.exe") {
					add(path)
				}
				return nil
			})
		}(root)
	}
	wg.Wait()

	if dir := filepath.Dir(self); dir != "" && dir != "." {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".exe") {
				continue
			}
			add(filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func mergeCopies(running []runningCopy, disk []string) []runningCopy {
	out := append([]runningCopy{}, running...)
	for _, path := range disk {
		found := false
		for _, c := range out {
			if samePath(c.path, path) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, runningCopy{path: path})
		}
	}
	return out
}

func hasRunning(copies []runningCopy) bool {
	for _, c := range copies {
		if c.pid != 0 {
			return true
		}
	}
	return false
}

func askStopAndDelete(copies []runningCopy) bool {
	var b strings.Builder
	b.WriteString("Найдены другие копии виджета «Світло»")
	if len(copies) == 0 {
		b.WriteString(".\n\n")
	} else {
		b.WriteString(":\n\n")
		for _, c := range copies {
			if c.path != "" {
				b.WriteString(c.path)
			} else {
				b.WriteString("запущенная копия")
			}
			if c.pid != 0 {
				b.WriteString("  (запущена)")
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("Закрыть запущенные и удалить найденные копии?")
	r := call(pMessageBox, 0, uintptr(unsafe.Pointer(wstr(b.String()))),
		uintptr(unsafe.Pointer(wstr("Світло · Віджет"))),
		mbYesNo|mbIconWarning|mbTopmost|mbSetForeground)
	return r == idYes
}

func stopAndDelete(copies []runningCopy, self string) {
	for _, c := range copies {
		if c.pid == 0 {
			continue
		}
		h := call(pOpenProcess, processTerminate, 0, uintptr(c.pid))
		if h != 0 {
			call(pTerminateProcess, h, 0)
			call(pCloseHandle, h)
		}
	}
	time.Sleep(400 * time.Millisecond)
	for _, c := range copies {
		if samePath(c.path, self) {
			continue
		}
		_ = os.Remove(c.path)
		_ = os.Remove(c.path + ".old")
	}
}

var instMutex uintptr

func takeMutex() bool {
	h, err := callErr(pCreateMutex, 0, 0, wptr("SvetWidget.SingleInstance"))
	if h == 0 {
		return false
	}
	if err == 183 { // ERROR_ALREADY_EXISTS
		call(pCloseHandle, h)
		return false
	}
	instMutex = h
	return true
}

func waitMutex() bool {
	for i := 0; i < 50; i++ {
		time.Sleep(100 * time.Millisecond)
		if takeMutex() {
			return true
		}
	}
	return false
}

// claimInstance — при запуске ищет копии в процессах и на дисках.
// false — эту копию не запускать.
func claimInstance(relaunch bool) bool {
	if relaunch {
		if takeMutex() || waitMutex() {
			return true
		}
		return false
	}

	self := selfExe()
	copies := mergeCopies(findRunningCopies(), findDiskCopies(self))
	held := takeMutex()
	if len(copies) == 0 && held {
		return true
	}
	if len(copies) == 0 && !held {
		time.Sleep(250 * time.Millisecond)
		copies = mergeCopies(findRunningCopies(), findDiskCopies(self))
	}
	if len(copies) > 0 {
		if !askStopAndDelete(copies) {
			if hasRunning(copies) || !held {
				if held && instMutex != 0 {
					call(pCloseHandle, instMutex)
					instMutex = 0
				}
				return false
			}
		} else {
			stopAndDelete(copies, self)
		}
	}
	if held {
		return true
	}
	if waitMutex() {
		return true
	}
	call(pMessageBox, 0, uintptr(unsafe.Pointer(wstr("Запущенная копия виджета не закрылась."))),
		uintptr(unsafe.Pointer(wstr("Світло · Віджет"))), mbIconWarning|mbTopmost|mbSetForeground)
	return false
}
