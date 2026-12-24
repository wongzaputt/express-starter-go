package express_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	. "expressstarter/internal/express"
	"expressstarter/internal/sample"
)

func table(t *testing.T, cols []sample.Col, rows ...[]string) *Table {
	t.Helper()
	p := filepath.Join(t.TempDir(), "TEST.DBF")
	if err := os.WriteFile(p, sample.Table(cols, rows), 0o644); err != nil {
		t.Fatal(err)
	}
	tb, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tb.Close() })
	return tb
}

var cols = []sample.Col{{Name: "CODE", Type: 'C', Len: 6}, {Name: "NAME", Type: 'C', Len: 12}, {Name: "AMT", Type: 'N', Len: 10, Dec: 2}, {Name: "DAT", Type: 'D', Len: 8}}

func TestReadsThaiMoneyAndDates(t *testing.T) {
	tb := table(t, cols, []string{"001", "ร้านค้า", "1234.50", "20261219"}, []string{"*002", "OLD", "1", "20260101"}, []string{"003", "ABC", ".", ""})
	var rows []*Record
	for r := range tb.Records() {
		rows = append(rows, r)
	}
	if tb.Err() != nil || len(rows) != 2 { // แถวที่ถูกลบต้องถูกข้าม
		t.Fatal(len(rows), tb.Err())
	}
	a, b := rows[0], rows[1]
	if a.Str("NAME") != "ร้านค้า" || a.Num("amt").String() != "1,234.50" || ThaiDate(a.Date("DAT")) != "19/12/2569" {
		t.Errorf("%v", a.Values)
	}
	if b.Number != 3 || b.Num("AMT") != 0 || !b.Date("DAT").IsZero() || ThaiDate(b.Date("DAT")) != "" {
		t.Errorf("%v", b.Values)
	}
	defer func() {
		if recover() == nil {
			t.Error("a wrong column name must stop the page")
		}
	}()
	a.Str("NOPE")
}

func TestThaiBytes(t *testing.T) {
	if s := DecodeThai([]byte{0xC3, 0xE9, 0xD2, 0xB9, 0xA4, 0xE9, 0xD2}); s != "ร้านค้า" {
		t.Error(s)
	}
}

func TestShortFile(t *testing.T) { // คัดลอกตอน Express กำลังเขียน: header บอกมากกว่าที่มีจริง
	p := filepath.Join(t.TempDir(), "T.DBF")
	b := sample.Table(cols, [][]string{{"001", "A", "1", ""}, {"002", "B", "2", ""}})
	os.WriteFile(p, b[:len(b)-20], 0o644)
	tb, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer tb.Close()
	n := 0
	for range tb.Records() {
		n++
	}
	if n != 1 || tb.Err() != nil {
		t.Error(n, tb.Err())
	}
}

func TestMoney(t *testing.T) {
	var sum Money
	for range 1000 {
		m, _ := ParseMoney("0.10")
		sum += m
	}
	if sum.String() != "100.00" {
		t.Error(sum)
	}
	for in, want := range map[string]string{"1234567.891": "1,234,567.89", "-5": "-5.00", "-0.5": "-0.50", ".25": "0.25", "0.005": "0.01", "-0.001": "0.00", "123.456789": "123.46"} {
		if m, ok := ParseMoney(in); !ok || m.String() != want {
			t.Errorf("%s -> %s", in, m)
		}
	}
	if m, _ := ParseMoney("-1234.5"); m.Plain() != "-1234.5000" {
		t.Error(m.Plain())
	}
	if _, ok := ParseMoney("abc"); ok {
		t.Error("abc accepted")
	}
}

func TestCompanies(t *testing.T) {
	dir := t.TempDir()
	year := func(name string, complete bool) {
		d := filepath.Join(dir, name)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "artrn.dbf"), []byte("x"), 0o644) // ตัวพิมพ์เล็กก็ต้องเจอ
		if complete {
			os.WriteFile(filepath.Join(d, "STMAS.DBF"), []byte("x"), 0o644)
		}
	}
	first := func() string {
		l, err := Companies(dir)
		if err != nil || len(l) == 0 {
			t.Fatal(l, err)
		}
		return l[0].Name
	}
	year("COMPANY68", true)
	year("COMPANY67", true)
	year("COMPANY69", false) // Express เพิ่งสร้าง ยังไม่ครบ
	year("TEST", true)
	if first() != "COMPANY68" {
		t.Error(first())
	}
	year("COMPANY99", true)
	year("COMPANY00", true) // หลังปี 99 คือ 00
	if first() != "COMPANY00" {
		t.Error(first())
	}
	if l, err := Companies(filepath.Join(dir, "none")); len(l) != 0 || err != nil {
		t.Error(l, err)
	}
}

func TestBankKind(t *testing.T) {
	for _, c := range []struct{ typ, status, ref, want string }{
		{"BD", "", "", Counted}, {"QP", "10", "", Counted}, {"QP", "00", "", Pending}, {"QP", "20", "", NoMove}, {"QP", "22", "", NoMove},
		{"QR", "10", "", Counted}, {"QR", "10", "KQ6900001", NoMove}, {"QR", "10", "~", Counted},
	} {
		if got := (BankMove{Type: c.typ, ChequeStatus: c.status, RefDoc: c.ref}).Kind(); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestSampleCompany(t *testing.T) {
	dir := t.TempDir()
	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	if err := sample.Write(filepath.Join(dir, "DEMO69"), today); err != nil {
		t.Fatal(err)
	}
	if sample.Write(filepath.Join(dir, "DEMO69"), today) == nil {
		t.Error("overwrote an existing folder")
	}
	l, _ := Companies(dir)
	acc, err := l[0].BankAccounts()
	if err != nil || len(acc) != 2 || acc[0].Name != "ร้านตัวอย่าง ออมทรัพย์" {
		t.Fatal(acc, err)
	}
	moves, err := l[0].BankMoves("01")
	var in, out Money
	for _, m := range moves {
		if m.Kind() == Counted && m.Out {
			out += m.Amount
		} else if m.Kind() == Counted {
			in += m.Amount
		}
	}
	if err != nil || len(moves) != 9 || in.String() != "10,362.84" || out.String() != "6,730.00" {
		t.Error(len(moves), in, out, err)
	}
}
