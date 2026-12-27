// วาดไอคอนโปรแกรมลง internal/app/icon.ico (แบบเดียวกับ favicon.svg) รันเฉพาะตอนเปลี่ยนแบบไอคอน
//
//	go run ./tools/icon
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

var (
	back = color.NRGBA{0x25, 0x63, 0xa8, 255} // สว่างกว่าบนเว็บเล็กน้อย ให้เห็นชัดบนแถบงานสีเข้ม
	line = color.NRGBA{255, 255, 255, 255}
)

func main() {
	sizes := []int{16, 20, 24, 32, 48, 64, 256}
	var head, body bytes.Buffer
	binary.Write(&head, binary.LittleEndian, []uint16{0, 1, uint16(len(sizes))})
	for _, n := range sizes {
		img := draw(n)
		var b []byte
		if n == 256 {
			var p bytes.Buffer
			if err := png.Encode(&p, img); err != nil {
				panic(err)
			}
			b = p.Bytes()
		} else {
			b = bitmap(img)
		}
		head.Write([]byte{byte(n), byte(n), 0, 0}) // 256 เขียนเป็น 0 ตามรูปแบบไฟล์
		binary.Write(&head, binary.LittleEndian, []uint16{1, 32})
		binary.Write(&head, binary.LittleEndian, []uint32{uint32(len(b)), uint32(6 + 16*len(sizes) + body.Len())})
		body.Write(b)
	}
	out := filepath.Join("internal", "app", "icon.ico")
	if err := os.WriteFile(out, append(head.Bytes(), body.Bytes()...), 0o644); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println("สร้างแล้ว:", out)
}

// draw วาดขนาด n จุด คิดบนตาราง 16x16 เหมือน favicon.svg
func draw(n int) *image.NRGBA {
	const sub = 8 // แบ่งจุดย่อยให้ขอบเรียบ
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			in, white := 0, 0
			for sy := range sub {
				for sx := range sub {
					u := (float64(x) + (float64(sx)+.5)/sub) * 16 / float64(n)
					v := (float64(y) + (float64(sy)+.5)/sub) * 16 / float64(n)
					if dx, dy := max(3-u, u-13, 0), max(3-v, v-13, 0); math.Hypot(dx, dy) > 3 {
						continue
					}
					in++
					for _, l := range [][2]float64{{4, 12}, {8, 12}, {12, 9}} {
						if math.Abs(v-l[0]) <= .8 && u >= 4 && u <= l[1] {
							white++
						}
					}
				}
			}
			if in == 0 {
				continue
			}
			mix := func(a, b uint8) uint8 { return uint8((int(a)*(in-white) + int(b)*white) / in) }
			img.SetNRGBA(x, y, color.NRGBA{mix(back.R, line.R), mix(back.G, line.G), mix(back.B, line.B), uint8(in * 255 / (sub * sub))})
		}
	}
	return img
}

// bitmap คือรูปแบบ BMP 32 บิตที่อยู่ใน .ico (เรียงจากล่างขึ้นบน ตามด้วย mask ว่าง)
func bitmap(img *image.NRGBA) []byte {
	n := img.Rect.Dx()
	mask := make([]byte, (n+31)/32*4*n)
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, []uint32{40, uint32(n), uint32(2 * n), 1 | 32<<16, 0, uint32(4*n*n + len(mask)), 0, 0, 0, 0})
	for y := n - 1; y >= 0; y-- {
		for x := range n {
			c := img.NRGBAAt(x, y)
			b.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	b.Write(mask)
	return b.Bytes()
}
