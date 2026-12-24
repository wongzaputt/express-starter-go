package express

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Express เก็บภาษาไทยเป็น Windows-874 (TIS-620) ตารางนี้แปลงไบต์ 0x80–0xFF เป็น Unicode
var thaiHigh = func() (t [128]rune) {
	for i := range t {
		t[i] = utf8.RuneError
	}
	for b, r := range map[int]rune{0x80: '€', 0x85: '…', 0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x95: '•', 0x96: '–', 0x97: '—', 0xA0: '\u00A0'} {
		t[b-0x80] = r
	}
	for b := 0xA1; b <= 0xDA; b++ {
		t[b-0x80] = rune(0x0E01 + b - 0xA1)
	}
	for b := 0xDF; b <= 0xFB; b++ {
		t[b-0x80] = rune(0x0E3F + b - 0xDF)
	}
	return t
}()

// DecodeThai แปลงข้อความ Windows-874 เป็น UTF-8
func DecodeThai(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b) * 2)
	for _, c := range b {
		if c < 0x80 {
			sb.WriteByte(c)
		} else {
			sb.WriteRune(thaiHigh[c-0x80])
		}
	}
	return sb.String()
}

// ThaiDate แสดงวันที่แบบ 19/12/2569 (ในไฟล์ Express เป็น ค.ศ.) วันที่ว่างได้ ""
func ThaiDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return fmt.Sprintf("%02d/%02d/%d", t.Day(), t.Month(), t.Year()+543)
}
