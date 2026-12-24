package statement

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// check ตรวจรายการ "วันที่ จำนวน คงเหลือ" คั่นด้วย |
func check(t *testing.T, list []Statement, err error, breaks int, want string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range list[0].Lines {
		got = append(got, fmt.Sprintf("%s %s %s", l.Date.Format("2006-01-02"), l.Amount, l.Balance))
	}
	if s := strings.Join(got, "|"); s != want || list[0].Breaks != breaks {
		t.Errorf("breaks %d\ngot  %s\nwant %s", list[0].Breaks, s, want)
	}
}

const want = "2026-12-01 5,000.00 15,000.00|2026-12-02 -1,250.50 13,749.50|2026-12-02 300.00 14,049.50"

func TestCSV(t *testing.T) {
	two := `ธนาคารตัวอย่าง
เลขที่บัญชี,123-4-56789-0
วันที่,เวลา,รายการ,ถอนเงิน,ฝากเงิน,ยอดคงเหลือ,ช่องทาง
,,ยอดยกมา,,,"10,000.00",
01/12/2569,09:15,ฝากเงินสด,,"5,000.00","15,000.00",สาขา
02/12/2569,10:00,โอนเงิน,"1,250.50",,"13,749.50",K PLUS
02/12/2569,11:00,รับโอน,,300.00,"14,049.50",ATM
รวม,,,"1,250.50","5,300.00",,
`
	list, err := Read("a.csv", []byte(two), "")
	check(t, list, err, 0, want)
	if l := list[0]; l.Account != "123-4-56789-0" || l.Lines[1].Desc != "โอนเงิน K PLUS" || l.Lines[1].Time != "10:00" {
		t.Errorf("%+v", l)
	}

	// ช่องจำนวนเงินช่องเดียวไม่มีเครื่องหมาย เรียงใหม่สุดก่อน ปี ค.ศ. สองหลัก
	list, err = Read("b.CSV", []byte("Date,Description,Withdrawal / Deposit,Balance\n02-12-26,in,300,14049.50\n02-12-26,out,1250.50,13749.50\n01-12-26,first,5000,15000\n"), "")
	check(t, list, err, 0, want)

	// เงินออกเป็นลบ คั่นด้วย ;
	list, err = Read("c.csv", []byte("Date;Detail;Amount;Balance\n2026-12-01;a;5,000.00;15,000.00\n2026-12-02;b;-1,250.50;13,749.50\n2026-12-02;c;300.00;14,049.50\n"), "")
	check(t, list, err, 0, want)

	// บรรทัดหาย ต้องเตือน
	list, err = Read("d.csv", []byte("Date,Debit,Credit,Balance\n1/12/2026,,5000,15000\n2/12/2026,,300,14049.50\n"), "")
	check(t, list, err, 1, "2026-12-01 5,000.00 15,000.00|2026-12-02 300.00 14,049.50")

	for name, text := range map[string]string{"no header": "a,b\n1,2\n", "bad number": "Date,Debit,Credit,Balance\n1/12/2026,,12x,5\n", "no direction": "Date,Amount\n1/12/2026,5\n2/12/2026,6\n"} {
		if _, err := Read("x.csv", []byte(text), ""); err == nil {
			t.Error(name)
		}
	}
}

func TestThaiCSVFromBank(t *testing.T) { // Windows-874
	var b []byte
	for _, r := range "วันที่,ถอน,ฝาก,คงเหลือ\n01/12/69,,5000,15000\n" {
		if r >= 0x0E01 {
			b = append(b, byte(r-0x0E01+0xA1))
		} else {
			b = append(b, byte(r))
		}
	}
	list, err := Read("a.csv", b, "")
	check(t, list, err, 0, "2026-12-01 5,000.00 15,000.00")
}

func TestExcel(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	add := func(name, body string) { w, _ := z.Create(name); w.Write([]byte(body)) }
	add("xl/sharedStrings.xml", `<sst><si><t>วันที่</t></si><si><r><t>ถอน</t></r><r><t>เงิน</t></r></si><si><t>ฝากเงิน</t></si><si><t>ยอดคงเหลือ</t></si></sst>`)
	add("xl/worksheets/sheet1.xml", `<worksheet><sheetData>
		<row><c r="A1" t="s"><v>0</v></c><c r="C1" t="s"><v>1</v></c><c r="D1" t="s"><v>2</v></c><c r="E1" t="s"><v>3</v></c></row>
		<row><c r="A2"><v>46357</v></c><c r="D2"><v>5000</v></c><c r="E2"><v>15000</v></c></row>
		<row><c r="A3"><v>46358.4</v></c><c r="C3"><v>1250.5</v></c><c r="E3"><v>13749.5</v></c></row>
		<row><c r="A4" t="inlineStr"><is><t>02/12/2569</t></is></c><c r="D4"><v>300</v></c><c r="E4"><v>14049.5</v></c></row></sheetData></worksheet>`)
	z.Close()
	list, err := Read("a.xlsx", b.Bytes(), "")
	check(t, list, err, 0, want)
	if _, err := Read("a.xlsx", []byte("x"), ""); err == nil {
		t.Error("broken file accepted")
	}
}

// samplePDF สร้าง PDF หน้าเดียวจากข้อความ ตำแหน่ง x y
func samplePDF(items []struct {
	x, y int
	s    string
}) []byte {
	var c strings.Builder
	for _, i := range items {
		fmt.Fprintf(&c, "BT /F1 10 Tf 1 0 0 1 %d %d Tm (%s) Tj ET\n", i.x, i.y, i.s)
	}
	widths := strings.Repeat("600 ", 95) // ตัวอักษรกว้างเท่ากัน
	objs := []string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<</Font<</F1 4 0 R>>>>/Contents 5 0 R>>",
		"<</Type/Font/Subtype/Type1/BaseFont/Courier/Encoding/WinAnsiEncoding/FirstChar 32/LastChar 126/Widths[" + widths + "]>>",
		fmt.Sprintf("<</Length %d>>stream\n%s\nendstream", c.Len(), c.String())}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	var at []int
	for i, o := range objs {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, a := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", a)
	}
	fmt.Fprintf(&b, "trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, start)
	return b.Bytes()
}

func TestPDF(t *testing.T) {
	type item = struct {
		x, y int
		s    string
	}
	items := []item{{50, 800, "Bangkok Bank"}, {50, 780, "Account No. 123-4-56789-0"}}
	for i, r := range [][]string{{"01/12/26", "CASH", "", "5,000.00", "15,000.00"}, {"02/12/26", "TRANSFER", "1,250.50", "", "13,749.50"}, {"02/12/26", "DEPOSIT", "", "300.00", "14,049.50"}} {
		for j, x := range []int{50, 130, 260, 360, 470} {
			if r[j] != "" {
				items = append(items, item{x, 720 - i*20, r[j]})
			}
		}
	}
	list, err := Read("a.pdf", samplePDF(items), "")
	check(t, list, err, 0, want)
	if list[0].Bank != "BBL" || !strings.Contains(list[0].Lines[1].Desc, "TRANSFER") {
		t.Errorf("%+v", list[0])
	}
	locked, err := os.ReadFile("testdata/locked.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Read("a.pdf", locked, "wrong"); !errors.Is(err, ErrPassword) {
		t.Error(err)
	}
}

func TestDates(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, s := range []string{"01/12/2569", "1/12/2026 09:15", "01-12-26", "01/12/69", "1 ธ.ค. 2569", "1 ธันวาคม 2569", "01 Dec 26", "01-DEC-2026", "2026-12-01", "46357"} {
		if d, ok := parseDate(s); !ok || !d.Equal(day) {
			t.Errorf("%s -> %v %v", s, d, ok)
		}
	}
	for _, s := range []string{"", "รวม", "31/02/2569", "13/13/2026", "1,250.50", "123-4-56789-0"} {
		if d, ok := parseDate(s); ok {
			t.Errorf("%s accepted as %v", s, d)
		}
	}
}
