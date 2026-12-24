package statement

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"expressstarter/internal/express"
)

// ---------- เปิดไฟล์เป็นแถวและช่อง ----------

func csvRows(data []byte) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	text := string(data)
	if !utf8.Valid(data) { // ธนาคารไทยหลายแห่งให้ CSV เป็น Windows-874
		text = express.DecodeThai(data)
	}
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	for _, c := range "\t;|" { // ตัวคั่นที่ไม่ใช่ลูกน้ำ
		if strings.Count(text, string(c)) > strings.Count(text, ",") {
			r.Comma = c
		}
	}
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("อ่านไฟล์ CSV ไม่ได้: %w", err)
	}
	return rows, nil
}

// xlsxRows อ่านแผ่นงานแรกที่มีข้อมูล
func xlsxRows(data []byte) ([][]string, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("เปิดไฟล์ Excel ไม่ได้ (ไฟล์เสียหรือมีรหัสผ่าน ให้เปิดด้วย Excel แล้วบันทึกใหม่แบบไม่มีรหัส)")
	}
	type richText struct {
		T string `xml:"t"`
		R []struct {
			T string `xml:"t"`
		} `xml:"r"`
	}
	join := func(v richText) string {
		s := v.T
		for _, r := range v.R {
			s += r.T
		}
		return s
	}
	load := func(name string, v any) error {
		f, err := z.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		return xml.NewDecoder(io.LimitReader(f, 200<<20)).Decode(v)
	}
	var shared struct {
		SI []richText `xml:"si"`
	}
	load("xl/sharedStrings.xml", &shared) // บางไฟล์ไม่มี ไม่เป็นไร
	var names []string
	for _, f := range z.File {
		if ok, _ := path.Match("xl/worksheets/*.xml", f.Name); ok {
			names = append(names, f.Name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		if d := len(a) - len(b); d != 0 {
			return d // sheet2 มาก่อน sheet10
		}
		return strings.Compare(a, b)
	})
	for _, name := range names {
		var sheet struct {
			Rows []struct {
				C []struct {
					Ref string   `xml:"r,attr"`
					T   string   `xml:"t,attr"`
					V   string   `xml:"v"`
					IS  richText `xml:"is"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
		}
		if err := load(name, &sheet); err != nil {
			return nil, fmt.Errorf("อ่านไฟล์ Excel ไม่ได้: %w", err)
		}
		var rows [][]string
		for _, r := range sheet.Rows {
			var row []string
			for _, c := range r.C {
				if i := column(c.Ref); i >= 0 {
					for len(row) < i {
						row = append(row, "")
					}
				}
				v := c.V
				switch c.T {
				case "s":
					i, err := strconv.Atoi(v)
					if err != nil || i < 0 || i >= len(shared.SI) {
						return nil, errors.New("ไฟล์ Excel เสีย")
					}
					v = join(shared.SI[i])
				case "inlineStr":
					v = join(c.IS)
				}
				row = append(row, v)
			}
			rows = append(rows, row)
		}
		if len(rows) > 1 {
			return rows, nil
		}
	}
	return nil, errors.New("ไฟล์ Excel ไม่มีข้อมูล")
}

// column แปลงที่อยู่ช่อง เช่น "C5" เป็นลำดับ 2 (-1 = ไม่ได้บอก)
func column(ref string) int {
	n := 0
	for _, c := range ref {
		if c < 'A' || c > 'Z' {
			break
		}
		n = n*26 + int(c-'A') + 1
	}
	if n > 16384 {
		return -1
	}
	return n - 1
}

// ---------- หาหัวตารางและแปลงเป็นรายการ ----------

// คำในหัวตารางของแต่ละธนาคาร เจอธนาคารที่ใช้คำอื่น ให้เพิ่มคำที่นี่
var words = struct{ date, time, desc, out, in, amount, balance []string }{
	date:    []string{"วันที่", "date"},
	time:    []string{"เวลา", "time"},
	desc:    []string{"รายการ", "รายละเอียด", "คำอธิบาย", "ช่องทาง", "หมายเหตุ", "description", "detail", "transaction", "channel", "remark"},
	out:     []string{"ถอน", "เดบิต", "หักบัญชี", "เงินออก", "จ่าย", "withdraw", "debit"},
	in:      []string{"ฝาก", "เครดิต", "เข้าบัญชี", "เงินเข้า", "deposit", "credit"},
	amount:  []string{"จำนวนเงิน", "ยอดเงิน", "amount"},
	balance: []string{"คงเหลือ", "balance"},
}

type layout struct {
	date, time, out, in, amount, balance int
	desc                                 []int
}

func findLayout(row []string) (layout, bool) {
	l := layout{-1, -1, -1, -1, -1, -1, nil}
	set := func(p *int, i int) {
		if *p < 0 {
			*p = i
		}
	}
	for i, cell := range row {
		c := strings.ToLower(strings.Join(strings.Fields(cell), " "))
		has := func(list []string) bool {
			return slices.ContainsFunc(list, func(w string) bool { return strings.Contains(c, w) })
		}
		isOut, isIn := has(words.out), has(words.in)
		switch {
		case c == "" || len([]rune(c)) > 60:
		case has(words.balance):
			set(&l.balance, i)
		case isOut && isIn: // "ถอนเงิน / ฝากเงิน" ช่องเดียว
			set(&l.amount, i)
		case isOut:
			set(&l.out, i)
		case isIn:
			set(&l.in, i)
		case has(words.amount):
			set(&l.amount, i)
		case has(words.date):
			set(&l.date, i) // ช่องวันที่แรกคือวันที่ทำรายการ ช่องต่อไปมักเป็นวันที่มีผล
		case has(words.time):
			set(&l.time, i)
		case has(words.desc):
			l.desc = append(l.desc, i)
		}
	}
	return l, l.date >= 0 && (l.amount >= 0 || l.out >= 0 && l.in >= 0)
}

func fromRows(rows [][]string) ([]Statement, error) {
	var l layout
	start := -1
	for i, r := range rows {
		if found, ok := findLayout(r); ok {
			l, start = found, i+1
			break
		}
	}
	if start < 0 {
		return nil, errors.New("หาหัวตารางไม่พบ ต้องมีช่องวันที่ และช่องถอน/ฝากหรือจำนวนเงิน (ถ้าธนาคารนี้ใช้คำอื่น ให้เพิ่มคำใน internal/statement/sheet.go)")
	}
	st := Statement{Account: accountIn(rows[:start-1])}
	cell := func(r []string, i int) string {
		if i < 0 || i >= len(r) {
			return ""
		}
		return strings.TrimSpace(strings.ReplaceAll(r[i], "\u00a0", " "))
	}
	var unsigned []bool // จำนวนเงินที่ไม่รู้ทิศทาง ต้องดูจากยอดคงเหลือ
	for n, r := range rows[start:] {
		day := cell(r, l.date)
		d, ok := parseDate(day)
		if !ok {
			continue // แถวสรุปยอด หัวตารางซ้ำ หรือหมายเหตุท้ายไฟล์
		}
		line := Line{Date: d, Time: cell(r, l.time)}
		if line.Time == "" {
			line.Time = reClock.FindString(day)
		}
		var desc []string
		for _, i := range l.desc {
			if v := cell(r, i); v != "" && v != "-" {
				desc = append(desc, v)
			}
		}
		line.Desc = strings.Join(desc, " ")
		bad := func(what, v string) error {
			return fmt.Errorf("แถว %d: %s %q ไม่ใช่ตัวเลข", start+n+1, what, v)
		}
		if v := cell(r, l.balance); v != "" {
			if line.Balance, line.HasBalance = parseAmount(v); !line.HasBalance {
				return nil, bad("ยอดคงเหลือ", v)
			}
		}
		moved, sure := false, true
		for _, c := range []struct{ col, sign int }{{l.out, -1}, {l.in, 1}, {l.amount, 0}} {
			v := cell(r, c.col)
			if v == "" || v == "-" {
				continue
			}
			m, ok := parseAmount(v)
			if !ok {
				return nil, bad("จำนวนเงิน", v)
			}
			if m == 0 || c.sign == 0 && moved {
				continue
			}
			switch c.sign {
			case 0:
				line.Amount, sure = m, m < 0 || strings.HasPrefix(v, "+")
			default:
				line.Amount += abs(m) * express.Money(c.sign)
			}
			moved = true
		}
		if !moved {
			continue // ยอดยกมา: ไม่มีเงินเคลื่อนไหว
		}
		st.Lines, unsigned = append(st.Lines, line), append(unsigned, !sure)
	}
	if len(st.Lines) == 0 {
		return nil, errors.New("ไม่พบรายการเดินบัญชีในไฟล์")
	}
	if first, last := st.Lines[0], st.Lines[len(st.Lines)-1]; first.Date.After(last.Date) || first.Date.Equal(last.Date) && newestFirst(st.Lines) {
		slices.Reverse(st.Lines)
		slices.Reverse(unsigned)
	}
	// ไฟล์ที่ใช้เครื่องหมายลบกับเงินออก: ตัวที่ไม่มีลบคือเงินเข้า
	minus := slices.ContainsFunc(st.Lines, func(x Line) bool { return x.Amount < 0 })
	for i := range st.Lines {
		x := &st.Lines[i]
		linked := i > 0 && x.HasBalance && st.Lines[i-1].HasBalance
		if unsigned[i] && !minus {
			if !linked {
				if i > 0 || !x.HasBalance {
					return nil, errors.New("ไฟล์นี้ไม่บอกว่าเงินเข้าหรือออก และไม่มียอดคงเหลือให้คำนวณ ใช้ไฟล์แบบอื่นของธนาคารแทน")
				}
				continue // รายการแรก ตัดสินหลังจากนี้
			}
			if x.Balance-st.Lines[i-1].Balance == -x.Amount {
				x.Amount = -x.Amount
			}
		}
		if linked && x.Balance-st.Lines[i-1].Balance != x.Amount {
			st.Breaks++
		}
	}
	if unsigned[0] && !minus {
		st.Lines[0].Desc = strings.TrimSpace(st.Lines[0].Desc + " (รายการแรก: ตรวจว่าเงินเข้าหรือออก)")
	}
	return []Statement{st}, nil
}

// newestFirst ดูจากยอดคงเหลือว่าไฟล์ที่มีวันเดียวเรียงใหม่สุดก่อนหรือไม่
func newestFirst(lines []Line) bool {
	forward, backward := 0, 0
	for i := 1; i < len(lines); i++ {
		a, b := lines[i-1], lines[i]
		if a.Balance+b.Amount == b.Balance {
			forward++
		}
		if b.Balance+a.Amount == a.Balance {
			backward++
		}
	}
	return backward > forward
}

func abs(m express.Money) express.Money { return max(m, -m) }

func parseAmount(s string) (express.Money, bool) {
	s = strings.NewReplacer(",", "", " ", "", "฿", "", "THB", "", "\u2212", "-").Replace(s)
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = "-" + strings.Trim(s, "()")
	}
	return express.ParseMoney(s)
}

var (
	reDMY     = regexp.MustCompile(`^(\d{1,2})[/\-. ](\d{1,2})[/\-. ](\d{4}|\d{2})(?:\D|$)`)
	reYMD     = regexp.MustCompile(`^(\d{4})[/\-](\d{1,2})[/\-](\d{1,2})(?:\D|$)`)
	reMonth   = regexp.MustCompile(`^(\d{1,2})[ \-]*([^\d\s\-]+)[ \-]*(\d{4}|\d{2})(?:\D|$)`)
	reClock   = regexp.MustCompile(`\d{1,2}:\d{2}(?::\d{2})?`)
	reAccount = regexp.MustCompile(`[\dxX*]{3}-?[\dxX*]-?[\dxX*]{5}-?[\dxX*]`)
)

var monthNames = []string{"ม.ค.|มกราคม|jan", "ก.พ.|กุมภาพันธ์|feb", "มี.ค.|มีนาคม|mar", "เม.ย.|เมษายน|apr", "พ.ค.|พฤษภาคม|may", "มิ.ย.|มิถุนายน|jun",
	"ก.ค.|กรกฎาคม|jul", "ส.ค.|สิงหาคม|aug", "ก.ย.|กันยายน|sep", "ต.ค.|ตุลาคม|oct", "พ.ย.|พฤศจิกายน|nov", "ธ.ค.|ธันวาคม|dec"}

// parseDate อ่านวันที่ได้ทั้ง พ.ศ. และ ค.ศ. เช่น 01/12/2569, 01-12-26, 1 ธ.ค. 69, 2026-12-01 และเลขวันที่ของ Excel
func parseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	var y, m, d int
	short := false
	if p := reYMD.FindStringSubmatch(s); p != nil {
		y, m, d = atoi(p[1]), atoi(p[2]), atoi(p[3])
	} else if p := reDMY.FindStringSubmatch(s); p != nil {
		d, m, y, short = atoi(p[1]), atoi(p[2]), atoi(p[3]), len(p[3]) == 2
	} else if p := reMonth.FindStringSubmatch(s); p != nil {
		name := strings.ToLower(p[2])
		for i, list := range monthNames {
			for _, w := range strings.Split(list, "|") {
				if name == w || w[0] < 0x80 && strings.HasPrefix(name, w) {
					m = i + 1
				}
			}
		}
		d, y, short = atoi(p[1]), atoi(p[3]), len(p[3]) == 2
	} else if f, err := strconv.ParseFloat(s, 64); err == nil && f > 30000 && f < 80000 {
		return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(f)), true
	} else {
		return time.Time{}, false
	}
	if short { // ปีสองหลัก: 69 = พ.ศ. 2569, 26 = ค.ศ. 2026
		if y >= 50 {
			y += 2500
		} else {
			y += 2000
		}
	}
	if y > 2400 {
		y -= 543
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return t, y > 1990 && y < 2200 && t.Day() == d && int(t.Month()) == m
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// accountIn หาเลขบัญชีจากส่วนหัวเหนือตาราง
func accountIn(rows [][]string) string {
	for _, r := range rows {
		if m := reAccount.FindString(strings.Join(r, " ")); m != "" {
			return m
		}
	}
	return ""
}
