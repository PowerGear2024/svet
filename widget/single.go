package main

// Одна копия виджета: при запуске проверяем только запущенные процессы, а лишние
// файлы Widget.exe на дисках ищем один раз, в фоне.

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	mbYesNo          = 0x00000004
	mbDefNo          = 0x00000100 // MB_DEFBUTTON2
	mbIconWarning    = 0x00000030
	mbTopmost        = 0x00040000
	mbSetForeground  = 0x00010000
	idYes            = 6
	th32SnapProcess  = 0x00000002
	processTerminate = 0x0001
	processQueryInfo = 0x1000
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
		if t == driveFixed { // флешки не трогаем
			out = append(out, root)
		}
	}
	return out
}

func findDiskCopies(self string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(path string) {
		if path == "" || samePath(path, self) || !isWidgetFile(path) {
			return
		}
		key := strings.ToLower(filepath.Clean(path))
		if !seen[key] {
			seen[key] = true
			out = append(out, path)
		}
	}

	for _, root := range localDrives() { // последовательно: фоновый приоритет — у этого потока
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

// inSourceTree — файл лежит в папке с исходниками (сборка разработчика).
func inSourceTree(path string) bool {
	dir := filepath.Dir(path)
	for i := 0; i < 5; i++ {
		for _, m := range []string{".git", "go.mod"} {
			if _, err := os.Stat(filepath.Join(dir, m)); err == nil {
				return true
			}
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return false
}

func ask(text string) bool {
	// по умолчанию выделено «Нет»: случайный Enter ничего не удалит
	return call(pMessageBox, 0, uintptr(unsafe.Pointer(wstr(text))),
		uintptr(unsafe.Pointer(wstr("Світло · Віджет"))),
		mbYesNo|mbDefNo|mbIconWarning|mbTopmost|mbSetForeground) == idYes
}

// searchCopiesOnce ищет лишние Widget.exe на дисках: в фоне, с низким приоритетом
// и один раз для каждого расположения программы. Удаляет только с согласия.
func searchCopiesOnce() {
	defer func() { _ = recover() }()
	self := selfExe()
	if self == "" || cfgCopy().Copies == self {
		return
	}
	time.Sleep(2 * time.Minute)                                // не мешать входу в систему
	runtime.LockOSThread()                                     // поток завершится вместе с горутиной
	call(pSetThreadPriority, call(pGetCurrentThread), 0x10000) // THREAD_MODE_BACKGROUND_BEGIN
	var found []runningCopy
	for _, p := range findDiskCopies(self) {
		if !inSourceTree(p) {
			found = append(found, runningCopy{path: p})
		}
	}
	call(pSetThreadPriority, call(pGetCurrentThread), 0x20000) // THREAD_MODE_BACKGROUND_END
	mu.Lock()
	cfg.Copies = self
	mu.Unlock()
	saveConfig()
	if len(found) == 0 {
		return
	}
	var b strings.Builder
	b.WriteString("Найдены другие копии виджета:\n\n")
	for _, c := range found {
		b.WriteString(c.path + "\n")
	}
	b.WriteString("\nУдалить их? Больше спрашивать не буду.")
	if ask(b.String()) {
		stopAndDelete(found, self)
	}
}

func stopCopy(pid uint32) {
	if h := call(pOpenProcess, processTerminate, 0, uintptr(pid)); pid != 0 && h != 0 {
		call(pTerminateProcess, h, 0)
		call(pCloseHandle, h)
	}
}

func stopAndDelete(copies []runningCopy, self string) {
	for _, c := range copies {
		if !samePath(c.path, self) {
			_ = os.Remove(c.path)
			_ = os.Remove(c.path + ".old")
		}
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

// claimInstance — остаться единственной запущенной копией.
// false — эту копию не запускать. Диски здесь не трогаем: запуск мгновенный.
func claimInstance(relaunch bool) bool {
	if takeMutex() {
		return true
	}
	if relaunch {
		return waitMutex()
	}
	self := selfExe()
	running := findRunningCopies()
	for _, c := range running {
		if samePath(c.path, self) {
			// Та же копия уже на экране (например, сработали оба автозапуска). Но
			// если она как раз закрывается, мьютекс вот-вот освободится — ждём его,
			// а не выходим сразу: иначе при одновременном закрытии не осталось бы
			// ни одной копии (симптом «при рестарте новая копия сразу выходит»).
			return waitMutex()
		}
	}
	if len(running) == 0 {
		return waitMutex() // прежняя копия как раз закрывается
	}
	if !ask("Уже запущена другая копия виджета:\n\n" + running[0].path + "\n\nЗакрыть её и запустить эту? Файл останется на месте.") {
		return false
	}
	for _, c := range running {
		stopCopy(c.pid)
	}
	return waitMutex()
}
