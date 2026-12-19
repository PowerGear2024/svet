package main

// Палитра «Світло» и векторные иконки установщика.

const (
	cBg     col = 0x0C121B
	cPanel  col = 0x121B28
	cBorder col = 0x242F3D
	cDiv    col = 0x1C2733
	cText   col = 0xE7EDF4
	cSub    col = 0x8A97A6
	cFaint  col = 0x5A6675
	cGreen  col = 0x34D399
	cGreenD col = 0x123024
	cRed    col = 0xE11D48
	cInk    col = 0x06130D // тёмный текст на зелёной кнопке
	cWhite  col = 0xFFFFFF
)

// iconBolt — молния-логотип «Світло».
func iconBolt(c canvas, x, y, s float64, cl col, a uint8) {
	p := [][2]float64{
		{x + s*0.56, y + s*0.04},
		{x + s*0.18, y + s*0.56},
		{x + s*0.46, y + s*0.56},
		{x + s*0.40, y + s*0.96},
		{x + s*0.84, y + s*0.40},
		{x + s*0.54, y + s*0.40},
	}
	pts := make([]pointF, len(p))
	for i, q := range p {
		pts[i] = pointF{float32(px(q[0])), float32(px(q[1]))}
	}
	c.polyFill(pts, cl, a)
}

// iconCheck — галочка с центром (cx,cy) размахом s.
func iconCheck(c canvas, cx, cy, s float64, cl col) {
	c.line(cx-s*0.36, cy+s*0.02, cx-s*0.08, cy+s*0.30, 2.4, cl, 255)
	c.line(cx-s*0.08, cy+s*0.30, cx+s*0.38, cy-s*0.30, 2.4, cl, 255)
}
