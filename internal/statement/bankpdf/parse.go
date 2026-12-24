// Package bankpdf reads bank statements from the PDF files the banks give
// (KTB, BAY, BBL Biz iBanking / iCash, ...) without knowing each layout:
// it rebuilds the printed lines from the text positions, takes every line
// that starts with a date and holds an amount as a transaction, and works out
// whether money went in or out from the running balance.
package bankpdf

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"expressstarter/internal/statement/pdf"
)

// Line is one transaction of a statement.
type Line struct {
	Date       string  `json:"date"` // YYYY-MM-DD
	Time       string  `json:"time"` // HH:MM[:SS] or ""
	Desc       string  `json:"desc"`
	Amount     float64 `json:"amount"` // + money in, - money out
	Balance    float64 `json:"balance"`
	HasBalance bool    `json:"has_balance"`
}

// Statement is the transactions of one account found in a file.
type Statement struct {
	Bank       string   `json:"bank"`       // KTB, BAY, BBL ... ("" = not recognised)
	Account    string   `json:"account"`    // as printed
	Candidates []string `json:"candidates"` // account numbers in the page header (digits, x = masked)
	From       string   `json:"from"`
	To         string   `json:"to"`
	Lines      []Line   `json:"lines"`
	Opening    *float64 `json:"opening"`
	Closing    *float64 `json:"closing"`
	Breaks     int      `json:"breaks"` // lines whose balance does not follow from the one before
	Pages      int      `json:"pages"`
}

// ErrNoText: the file has no text to read (a scanned image).
var ErrNoText = errors.New("ไม่พบข้อความในไฟล์ PDF (อาจเป็นไฟล์ภาพสแกน)")

// ErrNoLines: no transaction line was recognised.
var ErrNoLines = errors.New("ไม่พบรายการเดินบัญชีในไฟล์ PDF")

// ErrPassword: the file is protected by a password that was not given or
// is wrong.
var ErrPassword = errors.New("ไฟล์ PDF มีรหัสผ่าน — กรอกรหัสผ่านของไฟล์แล้วอัปโหลดอีกครั้ง")

// ErrCreditCard: a credit card statement, which has no running balance to
// read the way a bank account's has.
var ErrCreditCard = errors.New("ไฟล์นี้เป็นใบแจ้งยอดบัตรเครดิต — หน้านี้ตรวจได้เฉพาะ Statement บัญชีเงินฝาก")

// A masked card number: 1234 56XX XXXX 7890, or 1234-56XX-XXXX-7890.
var reCardNo = regexp.MustCompile(`\d{4}[ -]?\d{2}XX[ -]?XXXX[ -]?\d{4}`)

// Parse reads every statement in a PDF file (password: the file's, "" =
// none).
func Parse(data []byte, password string) (out []Statement, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("อ่านไฟล์ PDF ไม่ได้: %v", r)
		}
	}()
	pages, err := readPages(data, password)
	if err != nil {
		return nil, err
	}
	return parsePages(pages)
}

// readPages reads the text lines of every page.
func readPages(data []byte, password string) ([][]textLine, error) {
	var pw func() string
	if password != "" {
		tried := false
		pw = func() string {
			if tried {
				return ""
			}
			tried = true
			return password
		}
	}
	rd, err := pdf.NewReaderEncrypted(bytes.NewReader(data), int64(len(data)), pw)
	if errors.Is(err, pdf.ErrInvalidPassword) {
		return nil, ErrPassword
	}
	if err != nil {
		return nil, fmt.Errorf("อ่านไฟล์ PDF ไม่ได้: %w", err)
	}
	var pages [][]textLine
	for i := 1; i <= rd.NumPage(); i++ {
		p := rd.Page(i)
		if p.V.IsNull() {
			continue
		}
		pages = append(pages, buildLines(p.Content().Text))
	}
	return pages, nil
}

// ---------- text lines from glyph positions ----------

type segment struct {
	x, y, w, size float64
	text          string
	idx           int // order drawn
}

type textLine struct {
	y    float64
	segs []segment // left to right
}

func (l textLine) text() string {
	parts := make([]string, len(l.segs))
	for i, s := range l.segs {
		parts[i] = s.text
	}
	return strings.Join(parts, " ")
}

// buildLines joins glyphs into segments in the order they are drawn (Thai
// vowel and tone marks are drawn after their consonant, sometimes to its
// left), then segments into lines by their height on the page.
func buildLines(glyphs []pdf.Text) []textLine {
	var segs []segment
	var cur *segment
	lastX := math.NaN()
	for _, g := range glyphs {
		if g.S == "" {
			continue
		}
		// Some files give one position per text run (every glyph of the run
		// at its start, width 0): a run is then a segment of its own, its
		// width estimated.
		same := false
		if cur != nil && math.Abs(g.Y-cur.y) <= 2 {
			if g.W == 0 {
				same = math.Abs(g.X-lastX) < 0.5
			} else {
				same = g.X >= cur.x-2 && g.X <= cur.x+cur.w+math.Max(g.FontSize*0.9, 4)
			}
		}
		w := g.W
		if w == 0 {
			w = g.FontSize * 0.5 * float64(len([]rune(g.S)))
		}
		lastX = g.X
		if same {
			cur.text += g.S
			end := g.X + w
			if g.W == 0 {
				end = cur.x + cur.w + w
			}
			if end > cur.x+cur.w {
				cur.w = end - cur.x
			}
			continue
		}
		if cur != nil {
			segs = append(segs, *cur)
		}
		cur = &segment{x: g.X, y: g.Y, w: w, size: g.FontSize, text: g.S, idx: len(segs)}
	}
	if cur != nil {
		segs = append(segs, *cur)
	}
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].y > segs[j].y })
	var lines []textLine
	for _, s := range segs {
		s.text = strings.TrimSpace(strings.ReplaceAll(s.text, "\u00a0", " "))
		if s.text == "" {
			continue
		}
		if n := len(lines); n > 0 && lines[n-1].y-s.y <= 3 {
			lines[n-1].segs = append(lines[n-1].segs, s)
			continue
		}
		lines = append(lines, textLine{y: s.y, segs: []segment{s}})
	}
	for i := range lines {
		sort.SliceStable(lines[i].segs, func(a, b int) bool { return lines[i].segs[a].x < lines[i].segs[b].x })
		lines[i].segs = dropTwice(lines[i].segs)
	}
	return lines
}

// dropTwice drops text drawn twice in the same place (KBANK prints bold
// that way).
func dropTwice(in []segment) []segment {
	out := in[:0]
	for _, s := range in {
		dup := false
		for _, o := range out {
			if o.text == s.text && math.Abs(o.x-s.x) < 1 {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, s)
		}
	}
	return out
}

// ---------- dates, times, amounts ----------

var (
	reDateNum  = regexp.MustCompile(`(\d{1,2})([/-])(\d{1,2})([/-])(\d{4}|\d{2})`)
	reDateThai = regexp.MustCompile(`(\d{1,2})\s*(ม\.ค\.|ก\.พ\.|มี\.ค\.|เม\.ย\.|พ\.ค\.|มิ\.ย\.|ก\.ค\.|ส\.ค\.|ก\.ย\.|ต\.ค\.|พ\.ย\.|ธ\.ค\.)\s*(\d{4})`)
	reTime     = regexp.MustCompile(`(?:^|[^\d:/])(\d{1,2}:\d{2}(?::\d{2})?)(?:$|[^\d:])`)
	reMoney    = regexp.MustCompile(`-?\d{1,3}(?:,\d{3})*\.\d{2}`)
	// rePlainMoney: amounts without thousands separators and with one or two
	// decimals as well (BBL Transaction Report: -1200.0, 45000.0,
	// -350.25), read only in files of that layout.
	rePlainMoney = regexp.MustCompile(`-?(?:\d{1,3}(?:,\d{3})+|\d+)\.\d{1,2}`)
	reAccount    = regexp.MustCompile(`\d[\dxX-]{8,}\d`)
	reAnyDate    = regexp.MustCompile(`\d{1,2}/\d{1,2}/(?:\d{4}|\d{2})|\d{1,2}-\d{1,2}-(?:\d{4}|\d{2})\b|\d{1,2}\s*[ก-ฮ]\s*[ิี]?\s*\.\s*[ก-ฮ]\s*\.\s*\d{4}|\d{1,2}\s*(?:ก\.พ\.|เม\.ย\.|มิ\.ย\.|ก\.ย\.|พ\.ย\.|ธ\.ค\.)\s*\d{4}`)
)

var thaiMonths = map[string]int{"ม.ค.": 1, "ก.พ.": 2, "มี.ค.": 3, "เม.ย.": 4, "พ.ค.": 5, "มิ.ย.": 6,
	"ก.ค.": 7, "ส.ค.": 8, "ก.ย.": 9, "ต.ค.": 10, "พ.ย.": 11, "ธ.ค.": 12}

// isoDate makes YYYY-MM-DD; years in the Buddhist era (25xx) are converted.
// Two-digit years are Buddhist when 50 or more (KTB prints 69 for 2569) and
// Christian below that (KBANK prints 26 for 2026).
func isoDate(d, m, y int, twoDigit bool) (string, bool) {
	if twoDigit {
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
	if y < 1990 || y > 2200 || t.Day() != d || int(t.Month()) != m {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

type dateHit struct {
	iso      string
	from, to int // byte positions in the text
}

func findDates(s string) []dateHit {
	var out []dateHit
	for _, m := range reDateNum.FindAllStringSubmatchIndex(s, -1) {
		if m[0] > 0 && (s[m[0]-1] >= '0' && s[m[0]-1] <= '9' || s[m[0]-1] == '/' || s[m[0]-1] == '-') {
			continue
		}
		// one separator throughout, and not part of a longer number
		// (an account no. 123-4-56789-0)
		if s[m[4]:m[5]] != s[m[8]:m[9]] || m[1] < len(s) && (s[m[1]] >= '0' && s[m[1]] <= '9' || s[m[1]] == '-') {
			continue
		}
		d, _ := strconv.Atoi(s[m[2]:m[3]])
		mo, _ := strconv.Atoi(s[m[6]:m[7]])
		y, _ := strconv.Atoi(s[m[10]:m[11]])
		if iso, ok := isoDate(d, mo, y, m[11]-m[10] == 2); ok {
			out = append(out, dateHit{iso, m[0], m[1]})
		}
	}
	for _, m := range reDateThai.FindAllStringSubmatchIndex(s, -1) {
		d, _ := strconv.Atoi(s[m[2]:m[3]])
		y, _ := strconv.Atoi(s[m[6]:m[7]])
		if iso, ok := isoDate(d, thaiMonths[s[m[4]:m[5]]], y, false); ok {
			out = append(out, dateHit{iso, m[0], m[1]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].from < out[j].from })
	return out
}

// leadingDate is the date a line starts with ("" = none) and how many bytes
// of the line's first segments (joined) it takes.
func leadingDate(l textLine) (string, int) {
	if len(l.segs) == 0 {
		return "", 0
	}
	s := l.segs[0].text
	for _, h := range findDates(s) {
		if h.from == 0 {
			return h.iso, h.to
		}
	}
	// A date cut in two runs (BBL Biz iBanking: "13 ม" + "ี.ค. 2569").
	if len(l.segs) > 1 && l.segs[1].x-l.segs[0].x < 40 {
		j := s + l.segs[1].text
		for _, h := range findDates(j) {
			if h.from == 0 && h.to > len(s) {
				return h.iso, h.to
			}
		}
	}
	return "", 0
}

type money struct {
	v     float64
	x     float64 // left edge on the page
	minus bool
}

// reFooter: a totals or notice line under the last row (BBL personal
// statements: "จํานวนรายการถอน/Total No. of Debits 6 …"), not part of it.
var reFooter = regexp.MustCompile(`(?i)total (no\.|debit|credit)|deposit protection`)

func moneyIn(l textLine) []money { return moneyInRe(l, reMoney) }

func moneyInRe(l textLine, re *regexp.Regexp) []money {
	var out []money
	for _, s := range l.segs {
		n := float64(len([]rune(s.text)))
		for _, m := range re.FindAllStringIndex(s.text, -1) {
			// not part of a longer number (e.g. an account no. 1234.56789)
			if m[1] < len(s.text) && s.text[m[1]] >= '0' && s.text[m[1]] <= '9' {
				continue
			}
			if m[0] > 0 && (s.text[m[0]-1] >= '0' && s.text[m[0]-1] <= '9' || s.text[m[0]-1] == '.') {
				continue
			}
			raw := s.text[m[0]:m[1]]
			v, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimPrefix(raw, "-"), ",", ""), 64)
			if err != nil {
				continue
			}
			off := float64(len([]rune(s.text[:m[0]])))
			out = append(out, money{v: v, x: s.x + s.w*off/math.Max(n, 1), minus: strings.HasPrefix(raw, "-")})
		}
	}
	return out
}

// ---------- statements ----------

type row struct {
	page, line int
	date       string
	moneys     []money
	time, desc string
}

type pageInfo struct {
	rows       []row
	candidates []string
	account    string
	header     string // text outside the transaction lines, for the bank name and period
}

func parsePages(pages [][]textLine) ([]Statement, error) {
	hasText := false
	infos := make([]pageInfo, len(pages))
	var all strings.Builder
	for _, lines := range pages {
		for _, l := range lines {
			if reCardNo.MatchString(l.text()) {
				return nil, ErrCreditCard
			}
			all.WriteString(l.text())
			all.WriteByte('\n')
		}
	}
	// BBL Transaction Report (Biz iBanking): amounts printed without
	// thousands separators, and Channel / Branch columns right of the
	// amounts that are not part of the description.
	report := strings.Contains(all.String(), "Transaction Report") && strings.Contains(all.String(), "Ledger Balance")
	moneyRe := reMoney
	if report {
		moneyRe = rePlainMoney
	}
	for pi, lines := range pages {
		hasText = hasText || len(lines) > 0
		info := &infos[pi]
		var rowIdx []int
		descEnd := math.Inf(1) // text reaching right of this is not description
		for li, l := range lines {
			if report && math.IsInf(descEnd, 1) {
				for _, s := range l.segs {
					if s.text == "Channel" {
						descEnd = s.x - 2
					}
				}
			}
			if d, _ := leadingDate(l); d != "" && len(moneyInRe(l, moneyRe)) > 0 {
				rowIdx = append(rowIdx, li)
				info.rows = append(info.rows, row{page: pi, line: li, date: d, moneys: moneyInRe(l, moneyRe)})
			}
		}
		// Each row's own text: its line and the lines below it, up to the
		// next row (or 3 lines).
		inRow := map[int]bool{}
		for ri := range info.rows {
			r := &info.rows[ri]
			end := len(lines)
			if ri+1 < len(rowIdx) {
				end = rowIdx[ri+1]
			}
			if end > r.line+4 {
				end = r.line + 4
			}
			var parts []string
			for li := r.line; li < end; li++ {
				var line []segment // what is left of each segment, in the order drawn
				if li > r.line && (lines[li-1].y-lines[li].y > 25 || reFooter.MatchString(lines[li].text())) {
					break
				}
				inRow[li] = true
				skip := 0
				if li == r.line {
					_, skip = leadingDate(lines[li])
				}
				for _, s := range lines[li].segs {
					t := s.text
					// reaching into the Channel column (the balance and
					// the channel may be one run: "1,234.50Automatic")
					if s.x+s.w > descEnd {
						continue
					}
					if skip > 0 {
						n := min(skip, len(t))
						t, skip = t[n:], skip-n
					}
					if r.time == "" {
						if m := reTime.FindStringSubmatchIndex(t); m != nil {
							r.time = t[m[2]:m[3]]
							t = t[:m[2]] + t[m[3]:]
						}
					}
					t = moneyRe.ReplaceAllString(t, "")
					if strings.TrimSpace(t) != "" && readable(t) {
						line = append(line, segment{x: s.x, w: s.w, idx: s.idx, text: t})
					}
				}
				parts = append(parts, joinDrawn(line))
			}
			// without the value date (even cut in two runs)
			d := reAnyDate.ReplaceAllString(strings.Join(parts, " "), "")
			r.desc = strings.Join(strings.Fields(d), " ")
		}
		// Header: the lines above the first row; footer and others go to
		// the text used to name the bank.
		var other []string
		first := len(lines)
		if len(rowIdx) > 0 {
			first = rowIdx[0]
		}
		for li, l := range lines {
			if inRow[li] {
				continue
			}
			other = append(other, l.text())
			if li >= first {
				continue
			}
			labelled := false
			for _, s := range l.segs {
				low := strings.ToLower(s.text)
				labelled = labelled || strings.Contains(low, "account") || strings.Contains(s.text, "บัญชี")
			}
			for _, s := range l.segs {
				for _, m := range reAccount.FindAllString(s.text, -1) {
					d := accountDigits(m)
					if len(d) < 10 || len(d) > 15 || strings.Count(d, "x") > 6 {
						continue
					}
					if labelled {
						info.candidates = append([]string{d}, info.candidates...)
						if info.account == "" {
							info.account = m
						}
					} else {
						info.candidates = append(info.candidates, d)
					}
				}
			}
			if info.account == "" && len(info.candidates) > 0 {
				info.account = ""
			}
		}
		info.header = strings.Join(other, "\n")
	}
	if !hasText {
		return nil, ErrNoText
	}
	// Pages without an account number in their header continue the
	// statement of the page before.
	var out []Statement
	var cur *Statement
	var curRows []row
	var curHeader []string
	flush := func() {
		if cur != nil && len(curRows) > 0 {
			finish(cur, curRows, strings.Join(curHeader, "\n"))
			out = append(out, *cur)
		}
		cur, curRows, curHeader = nil, nil, nil
	}
	for pi, info := range infos {
		key := ""
		if len(info.candidates) > 0 {
			key = info.candidates[0]
		}
		if cur == nil || (key != "" && (len(cur.Candidates) == 0 || cur.Candidates[0] != key)) {
			flush()
			cur = &Statement{Candidates: info.candidates, Account: info.account}
			if cur.Account == "" && key != "" {
				cur.Account = key
			}
		}
		cur.Pages++
		curRows = append(curRows, infos[pi].rows...)
		curHeader = append(curHeader, info.header)
	}
	flush()
	if len(out) == 0 {
		return nil, ErrNoLines
	}
	return out, nil
}

// joinDrawn joins a line's segments left to right; segments touching each
// other (Thai text cut into runs at its vowel and tone marks, BBL Biz
// iBanking) are put back in the order they were drawn, without spaces.
func joinDrawn(segs []segment) string {
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].x < segs[j].x })
	var words []string
	for i := 0; i < len(segs); {
		j, end := i+1, segs[i].x+segs[i].w
		for j < len(segs) && segs[j].x <= end+2 {
			end = math.Max(end, segs[j].x+segs[j].w)
			j++
		}
		group := append([]segment(nil), segs[i:j]...)
		sort.SliceStable(group, func(a, b int) bool { return group[a].idx < group[b].idx })
		var b strings.Builder
		prev := rune(0)
		for _, s := range group {
			r := []rune(s.text)
			if b.Len() > 0 && prev != ' ' && r[0] != ' ' && !(isThai(prev) && isThai(r[0])) {
				b.WriteByte(' ')
			}
			b.WriteString(s.text)
			prev = r[len(r)-1]
		}
		words = append(words, strings.TrimSpace(b.String()))
		i = j
	}
	return strings.Join(words, " ")
}

// readable: not text of a font without a character map (shown as control
// characters or Latin-1 letters, e.g. the BBL Biz iBanking headings).
func readable(t string) bool {
	bad, n := 0, 0
	for _, r := range t {
		if r == ' ' {
			continue
		}
		n++
		if r < 0x20 || (r >= 0x80 && r <= 0xFF) {
			bad++
		}
	}
	return bad*2 < n
}

func isThai(r rune) bool { return r >= 0x0E00 && r <= 0x0E7F }

func monthStart(d string) string {
	if len(d) < 10 {
		return d
	}
	return d[:8] + "01"
}

func monthEnd(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.AddDate(0, 1, -t.Day()).Format("2006-01-02")
}

// Digits keeps the digits (and x for masked ones) of an account number.
func Digits(s string) string { return accountDigits(s) }

// accountDigits keeps the digits and the masked digits (x) of an account no.
func accountDigits(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= '0' && r <= '9' || r == 'x' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// finish turns the rows into signed lines and fills the period, bank and
// balances.
func finish(st *Statement, rows []row, header string) {
	st.Bank = bankOf(header)
	// Balance column: the right-most amount of the rows printing two or more.
	var rights []float64
	for _, r := range rows {
		if len(r.moneys) >= 2 {
			rights = append(rights, r.moneys[len(r.moneys)-1].x)
		}
	}
	balX := math.NaN()
	if len(rights) > 0 {
		sort.Float64s(rights)
		balX = rights[len(rights)/2]
	}
	// Banks that print money out with a minus sign (BBL iCash) – the
	// balance may be negative on any statement, so only amounts count.
	usesMinus := false
	for _, r := range rows {
		for i, m := range r.moneys {
			usesMinus = usesMinus || (m.minus && i < len(r.moneys)-1)
		}
	}
	type work struct {
		line   Line
		amount float64 // unsigned, -1 = not printed
		x      float64
		sign   int       // 0 = unknown
		alts   []float64 // what the line may have moved: each amount, and in
		// and out on one line (KTB interest less tax) as their difference
	}
	fits := func(w work, delta float64) bool {
		if w.amount < 0 {
			return true
		}
		for _, a := range w.alts {
			if math.Abs(math.Abs(delta)-a) < 0.005 {
				return true
			}
		}
		return false
	}
	ws := make([]work, 0, len(rows))
	for _, r := range rows {
		w := work{line: Line{Date: r.date, Time: r.time, Desc: r.desc}, amount: -1}
		ms := r.moneys
		last := ms[len(ms)-1]
		// "B/F" (balance brought forward, KKP) prints only the balance, in a
		// column of its own.
		bf := len(ms) == 1 && strings.HasPrefix(strings.ToUpper(r.desc), "B/F")
		if bf || len(ms) >= 2 || math.IsNaN(balX) || math.Abs(last.x-balX) < 25 {
			if bf || len(ms) >= 2 || !math.IsNaN(balX) {
				w.line.Balance, w.line.HasBalance = last.v, true
				if last.minus {
					w.line.Balance = -last.v
				}
				ms = ms[:len(ms)-1]
			}
		}
		for i, a := range ms {
			w.alts = append(w.alts, a.v)
			for _, b := range ms[i+1:] {
				w.alts = append(w.alts, round2(math.Abs(a.v-b.v)))
			}
		}
		for i := len(ms) - 1; i >= 0; i-- { // the printed amount: right-most non-zero
			if ms[i].v != 0 {
				w.amount, w.x = ms[i].v, ms[i].x
				if usesMinus {
					w.sign = 1
					if ms[i].minus {
						w.sign = -1
					}
				}
				break
			}
		}
		ws = append(ws, w)
	}
	// Newest first (BBL Biz iBanking): turn round.
	if len(ws) > 1 && ws[0].line.Date > ws[len(ws)-1].line.Date {
		for i, j := 0, len(ws)-1; i < j; i, j = i+1, j-1 {
			ws[i], ws[j] = ws[j], ws[i]
		}
	}
	// Lines of one day in time order (when all have times): the newest-first
	// banks print a day newest first too.
	for i := 0; i < len(ws); {
		j, timed := i, true
		for j < len(ws) && ws[j].line.Date == ws[i].line.Date {
			timed = timed && ws[j].line.Time != ""
			j++
		}
		if timed {
			sort.SliceStable(ws[i:j], func(a, b int) bool { return clock(ws[i+a].line.Time) < clock(ws[i+b].line.Time) })
		}
		i = j
	}
	// Within a day the bank may print a line where its time puts it while
	// the balance shows it was booked later (KTB: interest at 01:36 booked
	// after the day's other lines): put the day's lines in balance order.
	prev, known := 0.0, false
	for i := 0; i < len(ws); {
		j := i
		for j < len(ws) && ws[j].line.Date == ws[i].line.Date {
			j++
		}
		if known {
			group := append([]work(nil), ws[i:j]...)
			used := make([]bool, len(group))
			order := make([]work, 0, len(group))
			cur := prev
			for len(order) < len(group) {
				k := -1
				for n, w := range group {
					if !used[n] && w.line.HasBalance && fits(w, round2(w.line.Balance-cur)) {
						k = n
						break
					}
				}
				if k < 0 {
					break
				}
				used[k] = true
				order = append(order, group[k])
				cur = group[k].line.Balance
			}
			if len(order) == len(group) {
				copy(ws[i:j], order)
			}
		}
		if l := ws[j-1].line; l.HasBalance {
			prev, known = l.Balance, true
		}
		i = j
	}
	// The running balance gives the direction of each line.
	for i := 1; i < len(ws); i++ {
		a, b := ws[i-1].line, ws[i].line
		if !a.HasBalance || !b.HasBalance {
			continue
		}
		delta := round2(b.Balance - a.Balance)
		// KBANK may carry a page forward ("ยอดยกมา") with the balance after
		// the page's first line: the carry moves nothing and that line moved
		// from the line before the carry.
		if ws[i].amount < 0 && delta != 0 && i+1 < len(ws) && ws[i+1].amount >= 0 && ws[i+1].line.HasBalance &&
			round2(ws[i+1].line.Balance-b.Balance) == 0 && fits(ws[i+1], delta) {
			ws[i].amount = 0
			ws[i+1].amount = math.Abs(delta)
			ws[i+1].sign = sign(delta)
			i++
			continue
		}
		switch {
		case ws[i].amount < 0:
			ws[i].amount = math.Abs(delta)
			ws[i].sign = sign(delta)
		case fits(ws[i], delta):
			if ws[i].sign != 0 && ws[i].sign != sign(delta) && delta != 0 && math.Abs(math.Abs(delta)-ws[i].amount) < 0.005 {
				st.Breaks++
			}
			ws[i].amount = math.Abs(delta)
			ws[i].sign = sign(delta)
		default:
			st.Breaks++
		}
	}
	// The rest (the first line, lines after a break): by the column the
	// amount is printed in.
	var inX, outX []float64
	for _, w := range ws {
		if w.sign > 0 {
			inX = append(inX, w.x)
		} else if w.sign < 0 {
			outX = append(outX, w.x)
		}
	}
	for i := range ws {
		if ws[i].sign != 0 || ws[i].amount < 0 {
			continue
		}
		switch {
		case len(inX) > 0 && len(outX) > 0:
			if math.Abs(ws[i].x-mean(inX)) <= math.Abs(ws[i].x-mean(outX)) {
				ws[i].sign = 1
			} else {
				ws[i].sign = -1
			}
		case len(outX) > 0 && math.Abs(ws[i].x-mean(outX)) > 20:
			ws[i].sign = 1
		case len(inX) > 0 && math.Abs(ws[i].x-mean(inX)) > 20:
			ws[i].sign = -1
		case len(outX) > 0:
			ws[i].sign = -1
		default:
			ws[i].sign = 1
		}
	}
	for _, w := range ws {
		if w.amount < 0 || w.amount == 0 && len(w.alts) == 0 {
			// a balance alone (KBANK "ยอดยกมา"): no movement
			continue
		}
		w.line.Amount = round2(float64(w.sign) * w.amount)
		if st.Bank == "KKP" {
			w.line.Desc = kkpDesc(w.line.Desc)
		}
		st.Lines = append(st.Lines, w.line)
	}
	if n := len(st.Lines); n > 0 {
		if f := st.Lines[0]; f.HasBalance {
			v := round2(f.Balance - f.Amount)
			st.Opening = &v
		}
		if l := st.Lines[n-1]; l.HasBalance {
			v := l.Balance
			st.Closing = &v
		}
	}
	// Period: a header line with two dates (from, to), else the dates of
	// the lines.
	lo, hi := "", ""
	for _, l := range st.Lines {
		if lo == "" || l.Date < lo {
			lo = l.Date
		}
		if l.Date > hi {
			hi = l.Date
		}
	}
	// No readable period (BBL Biz iBanking prints it in a font without
	// text): the whole months of the lines, as the banks give them.
	st.From, st.To = monthStart(lo), monthEnd(hi)
	for _, line := range strings.Split(header, "\n") {
		if hs := findDates(line); len(hs) >= 2 && hs[0].iso <= hs[1].iso && hs[0].iso <= lo && hs[1].iso >= hi {
			st.From, st.To = hs[0].iso, hs[1].iso
			break
		}
	}
}

var banks = []struct{ code, keys string }{
	{"KTB", "krungthai|กรุงไทย"},
	{"BAY", "ayudhya|krungsri|กรุงศรี"},
	{"BBL", "bangkokbank|bangkok bank|ธนาคารกรุงเทพ"},
	{"KBANK", "kasikorn|กสิกร|kbpdf|k plus|k-biz"},
	{"SCB", "siam commercial|scb.co.th|ไทยพาณิชย์"},
	{"TTB", "ttbbank|tmbthanachart|ทหารไทยธนชาต"},
	{"BAAC", "baac|ธ.ก.ส"},
	// KKP prints its name only in a font without text: its column headings.
	{"KKP", "kiatnakin|เกียรตินาคิน|channel/teller id"},
	{"GSB", "government savings|ออมสิน"},
}

// kkpCodes: the transaction codes of a KKP statement (its own legend).
var kkpCodes = map[string]string{
	"B/F": "ยอดยกมา", "INT": "ดอกเบี้ย", "ADJ": "รายการปรับปรุง", "CDP": "ฝากเงินสด", "TRF": "รายการโอนเงิน",
	"BAJ": "รายการปรับปรุงย้อนวัน", "XDP": "รายการฝากโอน", "XWD": "รายการถอนโอน", "COR": "รายการแก้ไข",
	"HQD": "ฝากเช็คธนาคาร", "QWD": "ถอนด้วยเช็ค", "XWC": "ปิดบัญชีด้วยการโอน", "CQD": "ฝากเช็คต่างธนาคาร",
	"RTC": "รายการเช็คคืน", "CWC": "ปิดบัญชีด้วยเงินสด", "XDN": "รายการฝากโอน (ไม่มีสมุด)",
	"XWN": "รายการถอนโอน (ไม่มีสมุด)", "COM": "ค่าธรรมเนียม", "REV": "ยกเลิกรายการชำระเงิน", "TAX": "ภาษีหัก ณ ที่จ่าย",
}

// kkpDesc adds the meaning of a KKP transaction code: "XWN 1 KKAPI" →
// "XWN รายการถอนโอน (ไม่มีสมุด) 1 KKAPI".
func kkpDesc(d string) string {
	code, rest, _ := strings.Cut(d, " ")
	if name, ok := kkpCodes[strings.ToUpper(code)]; ok {
		return strings.TrimSpace(code + " " + name + " " + rest)
	}
	return d
}

// bankOf names the bank from the text that is not a transaction line.
func bankOf(text string) string {
	low := strings.ToLower(strings.ReplaceAll(text, " ", ""))
	best, n := "", 0
	for _, b := range banks {
		c := 0
		for _, k := range strings.Split(b.keys, "|") {
			c += strings.Count(low, strings.ReplaceAll(k, " ", ""))
		}
		if c > n {
			best, n = b.code, c
		}
	}
	return best
}

// clock makes "9:05" sort before "21:25".
func clock(t string) string {
	if len(t) > 1 && t[1] == ':' {
		return "0" + t
	}
	return t
}

func sign(v float64) int {
	if v < 0 {
		return -1
	}
	return 1
}

func mean(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// MatchAccount tells whether an account number (as Express keeps it, e.g.
// 123-4-567890) is the statement's (digits, x = masked digit).
func MatchAccount(pattern, number string) bool {
	d := accountDigits(strings.ReplaceAll(number, "x", ""))
	if pattern == "" || len(d) != len(pattern) {
		return false
	}
	for i := range pattern {
		if pattern[i] != 'x' && pattern[i] != d[i] {
			return false
		}
	}
	return true
}
