package main

// Видеокарты:
//  • DXGI перечисляет адаптеры — узнаём, какие есть (дискретная/встроенная),
//    их имена и LUID (чтобы сопоставить со счётчиками PDH).
//  • NVML (nvml.dll, ставится с драйвером NVIDIA) даёт точную загрузку,
//    температуру и память дискретной NVIDIA.
//  • PDH \GPU Engine(*) даёт загрузку по LUID (для встроенной и как запас).

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

// ---------- DXGI ----------

var dxgi = syscall.NewLazyDLL("dxgi.dll")
var pCreateDXGIFactory1 = dxgi.NewProc("CreateDXGIFactory1")

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type dxgiAdapterDesc1 struct {
	Description           [128]uint16
	VendorId              uint32
	DeviceId              uint32
	SubSysId              uint32
	Revision              uint32
	DedicatedVideoMemory  uintptr
	DedicatedSystemMemory uintptr
	SharedSystemMemory    uintptr
	AdapterLuid           struct {
		LowPart  uint32
		HighPart int32
	}
	Flags uint32
}

func comCall(obj uintptr, idx int, a ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, a...)...)
	return r
}

var (
	gDiscretePresent bool
	gIGPUPresent     bool
	gDiscreteLuid    string
	gIGPULuid        string
	gDiscreteName    string
	gIGPUName        string
)

func enumAdapters() {
	if pCreateDXGIFactory1.Find() != nil {
		return
	}
	iid := guid{0x770aae78, 0xf26f, 0x4dba, [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	var factory uintptr
	if call(pCreateDXGIFactory1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory))) != 0 || factory == 0 {
		return
	}
	defer comCall(factory, 2) // Release
	for i := 0; ; i++ {
		var ad uintptr
		if comCall(factory, 12, uintptr(i), uintptr(unsafe.Pointer(&ad))) != 0 || ad == 0 { // EnumAdapters1
			break
		}
		var d dxgiAdapterDesc1
		comCall(ad, 10, uintptr(unsafe.Pointer(&d))) // GetDesc1
		comCall(ad, 2)                                // Release
		name := syscall.UTF16ToString(d.Description[:])
		luid := fmt.Sprintf("luid_0x%08x_0x%08x", uint32(d.AdapterLuid.HighPart), d.AdapterLuid.LowPart)
		switch d.VendorId {
		case 0x10DE, 0x1002: // NVIDIA, AMD — дискретная
			if !gDiscretePresent {
				gDiscretePresent, gDiscreteLuid, gDiscreteName = true, luid, name
			}
		case 0x8086: // Intel — встроенная
			if !gIGPUPresent {
				gIGPUPresent, gIGPULuid, gIGPUName = true, luid, name
			}
		}
	}
}

// ---------- NVML (NVIDIA) ----------

var nvml = syscall.NewLazyDLL("nvml.dll")
var (
	pNvmlInit    = nvml.NewProc("nvmlInit_v2")
	pNvmlHandle  = nvml.NewProc("nvmlDeviceGetHandleByIndex_v2")
	pNvmlUtil    = nvml.NewProc("nvmlDeviceGetUtilizationRates")
	pNvmlTemp    = nvml.NewProc("nvmlDeviceGetTemperature")
	pNvmlMem     = nvml.NewProc("nvmlDeviceGetMemoryInfo")
)

var (
	nvmlOK  bool
	nvmlDev uintptr
)

type nvmlUtilization struct{ Gpu, Memory uint32 }
type nvmlMemory struct{ Total, Free, Used uint64 }

func nvmlStart() {
	for _, p := range []*syscall.LazyProc{pNvmlInit, pNvmlHandle, pNvmlUtil, pNvmlTemp, pNvmlMem} {
		if p.Find() != nil {
			return
		}
	}
	if call(pNvmlInit) != 0 {
		return
	}
	if call(pNvmlHandle, 0, uintptr(unsafe.Pointer(&nvmlDev))) != 0 {
		return
	}
	nvmlOK = true
}

func nvmlRead() (load, temp, memU, memT float64, ok bool) {
	if !nvmlOK {
		return
	}
	var u nvmlUtilization
	if call(pNvmlUtil, nvmlDev, uintptr(unsafe.Pointer(&u))) == 0 {
		load = float64(u.Gpu)
		ok = true
	}
	var t uint32
	if call(pNvmlTemp, nvmlDev, 0, uintptr(unsafe.Pointer(&t))) == 0 {
		temp = float64(t)
	}
	var m nvmlMemory
	if call(pNvmlMem, nvmlDev, uintptr(unsafe.Pointer(&m))) == 0 {
		const gb = 1024 * 1024 * 1024
		memU = float64(m.Used) / gb
		memT = float64(m.Total) / gb
	}
	return
}

// ---------- сбор ----------

func gpuInit() {
	enumAdapters()
	nvmlStart()
	st.haveNV = gDiscretePresent
	st.haveIGPU = gIGPUPresent
}

func indexLuid(s string) string {
	i := strings.Index(s, "luid_")
	if i < 0 {
		return ""
	}
	rest := s[i:]
	if j := strings.Index(rest, "_phys"); j >= 0 {
		return strings.ToLower(rest[:j])
	}
	return strings.ToLower(rest)
}

func engType(s string) string {
	if i := strings.Index(s, "engtype_"); i >= 0 {
		return s[i+8:]
	}
	return ""
}

// groupGPU: загрузка по каждому LUID = максимум среди типов движков (сумма по
// экземплярам каждого типа), как в Диспетчере задач.
func groupGPU(items []pdhItem) map[string]float64 {
	sums := map[string]map[string]float64{}
	for _, it := range items {
		if it.val <= 0 {
			continue
		}
		li := indexLuid(it.name)
		if li == "" {
			continue
		}
		m := sums[li]
		if m == nil {
			m = map[string]float64{}
			sums[li] = m
		}
		m[engType(it.name)] += it.val
	}
	out := map[string]float64{}
	for li, m := range sums {
		mx := 0.0
		for _, v := range m {
			if v > mx {
				mx = v
			}
		}
		if mx > 100 {
			mx = 100
		}
		out[li] = mx
	}
	return out
}

func sampleGPU(items []pdhItem) {
	byLuid := groupGPU(items)

	if gDiscretePresent {
		if load, temp, memU, memT, ok := nvmlRead(); ok {
			st.nvLoad, st.nvTemp, st.nvMemU, st.nvMemT = load, temp, memU, memT
			st.nvTempOK = temp > 0
		} else {
			st.nvLoad = byLuid[gDiscreteLuid]
			st.nvTempOK = false
		}
	}
	if gIGPUPresent {
		st.igpuLoad = byLuid[gIGPULuid]
	}
}
