package express

import (
	"math"
	"strconv"
	"strings"
)

// Money คือจำนวนเงิน เก็บเป็นจำนวนเต็มของ 1/10000 บาท
// บวกลบกันได้ตรงทุกสตางค์ (float64 บวกหลายพันรายการแล้วเศษจะเพี้ยน)
type Money int64

const moneyScale = 10000

// ParseMoney อ่านข้อความตัวเลข เช่น "1234.50" ข้อความที่ไม่ใช่ตัวเลขได้ 0 และ false
func ParseMoney(s string) (Money, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	neg := strings.HasPrefix(s, "-")
	whole, frac, _ := strings.Cut(strings.TrimLeft(s, "+-"), ".")
	if len(frac) > 4 || whole == "" && frac == "" {
		return parseLongNumber(s)
	}
	n, err := strconv.ParseInt("0"+whole+(frac + "0000")[:4], 10, 64)
	if err != nil {
		return parseLongNumber(s)
	}
	if neg {
		n = -n
	}
	return Money(n), true
}

func parseLongNumber(s string) (Money, bool) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.Abs(f) > 9e14 {
		return 0, false
	}
	return Money(math.Round(f * moneyScale)), true
}

// String แสดงแบบ 1,234.50 (ปัดเป็นสตางค์)
func (m Money) String() string {
	neg := m < 0
	if neg {
		m = -m
	}
	satang := (int64(m) + 50) / 100
	s := Comma(strconv.FormatInt(satang/100, 10)) + "." + strconv.FormatInt(100+satang%100, 10)[1:]
	if neg && satang != 0 {
		s = "-" + s
	}
	return s
}

// Plain แสดงแบบไม่มีลูกน้ำ ครบ 4 ตำแหน่ง สำหรับเขียนลงไฟล์ Excel
func (m Money) Plain() string {
	sign := ""
	if m < 0 {
		sign, m = "-", -m
	}
	return sign + strconv.FormatInt(int64(m)/moneyScale, 10) + "." + strconv.FormatInt(moneyScale+int64(m)%moneyScale, 10)[1:]
}

// Comma ใส่ลูกน้ำคั่นหลักพันให้ข้อความตัวเลข เช่น "-1234.5" → "-1,234.5"
func Comma(s string) string {
	sign := ""
	if s != "" && (s[0] == '-' || s[0] == '+') {
		sign, s = strings.TrimPrefix(s[:1], "+"), s[1:]
	}
	whole, frac, dot := strings.Cut(s, ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if dot {
		whole += "." + frac
	}
	return sign + whole
}
