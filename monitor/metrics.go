package main

// Сбор системных метрик лёгкими средствами WinAPI:
//  ЦП      — GetSystemTimes (без зависимостей)
//  Память  — GlobalMemoryStatusEx
//  Диск    — PDH \PhysicalDisk(_Total)\% Idle Time
//  Сеть    — PDH \Network Interface(*)\Bytes Received|Sent/sec
//  Частота — PDH \Processor Information(_Total)\% Processor Performance × базовая
//  Процессы/потоки — GetPerformanceInfo
//  Аптайм  — GetTickCount64

import (
	"strings"
	"syscall"
	"unsafe"
)

const histN = 64

type series struct {
	v [histN]float64
	n int
}

func (s *series) push(x float64) {
	if x < 0 {
		x = 0
	}
	s.v[s.n%histN] = x
	s.n++
}

func (s *series) get(i int) float64 {
	idx := s.n - histN + i
	if idx < 0 {
		return 0
	}
	return s.v[((idx%histN)+histN)%histN]
}

func (s *series) last() float64 {
	if s.n == 0 {
		return 0
	}
	return s.v[(s.n-1)%histN]
}

func (s *series) max() float64 {
	m := 0.0
	for i := 0; i < histN; i++ {
		if v := s.get(i); v > m {
			m = v
		}
	}
	return m
}

// Глобальное состояние, перечитывается каждую секунду.
var st struct {
	cpuPct, memPct, diskPct float64
	cpuGhz                  float64
	memUsed, memTot         float64 // ГБ
	netDown, netUp          float64 // байт/с
	procs, threads          uint32
	uptime                  uint64 // секунды

	haveNV              bool
	nvTempOK            bool
	nvLoad, nvTemp      float64
	nvMemU, nvMemT      float64 // ГБ
	haveIGPU            bool
	igpuLoad            float64
	host                string

	cpu, mem, disk, net, gpuN, gpuI series
}

// ---------- ЦП через GetSystemTimes ----------

type fileTime struct{ Low, High uint32 }

func (f fileTime) u64() uint64 { return uint64(f.High)<<32 | uint64(f.Low) }

var prevIdle, prevKernel, prevUser uint64

func sampleCPU() {
	var idle, kernel, user fileTime
	if call(pGetSystemTimes, uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))) == 0 {
		return
	}
	i, k, u := idle.u64(), kernel.u64(), user.u64()
	di := i - prevIdle
	dk := k - prevKernel
	du := u - prevUser
	prevIdle, prevKernel, prevUser = i, k, u
	total := dk + du // kernel уже включает простой
	if total == 0 {
		return
	}
	busy := float64(total-di) / float64(total) * 100
	if busy < 0 {
		busy = 0
	}
	if busy > 100 {
		busy = 100
	}
	st.cpuPct = busy
}

// ---------- память ----------

type memStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func sampleMem() {
	m := memStatusEx{Length: uint32(unsafe.Sizeof(memStatusEx{}))}
	if call(pGlobalMemStatus, uintptr(unsafe.Pointer(&m))) == 0 {
		return
	}
	const gb = 1024 * 1024 * 1024
	st.memTot = float64(m.TotalPhys) / gb
	st.memUsed = float64(m.TotalPhys-m.AvailPhys) / gb
	st.memPct = float64(m.MemoryLoad)
}

// ---------- процессы/потоки ----------

var psapi = syscall.NewLazyDLL("psapi.dll")
var pGetPerfInfo = psapi.NewProc("GetPerformanceInfo")

type perfInfo struct {
	Cb                uint32
	_                 uint32
	CommitTotal       uintptr
	CommitLimit       uintptr
	CommitPeak        uintptr
	PhysicalTotal     uintptr
	PhysicalAvailable uintptr
	SystemCache       uintptr
	KernelTotal       uintptr
	KernelPaged       uintptr
	KernelNonpaged    uintptr
	PageSize          uintptr
	HandleCount       uint32
	ProcessCount      uint32
	ThreadCount       uint32
}

func samplePerf() {
	var pi perfInfo
	pi.Cb = uint32(unsafe.Sizeof(pi))
	if call(pGetPerfInfo, uintptr(unsafe.Pointer(&pi)), uintptr(pi.Cb)) == 0 {
		return
	}
	st.procs = pi.ProcessCount
	st.threads = pi.ThreadCount
}

func sampleUptime() {
	st.uptime = uint64(call(pGetTickCount64)) / 1000
}

// ---------- PDH: диск, сеть, частота ----------

var pdh = syscall.NewLazyDLL("pdh.dll")
var (
	pPdhOpenQuery       = pdh.NewProc("PdhOpenQueryW")
	pPdhAddEnglish      = pdh.NewProc("PdhAddEnglishCounterW")
	pPdhCollect         = pdh.NewProc("PdhCollectQueryData")
	pPdhGetValue        = pdh.NewProc("PdhGetFormattedCounterValue")
	pPdhGetArray        = pdh.NewProc("PdhGetFormattedCounterArrayW")
)

const (
	pdhFmtDouble = 0x00000200
	pdhMoreData  = 0x800007D2
)

type pdhFmtValue struct {
	CStatus uint32
	_       uint32
	Double  float64
}

type pdhItemW struct {
	Name  uintptr
	Value pdhFmtValue
}

type pdhItem struct {
	name string
	val  float64
}

var (
	pdhQuery                    uintptr
	cDiskIdle, cCpuPerf         uintptr
	cNetRecv, cNetSent, cGPU    uintptr
	cpuBaseMHz                  float64
	pdhReady                    bool
)

func addCounter(path string) uintptr {
	var h uintptr
	if call(pPdhAddEnglish, pdhQuery, wptr(path), 0, uintptr(unsafe.Pointer(&h))) != 0 {
		return 0
	}
	return h
}

func pdhInit() {
	if call(pPdhOpenQuery, 0, 0, uintptr(unsafe.Pointer(&pdhQuery))) != 0 {
		return
	}
	cDiskIdle = addCounter(`\PhysicalDisk(_Total)\% Idle Time`)
	cCpuPerf = addCounter(`\Processor Information(_Total)\% Processor Performance`)
	cNetRecv = addCounter(`\Network Interface(*)\Bytes Received/sec`)
	cNetSent = addCounter(`\Network Interface(*)\Bytes Sent/sec`)
	cGPU = addCounter(`\GPU Engine(*)\Utilization Percentage`)
	cpuBaseMHz = readBaseMHz()
	call(pPdhCollect, pdhQuery) // первый сбор — задаёт точку отсчёта
	pdhReady = true
}

func pdhVal(h uintptr) float64 {
	if h == 0 {
		return 0
	}
	var typ uint32
	var val pdhFmtValue
	if call(pPdhGetValue, h, pdhFmtDouble, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&val))) != 0 {
		return 0
	}
	return val.Double
}

func pdhArray(h uintptr) []pdhItem {
	if h == 0 {
		return nil
	}
	var size, count uint32
	if call(pPdhGetArray, h, pdhFmtDouble, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0) != pdhMoreData || size == 0 {
		return nil
	}
	buf := make([]byte, size)
	if call(pPdhGetArray, h, pdhFmtDouble, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0]))) != 0 {
		return nil
	}
	items := unsafe.Slice((*pdhItemW)(unsafe.Pointer(&buf[0])), count)
	out := make([]pdhItem, 0, count)
	for i := 0; i < int(count); i++ {
		out = append(out, pdhItem{utf16PtrToString(items[i].Name), items[i].Value.Double})
	}
	return out
}

func utf16PtrToString(p uintptr) string {
	if p == 0 {
		return ""
	}
	var a []uint16
	for i := 0; ; i++ {
		ch := *(*uint16)(unsafe.Pointer(p + uintptr(i)*2))
		if ch == 0 {
			break
		}
		a = append(a, ch)
	}
	return syscall.UTF16ToString(a)
}

func readBaseMHz() float64 {
	const rrfDword = 0x00000010
	var data uint32
	sz := uint32(4)
	key := `HARDWARE\DESCRIPTION\System\CentralProcessor\0`
	r := call(pRegGetValue, uintptr(HKEY_LOCAL_MACHINE), wptr(key), wptr("~MHz"), rrfDword,
		0, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&sz)))
	if r != 0 {
		return 0
	}
	return float64(data)
}

const HKEY_LOCAL_MACHINE = 0x80000002

// samplePDH собирает диск, сеть, частоту ЦП и нагрузку видеокарт из PDH.
func samplePDH() {
	if !pdhReady {
		return
	}
	call(pPdhCollect, pdhQuery)

	idle := pdhVal(cDiskIdle)
	active := 100 - idle
	if active < 0 {
		active = 0
	}
	if active > 100 {
		active = 100
	}
	st.diskPct = active

	st.netDown = sumNet(pdhArray(cNetRecv))
	st.netUp = sumNet(pdhArray(cNetSent))

	if cpuBaseMHz > 0 {
		perf := pdhVal(cCpuPerf)
		if perf <= 0 {
			perf = 100
		}
		st.cpuGhz = cpuBaseMHz * perf / 100 / 1000
	}

	sampleGPU(pdhArray(cGPU))
}

func sumNet(items []pdhItem) float64 {
	sum := 0.0
	for _, it := range items {
		if strings.Contains(it.name, "Loopback") || strings.Contains(strings.ToLower(it.name), "isatap") {
			continue
		}
		sum += it.val
	}
	return sum
}

func readHost() {
	var buf [32]uint16
	sz := uint32(len(buf))
	if call(pGetComputerName, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz))) != 0 {
		st.host = syscall.UTF16ToString(buf[:sz])
	}
}

// sample — один общий замер (раз в секунду).
func sample() {
	sampleCPU()
	sampleMem()
	samplePerf()
	sampleUptime()
	samplePDH()

	st.cpu.push(st.cpuPct)
	st.mem.push(st.memPct)
	st.disk.push(st.diskPct)
	st.net.push(st.netDown + st.netUp)
	st.gpuN.push(st.nvLoad)
	st.gpuI.push(st.igpuLoad)
}
