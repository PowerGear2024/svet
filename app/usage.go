package main

// «Использование ПК»: сколько времени за компьютером, в каких программах, играх и на каких сайтах.
// Считает отдельная библиотека svetstat.dll (вшита в программу, при запуске кладётся рядом
// с настройками и загружается). Она раз в секунду смотрит на активное окно и пишет итоги
// по часам в usage\ГГГГ-ММ-ДД.tsv. Здесь — чтение этих файлов и экран с графиками.
//
// Пересобрать библиотеку (Rust, без сторонних пакетов), потом саму программу:
//   cd svetstat && cargo build --release && copy target\release\svetstat.dll ..\svetstat.dll

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

var (
	usageDays = 1       // 1 — сегодня, 7 — неделя
	usageT0   time.Time // открытие экрана или смена периода — для анимации
)

func usageOn() bool {
	mu.Lock()
	defer mu.Unlock()
	return !cfg.UsageOff
}

// ---------- данные ----------

type usageItem struct {
	kind, key, name string // kind: a — программа, g — игра, s — сайт
	secs            int
}

type usageAgg struct {
	screen, games, video int     // секунд: всего за ПК, в играх, видео (сайты и плееры)
	hours                [24]int // по часам (сегодня)
	days                 []int   // по дням (неделя), старые первыми
	dayT                 []time.Time
	apps, sites          []usageItem             // по убыванию
	cats                 [len(usageCats)]int     // секунд по категориям (см. usageCats)
	first, last          int                     // сегодня: первое и последнее действие, минуты (−1 — нет)
	catH                 [len(usageCats)][24]int // сегодня: секунд по часам в каждой категории
	catD                 [len(usageCats)][]int   // неделя: секунд по дням в каждой категории
}

// usageCats — категории из библиотеки (буква в файле) в порядке показа.
var usageCats = [...]struct {
	c    byte
	name string
	col  col
}{
	{'w', "Работа", 0x3DDC97},
	{'g', "Игры", 0xFFB000},
	{'v', "Видео", 0xFF2E63},
	{'c', "Общение", 0x4CC9F0},
	{'b', "Браузер", 0x9B8CFF},
	{'o', "Другое", 0x8A93A6},
}

func catIndex(c byte) int {
	for i, u := range usageCats {
		if u.c == c {
			return i
		}
	}
	return len(usageCats) - 1
}

var videoSites = map[string]bool{"YouTube": true, "TikTok": true, "Netflix": true, "Twitch": true, "MEGOGO": true}
var videoApps = map[string]bool{"vlc.exe": true, "mpc-hc64.exe": true, "mpc-hc.exe": true, "potplayermini64.exe": true, "potplayer.exe": true, "mpv.exe": true, "wmplayer.exe": true, "video.ui.exe": true}

// loadUsage читает дни [сегодня-days+1 … сегодня].
func loadUsage(days int, now time.Time) usageAgg {
	g := usageAgg{first: -1, last: -1}
	apps, sites := map[string]*usageItem{}, map[string]*usageItem{}
	for i := days - 1; i >= 0; i-- {
		d := now.AddDate(0, 0, -i)
		b := readUsageFile(filepath.Join(cfgDir, "usage", dayKey(d)+".tsv"))
		dayTotal := 0
		var cats [len(usageCats)]int
		var catH, siteH [len(usageCats)][24]int
		siteCat := map[int]int{} // сайты — часть времени браузера: переносим в их категорию
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Split(strings.TrimRight(line, "\r"), "\t")
			if len(f) >= 3 && f[0] == "#" && i == 0 { // первое и последнее действие за день
				g.first, _ = strconv.Atoi(f[1])
				g.last, _ = strconv.Atoi(f[2])
				continue
			}
			if len(f) < 4 || (f[0] != "a" && f[0] != "g" && f[0] != "s") {
				continue
			}
			cat := byte(0) // старый формат (версия 1) — без категории, угадываем
			if len(f) >= 5 && f[4] != "" {
				cat = f[4][0]
			}
			var hs [24]int
			sum := 0
			for h, v := range strings.Split(f[3], ",") {
				if h < 24 {
					hs[h], _ = strconv.Atoi(v)
					sum += hs[h]
				}
			}
			m := apps
			if f[0] == "s" {
				m = sites
			} else {
				dayTotal += sum
				if i == 0 {
					for h := range hs {
						g.hours[h] += hs[h]
					}
				}
				if cat == 0 {
					switch {
					case f[0] == "g":
						cat = 'g'
					case videoApps[f[1]]:
						cat = 'v'
					default:
						cat = 'o'
					}
				}
				if f[0] == "g" {
					cat = 'g'
					g.games += sum
				}
				if cat == 'v' {
					g.video += sum
				}
				cats[catIndex(cat)] += sum
				for h := range hs {
					catH[catIndex(cat)][h] += hs[h]
				}
			}
			if f[0] == "s" {
				if cat == 0 {
					cat = 'o'
					if videoSites[f[1]] {
						cat = 'v'
					}
				}
				if cat == 'v' {
					g.video += sum
				}
				siteCat[catIndex(cat)] += sum
				for h := range hs {
					siteH[catIndex(cat)][h] += hs[h]
				}
			}
			it := m[f[1]]
			if it == nil {
				it = &usageItem{kind: f[0], key: f[1], name: f[2]}
				m[f[1]] = it
			}
			if f[0] == "g" {
				it.kind = "g" // хоть раз была игрой (во весь экран) — показываем как игру
			}
			it.secs += sum
		}
		bi := catIndex('b') // время сайтов — из браузера в их категорию
		for ci, v := range siteCat {
			v = min(v, cats[bi])
			cats[bi] -= v
			cats[ci] += v
		}
		for ci := range cats {
			g.cats[ci] += cats[ci]
			g.catD[ci] = append(g.catD[ci], cats[ci])
		}
		if i == 0 { // по часам: то же перенесение сайтов из браузера
			for ci := range siteH {
				for h := 0; h < 24; h++ {
					v := min(siteH[ci][h], catH[bi][h])
					catH[bi][h] -= v
					catH[ci][h] += v
				}
			}
			g.catH = catH
		}
		g.screen += dayTotal
		g.days = append(g.days, dayTotal)
		g.dayT = append(g.dayT, d)
	}
	sorted := func(m map[string]*usageItem) []usageItem {
		var out []usageItem
		for _, it := range m {
			if it.secs >= 5 { // пара секунд — случайный клик, не показываем
				out = append(out, *it)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].secs > out[j].secs })
		return out
	}
	g.apps, g.sites = sorted(apps), sorted(sites)
	return g
}

// usageDur — «5 ч 12 мин», «40 мин», «—».
func usageDur(s int) string {
	if s <= 0 {
		return "—"
	}
	if s < 60 {
		return trf("%d с", s)
	}
	return durText(time.Duration(s/60) * time.Minute)
}

// ---------- экран ----------

const (
	usAppRows  = 5
	usSiteRows = 4
	usRowH     = 30.0
	usCatH     = 84.0  // карточка категорий
	usChartH   = 176.0 // карточка графика с легендой в одну строку
)

func openUsage() {
	usageFlush()
	view, dropOpen, placesOpen = "usage", false, false
	usageT0 = time.Now()
}

var usageCache struct {
	at   time.Time
	days int
	g    usageAgg
}

// usageData — данные экрана; файлы перечитываем не чаще раза в секунду
// (у окна и так секундный таймер — график «по часам» растёт почти в реальном времени).
func usageData() usageAgg {
	now := clock()
	if usageCache.days != usageDays || now.Sub(usageCache.at) >= time.Second || now.Before(usageCache.at) {
		if usageCache.days == usageDays {
			usageFlush()
		}
		usageCache.g, usageCache.at, usageCache.days = loadUsage(usageDays, now), now, usageDays
	}
	return usageCache.g
}

// usageHeight — ровно по содержимому, без пустот.
func usageHeight() float64 {
	g := usageData()
	h := 62 + 74 + 10 + usageChartH(g, popupW-32) + 10.0 // шапка, карточки, график
	if g.screen > 0 {
		h += usCatH + 10
	}
	if na := min(len(g.apps), usAppRows); na > 0 {
		h += 24 + float64(na)*usRowH + 8
	}
	if ns := min(len(g.sites), usSiteRows); ns > 0 {
		h += 24 + float64(ns)*usRowH + 8
	}
	if len(g.apps) == 0 && len(g.sites) == 0 {
		h += 58
	}
	wa := workArea()
	return math.Min(h+10, float64(wa.Bottom-wa.Top)/scale-24)
}

func drawUsageView(c canvas, sk skin, W, H float64) {
	g := usageData()
	P := auroraPal()
	k := animP(usageT0, 700*time.Millisecond)

	// шапка: назад, название, период
	sk.btn(c, 16, 16, 34, 34, hover == "uback", false)
	c.glyph(icBack, 16, 16, 34, 34, 10.5, sk.text)
	addHit(&popHits, c, 16, 16, 34, 34, "uback")
	{
		w, sh := 112.0, 30.0
		ts := 14.0 // название — сколько влезает до переключателя
		for ts > 11.5 && textW(tr("Использование ПК"), ts, fSemibold) > W-16-w-60-8 {
			ts -= 0.5
		}
		c.text(tr("Использование ПК"), 60, 16, W-16-w-60-6, 34, ts, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		sx, sy := W-16-w, 18.0
		c.roundA(sx, sy, w, sh, 15, cBlack, 46)
		for i, n := range []int{1, 7} {
			id := fmt.Sprintf("ud:%d", n)
			ix := sx + 3 + float64(i)*(w-6)/2
			tc := sk.sub
			if usageDays == n {
				sk.btn(c, ix, sy+3, (w-6)/2, sh-6, false, true)
				tc = sk.text
			} else if hover == id {
				tc = sk.text
			}
			l := tr("Сегодня")
			if n == 7 {
				l = trf("%d дн.", 7)
			}
			ls := 11.0
			for ls > 9 && textW(l, ls, fSemibold) > (w-6)/2-8 {
				ls -= 0.5
			}
			c.text(l, ix, sy, (w-6)/2, sh, ls, fSemibold, tc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
			addHit(&popHits, c, ix, sy, (w-6)/2, sh, id)
		}
	}

	// три карточки: за ПК, игры, видео
	cw, chh := (W-32-16)/3, 74.0
	card := func(i int, glow col, title string, secs int) {
		x, y := 16+float64(i)*(cw+8), 62.0
		sk.card(c, x, y, cw, chh, 14)
		c.roundA(x+12, y, 22*k+2, 2, 1, glow, 230)
		c.circle(x+15, y+16, 3, glow)
		c.text(title, x+23, y+8, cw-26, 16, 9, fBold, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		v := usageDur(int(float64(secs) * k))
		vs := 16.0 // число целиком, без бегущей строки: шрифт меньше, если длинное
		for vs > 10.5 && textW(v, vs, fBold) > cw-20 {
			vs -= 0.5
		}
		c.text(v, x+11, y+26, cw-16, 26, vs, fBold, sk.text, DT_SINGLELINE|DT_VCENTER)
		share := ""
		if g.screen > 0 && i > 0 && secs > 0 {
			share = fmt.Sprintf("%d%%", int(math.Round(100*float64(secs)/float64(g.screen))))
		} else if i == 0 && usageDays == 7 {
			nd := 0 // среднее — по дням, когда компьютером пользовались
			for _, v := range g.days {
				if v > 0 {
					nd++
				}
			}
			share = usageDur(g.screen/max(nd, 1)) + tr(" в день")
		} else if i == 0 && g.first >= 0 && g.last >= g.first {
			share = fmt.Sprintf("%02d:%02d – %02d:%02d", g.first/60, g.first%60, g.last/60, g.last%60)
		} else if i == 0 {
			share = tr("за компьютером")
		}
		c.marquee(share, x+11, y+51, cw-18, 15, 9, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)
	}
	card(0, P[0], tr("ЗА ПК"), g.screen)
	card(1, 0xFFB000, tr("ИГРЫ"), g.games)
	card(2, 0xFF2E63, tr("ВИДЕО"), g.video)

	// график: плавные линии с заливкой — всего и по категориям
	y := 62 + chh + 10
	drawUsageChart(c, sk, g, 16, y, W-32, P, k)
	y += usageChartH(g, W-32) + 10

	// категории: одна полоса долями и подписи в две строки
	if g.screen > 0 {
		sk.card(c, 16, y, W-32, usCatH, 14)
		c.text(tr("ПО КАТЕГОРИЯМ"), 28, y+10, W-56, 16, 9.5, fBold, sk.dim, DT_SINGLELINE|DT_VCENTER)
		tot := 0
		for _, v := range g.cats {
			tot += v
		}
		bx, bw := 28.0, W-56
		c.roundA(bx, y+32, bw, 8, 4, cWhite, 18)
		x := bx
		shown := 0
		for ci, v := range g.cats {
			if v <= 0 || tot <= 0 {
				continue
			}
			w := bw * float64(v) / float64(tot) * k
			if w >= 1 {
				c.roundA(x, y+32, math.Max(2, w-2), 8, math.Min(4, w/2), usageCats[ci].col, 235)
			}
			x += w
			if v < 5 || shown >= 6 {
				continue
			}
			lx := 28 + float64(shown%3)*(W-56)/3
			ly := y + 46 + float64(shown/3)*17
			c.circle(lx+3.5, ly+8, 3, usageCats[ci].col)
			pct := fmt.Sprintf(" %d%%", int(math.Round(100*float64(v)/float64(tot))))
			lt, ls := tr(usageCats[ci].name)+pct, 9.5
			for ls > 8 && textW(lt, ls, fRegular) > (W-56)/3-12 {
				ls -= 0.25
			}
			c.text(lt, lx+11, ly, (W-56)/3-10, 16, ls, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
			shown++
		}
		y += usCatH + 10
	}

	// списки: программы и игры, сайты — полоска доли и время
	list := func(title string, items []usageItem, rows int) {
		if len(items) == 0 {
			return
		}
		c.text(title, 22, y, W-44, 16, 9.5, fBold, sk.dim, DT_SINGLELINE|DT_VCENTER)
		y += 24
		top := items[0].secs
		for i, it := range items[:min(len(items), rows)] {
			ry := y + float64(i)*usRowH
			dot := P[1]
			switch {
			case it.kind == "g":
				dot = 0xFFB000
			case it.kind == "s":
				dot = 0xFF2E63
			}
			c.circle(26, ry+9, 3.5, dot)
			name := it.name
			if it.kind == "g" {
				name += " · " + tr("игра")
			}
			t := usageDur(it.secs)
			tw := textW(t, 11, fSemibold)
			c.marquee(name, 36, ry, W-36-tw-30, 18, 11.5, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER)
			c.text(t, W-22-tw-4, ry, tw+4, 18, 11, fSemibold, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
			fw := (W - 58) * float64(it.secs) / float64(top) * k
			c.roundA(36, ry+20, W-58, 3, 1.5, cWhite, 22)
			c.gradRound(36, ry+20, math.Max(3, fw), 3, 1.5, 36, 0, 36+fw, 0, gstop{0, dot, 120}, gstop{1, dot, 255})
		}
		y += float64(min(len(items), rows))*usRowH + 8
	}
	list(tr("ПРОГРАММЫ И ИГРЫ"), g.apps, usAppRows)
	list(tr("САЙТЫ"), g.sites, usSiteRows)
	if len(g.apps) == 0 && len(g.sites) == 0 {
		t := tr("Пока пусто. Время считается, пока вы работаете за компьютером: программы, игры и сайты в браузере.")
		if !usageOn() {
			t = tr("Подсчёт выключен в настройках.")
		} else if usageErr != "" {
			t = tr("Не удалось загрузить svetstat.dll: ") + usageErr
		}
		c.text(t, 22, y, W-44, 52, 11, fRegular, sk.sub, DT_WORDBREAK|DT_END_ELLIPSIS)
	}
}

// usSeries — одна линия графика.
type usSeries struct {
	name string
	col  col
	v    []int
	sum  int
}

// usageSeries — линии графика: «Всего» и категории, где набралась хотя бы минута.
func usageSeries(g usageAgg) []usSeries {
	total := g.days
	if usageDays == 1 {
		total = g.hours[:]
	}
	ser := []usSeries{{name: tr("Всего"), col: 0xE9EEF6, v: total}}
	for ci, u := range usageCats {
		v := g.catD[ci]
		if usageDays == 1 {
			v = g.catH[ci][:]
		}
		s := 0
		for _, a := range v {
			s += a
		}
		if s >= 60 && len(v) == len(total) {
			ser = append(ser, usSeries{name: tr(u.name), col: u.col, v: v, sum: s})
		}
	}
	return ser
}

// usageChartH — высота карточки графика: легенда в одну или две строки, без пустот.
func usageChartH(g usageAgg, w float64) float64 {
	lx, rows := 0.0, 1
	for _, s := range usageSeries(g) {
		tw := textW(s.name, 9.5, fRegular)
		if lx > 0 && lx+12+tw > w-20 {
			lx, rows = 0, rows+1
		}
		lx += 12 + tw + 14
	}
	return usChartH + float64(min(rows, 2)-1)*17
}

// drawUsageChart — карточка с линейным графиком: «Всего» и категории, плавные кривые,
// полупрозрачная заливка под каждой, пунктирная сетка, подписи времени и легенда.
func drawUsageChart(c canvas, sk skin, g usageAgg, x, y, w float64, P [3]col, k float64) {
	ch := usageChartH(g, w)
	sk.card(c, x, y, w, ch, 14)
	today := usageDays == 1
	var total []int
	var labs []string
	last := 0 // последняя точка с данными (сегодня — текущий час)
	if today {
		total = g.hours[:]
		for h := 0; h < 24; h++ {
			l := ""
			if h%3 == 0 {
				l = fmt.Sprintf("%02d", h)
			}
			labs = append(labs, l)
		}
		last = clock().Hour()
		c.text(tr("ПО ЧАСАМ"), x+12, y+10, 160, 16, 9.5, fBold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	} else {
		total = g.days
		for _, t := range g.dayT {
			labs = append(labs, weekDay(t.Weekday()))
		}
		last = len(total) - 1
		c.text(tr("ПО ДНЯМ"), x+12, y+10, 160, 16, 9.5, fBold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	}
	n := len(total)
	if n < 2 {
		return
	}
	ser := usageSeries(g)
	// пик — справа вверху
	peak, peakI := 0, -1
	for i, v := range total {
		if v > peak {
			peak, peakI = v, i
		}
	}
	if peakI >= 0 {
		pl := labs[peakI]
		if today {
			pl = fmt.Sprintf("%02d:00", peakI)
		}
		c.text(tr("пик ")+pl+" · "+usageDur(peak), x+w-12-170, y+10, 170, 16, 9.5, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
	}
	maxV := 3600
	if !today {
		maxV = 4 * 3600
	}
	maxV = max(maxV, peak*11/10)

	gx, gw := x+12, w-24
	gy, gh := y+34, 96.0
	yb := gy + gh
	// пунктирная сетка: четверти
	for q := 0; q <= 3; q++ {
		ly := gy + gh*float64(q)/4
		for dx := 0.0; dx < gw; dx += 6 {
			c.roundA(gx+dx, ly, 2.5, 1, 0, cWhite, 22)
		}
	}
	xAt := func(i int) float64 { return gx + gw*float64(i)/float64(n-1) }
	yAt := func(v float64) float64 { return yb - gh*math.Min(1, v/float64(maxV)) }

	// появление: график «прорисовывается» слева направо
	done := c.clipIn(gx-4, gy-6, (gw+8)*k, gh+8)
	for si, s := range ser {
		m := min(last, n-1)
		raw := make([]float64, m+1)
		for i := 0; i <= m; i++ {
			raw[i] = float64(s.v[i])
		}
		pts := smoothCurve(raw, xAt, yAt)
		if len(pts) < 2 {
			continue
		}
		top := 44
		if si > 0 {
			top = 72
		}
		poly := append([]pointF{}, pts...)
		poly = append(poly, pointF{pts[len(pts)-1].X, float32(px(yb))}, pointF{pts[0].X, float32(px(yb))})
		b := c.lineBrush(0, gy, 0, yb, []gstop{{0, s.col, uint8(top)}, {1, s.col, 4}})
		call(pGdipFillPolygon, c.g, b, uintptr(unsafe.Pointer(&poly[0])), uintptr(len(poly)), 0)
		call(pGdipDeleteBrush, b)
		lw := 1.6
		if si == 0 {
			lw = 2
		}
		c.polyline(pts, lw, s.col, 240)
		// текущая точка — с ореолом
		lp := pts[len(pts)-1]
		cx, cy := float64(lp.X)/scale, float64(lp.Y)/scale
		if si == 0 {
			c.blob(cx, cy, 10, 10, s.col, 110)
		}
		c.circle(cx, cy, 2.4, s.col)
	}
	done()
	c.roundA(gx, yb, gw, 1, 0, cWhite, 34)
	nowI := last
	for i, l := range labs {
		if l == "" {
			continue
		}
		lc := sk.dim
		if i == nowI {
			lc = sk.text
		}
		lx := xAt(i)
		al := uintptr(DT_CENTER)
		bx := lx - 20
		if i == 0 {
			al, bx = 0, lx
		} else if i == n-1 {
			al, bx = DT_RIGHT, lx-40
		}
		c.text(l, bx, yb+3, 40, 15, 9.5, fSemibold, lc, DT_SINGLELINE|DT_VCENTER|al)
	}
	// легенда — в одну или две строки
	lx, ly := x+12, yb+21
	for _, s := range ser {
		t := s.name
		tw := textW(t, 9.5, fRegular)
		if lx+12+tw > x+w-8 {
			lx, ly = x+12, ly+17
			if ly > y+ch-14 {
				break
			}
		}
		c.roundA(lx, ly+4, 8, 8, 2, s.col, 255)
		c.text(t, lx+12, ly, tw+4, 16, 9.5, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)
		lx += 12 + tw + 14
	}
}

// smoothCurve — плавная кривая через точки (монотонный сплайн: без «провалов» ниже нуля
// и выбросов выше пиков), уже в пикселях окна.
func smoothCurve(v []float64, xAt func(int) float64, yAt func(float64) float64) []pointF {
	n := len(v)
	if n == 1 {
		return []pointF{{float32(px(xAt(0))), float32(px(yAt(v[0])))}}
	}
	d := make([]float64, n-1)
	for i := range d {
		d[i] = v[i+1] - v[i]
	}
	m := make([]float64, n)
	m[0], m[n-1] = d[0], d[n-2]
	for i := 1; i < n-1; i++ {
		if d[i-1]*d[i] <= 0 {
			m[i] = 0
		} else {
			m[i] = 2 / (1/d[i-1] + 1/d[i]) // гармоническое среднее — без перелёта
		}
	}
	var out []pointF
	const steps = 8
	for i := 0; i < n-1; i++ {
		for s := 0; s < steps; s++ {
			t := float64(s) / steps
			h00, h10 := 2*t*t*t-3*t*t+1, t*t*t-2*t*t+t
			h01, h11 := -2*t*t*t+3*t*t, t*t*t-t*t
			val := h00*v[i] + h10*m[i] + h01*v[i+1] + h11*m[i+1]
			xx := xAt(i) + (xAt(i+1)-xAt(i))*t
			out = append(out, pointF{float32(px(xx)), float32(px(yAt(math.Max(0, val))))})
		}
	}
	out = append(out, pointF{float32(px(xAt(n - 1))), float32(px(yAt(v[n-1])))})
	return out
}
