package main

// Снимки всех 5 видов виджета для проверки отрисовки:
//   Widget.exe --snapshot <папка>

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"time"
)

func renderPNG(w, h int, path string) error {
	s := getSurf(w, h)
	paintSurf(s, drawWidget, px(cardRadius))
	const m = 20
	img := image.NewRGBA(image.Rect(0, 0, w+2*m, h+2*m))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 0x16, 0x18, 0x22, 255
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			si := (y*w + x) * 4
			di := ((y+m)*(w+2*m) + x + m) * 4
			a := int(s.pix[si+3])
			for k := 0; k < 3; k++ {
				bgc := int(img.Pix[di+k])
				img.Pix[di+k] = byte(int(s.pix[si+2-k]) + bgc*(255-a)/255)
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func runSnapshot(dir string) {
	now := time.Date(2026, 12, 20, 13, 31, 0, 0, time.Local)
	snapNow = now
	cfg.City, cfg.Queue, cfg.Theme, cfg.Opacity = "uzh", "4.2", 1, 100
	sched = &Sched{
		City: "uzh",
		Today: &Day{
			Date: dayKey(now),
			Q: map[string][]Interval{
				"4.2": {{A: 16 * 60, B: 18 * 60}},
			},
		},
	}
	_ = os.MkdirAll(dir, 0o755)
	names := []string{"", "ring", "glow", "strip", "big", "scale"}
	for layout := 1; layout <= 5; layout++ {
		cfg.Layout = layout
		cardRadius = layoutRadius(layout)
		w, h := layoutSize(layout)
		name := fmt.Sprintf("layout%d_%s.png", layout, names[layout])
		if err := renderPNG(S(w), S(h), filepath.Join(dir, name)); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
}
