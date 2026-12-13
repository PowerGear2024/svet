package main

// Кадры анимации в такт монитору: отдельный поток ждёт DwmFlush (следующий кадр
// рабочего стола — 60, 120 или 144 раз в секунду, как у монитора) и просит окно
// нарисовать кадр. Пока окно рисует, новые просьбы не копятся.

import (
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	dwmapi    = syscall.NewLazyDLL("dwmapi.dll")
	pDwmFlush = dwmapi.NewProc("DwmFlush")

	framePending int32 // кадр запрошен, но ещё не нарисован
	pumpGen      int32 // номер текущего потока кадров; смена номера — остановка старого
)

const WM_FRAME = WM_APP + 3

func startFramePump() {
	if safeMode { // безопасный режим: обычный таймер Windows вместо кадров монитора
		call(pSetTimer, mainHwnd, animTimer, 15, 0)
		return
	}
	gen := atomic.AddInt32(&pumpGen, 1)
	go func() {
		runtime.LockOSThread()
		for atomic.LoadInt32(&pumpGen) == gen {
			if r, _, _ := pDwmFlush.Call(); r != 0 {
				time.Sleep(time.Second / time.Duration(refreshHz())) // DWM недоступен — по часам
			}
			if atomic.CompareAndSwapInt32(&framePending, 0, 1) {
				call(pPostMessage, mainHwnd, WM_FRAME, 0, 0)
			}
		}
	}()
}

func stopFramePump() {
	if safeMode {
		call(pKillTimer, mainHwnd, animTimer)
		return
	}
	atomic.AddInt32(&pumpGen, 1)
}

// onFrame — кадр от монитора. Просьбы о кадре Windows отдаёт раньше мыши и клавиатуры,
// поэтому: если ждёт ввод — сначала он (но не дольше 50 мс без кадра), а новую
// просьбу поток пришлёт только после того, как этот кадр нарисован.
func onFrame() {
	defer atomic.StoreInt32(&framePending, 0)
	if !animOn {
		return
	}
	if st := call(pGetQueueStatus, 0x04FF); st>>16&0x0407 != 0 && time.Since(lastFrame) < 50*time.Millisecond {
		return // QS_INPUT: сначала мышь и клавиатура
	}
	lastFrame = time.Now()
	animTick()
}

var (
	lastFrame       time.Time
	pGetQueueStatus = user32.NewProc("GetQueueStatus")
)

var (
	pGetDC         = user32.NewProc("GetDC")
	pReleaseDC     = user32.NewProc("ReleaseDC")
	pGetDeviceCaps = gdi32.NewProc("GetDeviceCaps")
	hzCache        int
)

// refreshHz — частота монитора (60, 120, 144…).
func refreshHz() int {
	if hzCache == 0 {
		hzCache = 60
		if dc := call(pGetDC, 0); dc != 0 {
			if v := int(call(pGetDeviceCaps, dc, 116)); v >= 30 && v <= 500 { // VREFRESH
				hzCache = v
			}
			call(pReleaseDC, 0, dc)
		}
	}
	return hzCache
}

// marqueeSpeed — скорость бегущей строки в экранных пикселях в секунду: ровно
// 1 пиксель за кадр (или за 2 кадра на 120+ Гц), иначе текст движется рывками.
func marqueeSpeed() float64 {
	hz := refreshHz()
	return float64(hz) / float64((hz+74)/75)
}
