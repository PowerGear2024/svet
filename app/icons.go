package main

import (
	"embed"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"
)

// Значки Lucide (ISC), вшиты в exe: https://github.com/lucide-icons/lucide
// Рисуются как исходная геометрия 24×24 со скруглением штриха и сглаживанием GDI+.
// Сеть при запуске не нужна.

//go:embed icons/*.svg
var iconFS embed.FS

// iconID — имя файла Lucide без .svg.
type iconID string

const (
	icZap         iconID = "zap"
	icZapOff      iconID = "zap-off"
	icPower       iconID = "power"
	icSettings    iconID = "settings"
	icRefresh     iconID = "refresh-cw"
	icMin         iconID = "minimize-2"
	icMax         iconID = "maximize-2"
	icClose       iconID = "x"
	icSiren       iconID = "siren"
	icBell        iconID = "bell-ring"
	icShieldAlert iconID = "shield-alert"
	icShieldCheck iconID = "shield-check"
	icShield      iconID = "shield"
	icCamera      iconID = "camera"
	icCameraOff   iconID = "camera-off"
	icMic         iconID = "mic"
	icMicOff      iconID = "mic-off"
	icWifi        iconID = "wifi"
	icRouter      iconID = "router"
	icDownload    iconID = "download"
	icSparkles    iconID = "sparkles"
	icChevron     iconID = "chevron-down"
	icBack        iconID = "chevron-left"
	icPin         iconID = "pin"
	icPinned      iconID = "pin"
	icBattery     iconID = "battery-warning"
	icWarning     iconID = "triangle-alert"
	icCheck       iconID = "check"
	icCalendar    iconID = "calendar"
	icSearch      iconID = "search"
	icChartBar    iconID = "chart-column"
	icChartRing   iconID = "radius"
)

// Старые имена, которые ещё встречаются в вызовах.
const (
	icPowerOff = icZapOff
)

type iconOp struct {
	op byte      // M L C Z O
	n  []float64 // L: x,y  C: c1x,c1y,c2x,c2y,x,y  O: cx,cy,r
}

type iconShape struct {
	ops []iconOp
}

var iconCache map[string]*iconShape

func iconShapeOf(name string) *iconShape {
	if iconCache == nil {
		iconCache = map[string]*iconShape{}
		ents, _ := iconFS.ReadDir("icons")
		for _, e := range ents {
			b, err := iconFS.ReadFile("icons/" + e.Name())
			if err != nil {
				continue
			}
			id := strings.TrimSuffix(e.Name(), ".svg")
			iconCache[id] = parseIconSVG(string(b))
		}
	}
	return iconCache[name]
}

func parseIconSVG(s string) *iconShape {
	sh := &iconShape{}
	for _, tag := range svgTags(s) {
		switch tag.name {
		case "path":
			sh.ops = append(sh.ops, parseSVGPath(tag.attr["d"])...)
		case "circle":
			sh.ops = append(sh.ops, iconOp{op: 'O', n: []float64{svgNum(tag.attr["cx"]), svgNum(tag.attr["cy"]), svgNum(tag.attr["r"])}})
		case "line":
			sh.ops = append(sh.ops, iconOp{op: 'M', n: []float64{svgNum(tag.attr["x1"]), svgNum(tag.attr["y1"])}})
			sh.ops = append(sh.ops, iconOp{op: 'L', n: []float64{svgNum(tag.attr["x2"]), svgNum(tag.attr["y2"])}})
		case "polyline":
			pts := svgPoints(tag.attr["points"])
			if len(pts) >= 2 {
				sh.ops = append(sh.ops, iconOp{op: 'M', n: []float64{pts[0], pts[1]}})
				for i := 2; i+1 < len(pts); i += 2 {
					sh.ops = append(sh.ops, iconOp{op: 'L', n: []float64{pts[i], pts[i+1]}})
				}
			}
		case "rect":
			sh.ops = append(sh.ops, roundRectOps(svgNum(tag.attr["x"]), svgNum(tag.attr["y"]), svgNum(tag.attr["width"]), svgNum(tag.attr["height"]), svgNum(tag.attr["rx"]), svgNum(tag.attr["ry"]))...)
		}
	}
	return sh
}

type svgTag struct {
	name string
	attr map[string]string
}

func svgTags(s string) []svgTag {
	var out []svgTag
	for i := 0; i < len(s); {
		j := strings.IndexByte(s[i:], '<')
		if j < 0 {
			break
		}
		i += j + 1
		if i >= len(s) || s[i] == '/' || s[i] == '!' || s[i] == '?' {
			continue
		}
		k := i
		for k < len(s) && s[k] != ' ' && s[k] != '>' && s[k] != '/' && s[k] != '\n' {
			k++
		}
		name := s[i:k]
		end := strings.IndexByte(s[k:], '>')
		if end < 0 {
			break
		}
		body := s[k : k+end]
		i = k + end + 1
		out = append(out, svgTag{name: name, attr: svgAttrs(body)})
	}
	return out
}

func svgAttrs(s string) map[string]string {
	m := map[string]string{}
	for i := 0; i < len(s); {
		for i < len(s) && (s[i] == ' ' || s[i] == '\n' || s[i] == '\t' || s[i] == '\r' || s[i] == '/') {
			i++
		}
		if i >= len(s) {
			break
		}
		k := i
		for k < len(s) && s[k] != '=' && s[k] != ' ' {
			k++
		}
		key := s[i:k]
		for k < len(s) && s[k] != '"' && s[k] != '\'' {
			k++
		}
		if k >= len(s) {
			break
		}
		q := s[k]
		k++
		v := k
		for v < len(s) && s[v] != q {
			v++
		}
		m[key] = s[k:v]
		i = v + 1
	}
	return m
}

func svgNum(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

func svgPoints(s string) []float64 {
	var out []float64
	i := 0
	for {
		v, n, ok := scanNum(s, i)
		if !ok {
			return out
		}
		out = append(out, v)
		i = n
	}
}

func roundRectOps(x, y, w, h, rx, ry float64) []iconOp {
	if ry == 0 {
		ry = rx
	}
	if rx == 0 {
		rx = ry
	}
	if rx > w/2 {
		rx = w / 2
	}
	if ry > h/2 {
		ry = h / 2
	}
	if rx <= 0 || ry <= 0 {
		return parseSVGPath("M " + fstr(x) + " " + fstr(y) + " H " + fstr(x+w) + " V " + fstr(y+h) + " H " + fstr(x) + " Z")
	}
	// Скруглённый прямоугольник теми же дугами, что в SVG.
	d := "M " + fstr(x+rx) + " " + fstr(y) +
		" H " + fstr(x+w-rx) +
		" A " + fstr(rx) + " " + fstr(ry) + " 0 0 1 " + fstr(x+w) + " " + fstr(y+ry) +
		" V " + fstr(y+h-ry) +
		" A " + fstr(rx) + " " + fstr(ry) + " 0 0 1 " + fstr(x+w-rx) + " " + fstr(y+h) +
		" H " + fstr(x+rx) +
		" A " + fstr(rx) + " " + fstr(ry) + " 0 0 1 " + fstr(x) + " " + fstr(y+h-ry) +
		" V " + fstr(y+ry) +
		" A " + fstr(rx) + " " + fstr(ry) + " 0 0 1 " + fstr(x+rx) + " " + fstr(y) + " Z"
	return parseSVGPath(d)
}

func fstr(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func parseSVGPath(d string) []iconOp {
	var ops []iconOp
	i := 0
	cmd := byte(0)
	cx, cy := 0.0, 0.0
	sx, sy := 0.0, 0.0
	next := func() (float64, bool) {
		v, n, ok := scanNum(d, i)
		if !ok {
			return 0, false
		}
		i = n
		return v, true
	}
	for i < len(d) {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t' || d[i] == '\r') {
			i++
		}
		if i >= len(d) {
			break
		}
		if (d[i] >= 'A' && d[i] <= 'Z') || (d[i] >= 'a' && d[i] <= 'z') {
			cmd = d[i]
			i++
		}
		if cmd == 0 {
			break
		}
		rel := cmd >= 'a'
		switch cmd {
		case 'M', 'm':
			x, ok1 := next()
			y, ok2 := next()
			if !ok1 || !ok2 {
				return ops
			}
			if rel && len(ops) > 0 {
				x, y = cx+x, cy+y
			}
			ops = append(ops, iconOp{op: 'M', n: []float64{x, y}})
			cx, cy, sx, sy = x, y, x, y
			// остальные пары — линии
			for {
				x, ok1 = next()
				if !ok1 {
					break
				}
				y, ok2 = next()
				if !ok2 {
					return ops
				}
				if rel {
					x, y = cx+x, cy+y
				}
				ops = append(ops, iconOp{op: 'L', n: []float64{x, y}})
				cx, cy = x, y
			}
		case 'L', 'l':
			for {
				x, ok1 := next()
				if !ok1 {
					break
				}
				y, ok2 := next()
				if !ok2 {
					return ops
				}
				if rel {
					x, y = cx+x, cy+y
				}
				ops = append(ops, iconOp{op: 'L', n: []float64{x, y}})
				cx, cy = x, y
			}
		case 'H', 'h':
			for {
				x, ok := next()
				if !ok {
					break
				}
				if rel {
					x += cx
				}
				ops = append(ops, iconOp{op: 'L', n: []float64{x, cy}})
				cx = x
			}
		case 'V', 'v':
			for {
				y, ok := next()
				if !ok {
					break
				}
				if rel {
					y += cy
				}
				ops = append(ops, iconOp{op: 'L', n: []float64{cx, y}})
				cy = y
			}
		case 'C', 'c':
			for {
				var p [6]float64
				ok := true
				for k := 0; k < 6; k++ {
					v, yes := next()
					if !yes {
						ok = false
						break
					}
					p[k] = v
				}
				if !ok {
					break
				}
				if rel {
					p[0], p[1] = cx+p[0], cy+p[1]
					p[2], p[3] = cx+p[2], cy+p[3]
					p[4], p[5] = cx+p[4], cy+p[5]
				}
				ops = append(ops, iconOp{op: 'C', n: p[:]})
				cx, cy = p[4], p[5]
			}
		case 'A', 'a':
			for {
				rx, ok1 := next()
				ry, ok2 := next()
				ang, ok3 := next()
				large, ok4 := next()
				sweep, ok5 := next()
				x, ok6 := next()
				y, ok7 := next()
				if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 {
					break
				}
				if rel {
					x, y = cx+x, cy+y
				}
				cubs := svgArc(cx, cy, rx, ry, ang, large != 0, sweep != 0, x, y)
				if len(cubs) == 0 {
					ops = append(ops, iconOp{op: 'L', n: []float64{x, y}})
				}
				for _, c := range cubs {
					ops = append(ops, iconOp{op: 'C', n: c[:]})
				}
				cx, cy = x, y
			}
		case 'Z', 'z':
			ops = append(ops, iconOp{op: 'Z'})
			cx, cy = sx, sy
		default:
			return ops
		}
		cmd = 0
		// повтор той же команды, если дальше число, а не буква — обработает switch через сохранение cmd
		// Мы сбрасываем cmd, поэтому повтор нужно распознать: если следующий значимый символ — число, вернуть cmd.
		j := i
		for j < len(d) && (d[j] == ' ' || d[j] == ',' || d[j] == '\n' || d[j] == '\t' || d[j] == '\r') {
			j++
		}
		if j < len(d) && !isCmd(d[j]) {
			// восстановить команду, чтобы цикл не ждал новую букву
			// но мы уже съели букву. Повтор: поставить cmd обратно и не двигаться.
			// Для M повтор уже съеден как линии. Для остальных next() внутри for уже съел все числа
			// и вышел, когда числа кончились. Значит здесь следующее — либо буква, либо конец.
			// Если next() остановился на букве, cmd сброшен и внешний цикл прочитает букву. Верно.
			// Если «10-20» съеден внутри for, тоже верно.
		}
	}
	return ops
}

func isCmd(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func scanNum(s string, i int) (float64, int, bool) {
	for i < len(s) && (s[i] == ' ' || s[i] == ',' || s[i] == '\n' || s[i] == '\t' || s[i] == '\r') {
		i++
	}
	if i >= len(s) {
		return 0, i, false
	}
	if isCmd(s[i]) {
		return 0, i, false
	}
	start := i
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	dot, digits := false, false
	for i < len(s) {
		c := s[i]
		if c >= '0' && c <= '9' {
			digits = true
			i++
			continue
		}
		if c == '.' && !dot {
			dot = true
			i++
			continue
		}
		break
	}
	if !digits {
		return 0, start, false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}
		if k > j {
			i = k
		}
	}
	v, err := strconv.ParseFloat(s[start:i], 64)
	if err != nil {
		return 0, start, false
	}
	return v, i, true
}

// svgArc переводит эллиптическую дугу SVG в кубические Безье. Конечная точка совпадает с (x2,y2).
func svgArc(x1, y1, rx, ry, phiDeg float64, large, sweep bool, x2, y2 float64) [][6]float64 {
	if math.Abs(x1-x2) < 1e-9 && math.Abs(y1-y2) < 1e-9 {
		return nil
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx < 1e-9 || ry < 1e-9 {
		return nil
	}
	phi := phiDeg * math.Pi / 180
	cos, sin := math.Cos(phi), math.Sin(phi)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p := cos*dx + sin*dy
	y1p := -sin*dx + cos*dy
	lam := (x1p*x1p)/(rx*rx) + (y1p*y1p)/(ry*ry)
	if lam > 1 {
		s := math.Sqrt(lam)
		rx *= s
		ry *= s
	}
	rx2, ry2 := rx*rx, ry*ry
	num := rx2*ry2 - rx2*y1p*y1p - ry2*x1p*x1p
	den := rx2*y1p*y1p + ry2*x1p*x1p
	coef := 0.0
	if den > 0 && num/den > 0 {
		coef = math.Sqrt(num / den)
	}
	if large == sweep {
		coef = -coef
	}
	cxp := coef * rx * y1p / ry
	cyp := coef * -ry * x1p / rx
	cx := cos*cxp - sin*cyp + (x1+x2)/2
	cy := sin*cxp + cos*cyp + (y1+y2)/2
	th1 := vecAngle(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dth := vecAngle((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dth > 0 {
		dth -= 2 * math.Pi
	} else if sweep && dth < 0 {
		dth += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(dth)/(math.Pi/2) - 1e-9))
	if n < 1 {
		n = 1
	}
	step := dth / float64(n)
	out := make([][6]float64, 0, n)
	for k := 0; k < n; k++ {
		t1 := th1 + float64(k)*step
		out = append(out, arcBezier(cx, cy, rx, ry, phi, t1, t1+step))
	}
	// последняя точка дуги обязана совпасть с целью (накопление ошибки Безье)
	if len(out) > 0 {
		out[len(out)-1][4] = x2
		out[len(out)-1][5] = y2
	}
	return out
}

func vecAngle(ux, uy, vx, vy float64) float64 {
	dot := ux*vx + uy*vy
	n := math.Hypot(ux, uy) * math.Hypot(vx, vy)
	a := 0.0
	if n != 0 {
		c := dot / n
		if c > 1 {
			c = 1
		}
		if c < -1 {
			c = -1
		}
		a = math.Acos(c)
	}
	if ux*vy-uy*vx < 0 {
		a = -a
	}
	return a
}

func arcBezier(cx, cy, rx, ry, phi, t1, t2 float64) [6]float64 {
	dt := t2 - t1
	tan := math.Tan(dt / 2)
	alpha := math.Sin(dt) * (math.Sqrt(4+3*tan*tan) - 1) / 3
	x1, y1, dx1, dy1 := ellPoint(cx, cy, rx, ry, phi, t1)
	x2, y2, dx2, dy2 := ellPoint(cx, cy, rx, ry, phi, t2)
	return [6]float64{
		x1 + alpha*dx1, y1 + alpha*dy1,
		x2 - alpha*dx2, y2 - alpha*dy2,
		x2, y2,
	}
}

func ellPoint(cx, cy, rx, ry, phi, t float64) (x, y, dx, dy float64) {
	ct, st := math.Cos(t), math.Sin(t)
	cos, sin := math.Cos(phi), math.Sin(phi)
	x = cx + cos*(rx*ct) - sin*(ry*st)
	y = cy + sin*(rx*ct) + cos*(ry*st)
	dx = cos*(-rx*st) - sin*(ry*ct)
	dy = sin*(-rx*st) + cos*(ry*ct)
	return
}

var (
	pGdipAddPathLine   = gdiplus.NewProc("GdipAddPathLine")
	pGdipAddPathBezier = gdiplus.NewProc("GdipAddPathBezier")
	pGdipStartFigure   = gdiplus.NewProc("GdipStartPathFigure")
)

// glyph рисует значок Lucide по центру прямоугольника, в цвете cl.
func (c canvas) glyph(id iconID, x, y, w, h, _ float64, cl col) {
	side := math.Min(w, h) * 0.62
	if side < 1 {
		return
	}
	c.paintIcon(id, x+(w-side)/2, y+(h-side)/2, side, cl, 255)
}

// bolt — молния Lucide (zap) в квадрате с левым верхним углом (x, y).
func (c canvas) bolt(x, y, size float64, cl col, a uint8) {
	c.paintIcon(icZap, x, y, size, cl, a)
}

// mark — тот же квадрат, но с выбранным значком (zap / zap-off и т. п.).
func (c canvas) mark(id iconID, x, y, size float64, cl col, a uint8) {
	c.paintIcon(id, x, y, size, cl, a)
}

func (c canvas) paintIcon(id iconID, x, y, size float64, cl col, a uint8) {
	sh := iconShapeOf(string(id))
	if sh == nil || len(sh.ops) == 0 || size <= 0 || c.g == 0 {
		return
	}
	var path uintptr
	call(pGdipCreatePath, 0, uintptr(unsafe.Pointer(&path)))
	if path == 0 {
		return
	}
	mapX := func(v float64) float64 { return x + v/24*size }
	mapY := func(v float64) float64 { return y + v/24*size }
	cx, cy := 0.0, 0.0
	fig := false
	for _, op := range sh.ops {
		switch op.op {
		case 'M':
			if fig {
				call(pGdipStartFigure, path)
			}
			cx, cy = op.n[0], op.n[1]
			fig = true
		case 'L':
			call(pGdipAddPathLine, path, f32(px(mapX(cx))), f32(px(mapY(cy))), f32(px(mapX(op.n[0]))), f32(px(mapY(op.n[1]))))
			cx, cy = op.n[0], op.n[1]
			fig = true
		case 'C':
			call(pGdipAddPathBezier, path,
				f32(px(mapX(cx))), f32(px(mapY(cy))),
				f32(px(mapX(op.n[0]))), f32(px(mapY(op.n[1]))),
				f32(px(mapX(op.n[2]))), f32(px(mapY(op.n[3]))),
				f32(px(mapX(op.n[4]))), f32(px(mapY(op.n[5]))),
			)
			cx, cy = op.n[4], op.n[5]
			fig = true
		case 'Z':
			call(pGdipClosePathFigure, path)
		case 'O':
			if fig {
				call(pGdipStartFigure, path)
			}
			r := op.n[2]
			call(pGdipAddPathEllipse, path, f32(px(mapX(op.n[0]-r))), f32(px(mapY(op.n[1]-r))), f32(px(r*2/24*size)), f32(px(r*2/24*size)))
			fig = true
		}
	}
	var pen uintptr
	sw := size * 2 / 24
	call(pGdipCreatePen1, cl.argb(a), f32(px(sw)), 2, uintptr(unsafe.Pointer(&pen)))
	call(pGdipSetPenStartCap, pen, 2) // LineCapRound
	call(pGdipSetPenEndCap, pen, 2)
	call(pGdipSetPenLineJoin, pen, 2) // LineJoinRound
	call(pGdipDrawPath, c.g, pen, path)
	call(pGdipDeletePen, pen)
	call(pGdipDeletePath, path)
}

// iconNames — все вшитые значки (для проверки, что набор целый).
func iconNames() []string {
	ents, _ := iconFS.ReadDir("icons")
	out := make([]string, 0, len(ents))
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".svg") && utf8.ValidString(e.Name()) {
			out = append(out, strings.TrimSuffix(e.Name(), ".svg"))
		}
	}
	return out
}
