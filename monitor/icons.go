package main

// Маленькие векторные иконки — всегда чёткие, в одном стиле, тонкой линией.
// Рисуются в квадрате s×s от левого верхнего угла (x,y) заданным цветом.

func polyPts(c canvas, pts [][2]float64, cl col, a uint8) {
	p := make([]pointF, len(pts))
	for i, q := range pts {
		p[i] = pointF{float32(px(q[0])), float32(px(q[1]))}
	}
	c.polyFill(p, cl, a)
}

// bolt — молния-логотип «Світло».
func iconBolt(c canvas, x, y, s float64, cl col, a uint8) {
	polyPts(c, [][2]float64{
		{x + s*0.56, y + s*0.04},
		{x + s*0.18, y + s*0.56},
		{x + s*0.46, y + s*0.56},
		{x + s*0.40, y + s*0.96},
		{x + s*0.84, y + s*0.40},
		{x + s*0.54, y + s*0.40},
	}, cl, a)
}

// iconCPU — чип: рамка, внутренний квадрат и ножки по сторонам.
func iconCPU(c canvas, x, y, s float64, cl col) {
	c.borderA(x+s*0.20, y+s*0.20, s*0.60, s*0.60, s*0.12, cl, 255, 1.4)
	c.borderA(x+s*0.36, y+s*0.36, s*0.28, s*0.28, s*0.05, cl, 150, 1.1)
	for _, t := range []float64{0.36, 0.5, 0.64} {
		c.line(x+s*t, y+s*0.06, x+s*t, y+s*0.20, 1.2, cl, 230) // верх
		c.line(x+s*t, y+s*0.80, x+s*t, y+s*0.94, 1.2, cl, 230) // низ
		c.line(x+s*0.06, y+s*t, x+s*0.20, y+s*t, 1.2, cl, 230) // лево
		c.line(x+s*0.80, y+s*t, x+s*0.94, y+s*t, 1.2, cl, 230) // право
	}
}

// iconRAM — модуль памяти: корпус, вертикальные дорожки и ножки снизу.
func iconRAM(c canvas, x, y, s float64, cl col) {
	c.borderA(x+s*0.08, y+s*0.26, s*0.84, s*0.40, s*0.08, cl, 255, 1.4)
	for _, t := range []float64{0.26, 0.42, 0.58, 0.74} {
		c.line(x+s*t, y+s*0.34, x+s*t, y+s*0.58, 1.1, cl, 200)
	}
	for _, t := range []float64{0.22, 0.4, 0.6, 0.78} {
		c.line(x+s*t, y+s*0.66, x+s*t, y+s*0.78, 1.2, cl, 230)
	}
}

// iconDisk — накопитель: корпус, дорожка и индикатор.
func iconDisk(c canvas, x, y, s float64, cl col) {
	c.borderA(x+s*0.14, y+s*0.18, s*0.72, s*0.64, s*0.12, cl, 255, 1.4)
	c.line(x+s*0.26, y+s*0.40, x+s*0.74, y+s*0.40, 1.2, cl, 200)
	c.circleA(x+s*0.68, y+s*0.63, s*0.07, cl, 255)
}

// iconNet — сеть Wi-Fi: три дуги и точка.
func iconNet(c canvas, x, y, s float64, cl col) {
	cx, cy := x+s*0.5, y+s*0.76
	c.arc(cx, cy, s*0.36, 200, 140, 1.4, cl, 255)
	c.arc(cx, cy, s*0.24, 200, 140, 1.4, cl, 230)
	c.arc(cx, cy, s*0.12, 200, 140, 1.4, cl, 210)
	c.circleA(cx, cy, s*0.045, cl, 255)
}

// iconGPU — видеокарта: плата, вентилятор и разъём.
func iconGPU(c canvas, x, y, s float64, cl col) {
	c.borderA(x+s*0.10, y+s*0.26, s*0.80, s*0.48, s*0.10, cl, 255, 1.3)
	c.ringA(x+s*0.40, y+s*0.50, s*0.16, 1.2, cl, 255)
	c.circleA(x+s*0.40, y+s*0.50, s*0.04, cl, 255)
	c.line(x+s*0.66, y+s*0.40, x+s*0.80, y+s*0.40, 1.1, cl, 200)
	c.line(x+s*0.66, y+s*0.56, x+s*0.80, y+s*0.56, 1.1, cl, 200)
	c.line(x+s*0.30, y+s*0.74, x+s*0.30, y+s*0.84, 1.2, cl, 220)
	c.line(x+s*0.50, y+s*0.74, x+s*0.50, y+s*0.84, 1.2, cl, 220)
}
