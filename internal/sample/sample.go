// Package sample สร้างข้อมูลสมมติไว้ทดสอบและไว้ให้คนที่ยังไม่มีข้อมูล Express ลองใช้
// เขียนเฉพาะโฟลเดอร์ใหม่ใน data/ เท่านั้น ไม่เกี่ยวกับข้อมูล Express จริง
package sample

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Col คือช่องของตารางตัวอย่าง
type Col struct {
	Name     string
	Type     byte
	Len, Dec int
}

// Table สร้างไฟล์ DBF แบบ dBase III ข้อความไทยเก็บเป็น Windows-874 แถวที่ช่องแรกขึ้นต้นด้วย "*" คือแถวที่ถูกลบ
func Table(cols []Col, rows [][]string) []byte {
	recLen := 1
	for _, c := range cols {
		recLen += c.Len
	}
	var b bytes.Buffer
	head := make([]byte, 32)
	head[0], head[1], head[2], head[3], head[29] = 0x03, 126, 12, 19, 0x7C
	binary.LittleEndian.PutUint32(head[4:], uint32(len(rows)))
	binary.LittleEndian.PutUint16(head[8:], uint16(33+32*len(cols)))
	binary.LittleEndian.PutUint16(head[10:], uint16(recLen))
	b.Write(head)
	for _, c := range cols {
		d := make([]byte, 32)
		copy(d, c.Name)
		d[11], d[16], d[17] = c.Type, byte(c.Len), byte(c.Dec)
		b.Write(d)
	}
	b.WriteByte(0x0D)
	for _, row := range rows {
		mark := byte(' ')
		if strings.HasPrefix(row[0], "*") {
			mark = '*'
		}
		b.WriteByte(mark)
		for i, c := range cols {
			v := encode(strings.TrimPrefix(row[i], "*"))
			v = v[:min(len(v), c.Len)]
			pad := bytes.Repeat([]byte{' '}, c.Len-len(v))
			if c.Type == 'N' {
				b.Write(append(pad, v...))
			} else {
				b.Write(append(v, pad...))
			}
		}
	}
	b.WriteByte(0x1A)
	return b.Bytes()
}

func encode(s string) []byte {
	var out []byte
	for _, r := range s {
		switch {
		case r < 0x80:
			out = append(out, byte(r))
		case r >= 0x0E01 && r <= 0x0E5B:
			out = append(out, byte(r-0x0E01+0xA1))
		default:
			out = append(out, '?')
		}
	}
	return out
}

// Write สร้างบริษัทสมมติใน dir (ต้องยังไม่มีโฟลเดอร์นี้) รายการธนาคารอยู่ในสองเดือนล่าสุดนับจาก today
func Write(dir string, today time.Time) error {
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("มีโฟลเดอร์ %s อยู่แล้ว ไม่เขียนทับ", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	day := func(back int) string { return today.AddDate(0, 0, -back).Format("20060102") }
	customers := []string{"ร้านสวนสมบูรณ์", "ร้านเกษตรรุ่งเรือง", "คุณสมชาย ใจดี", "หจก.ผลไม้จันท์", "คุณมาลี ศรีสุข"}
	var armas, artrn, stmas, bktrn [][]string
	for i, n := range customers {
		armas = append(armas, []string{fmt.Sprintf("C%03d", i+1), n, "0812345678", fmt.Sprintf("%d.00", (i+1)*5000), fmt.Sprintf("%d.50", i*1250)})
	}
	for i, n := range []string{"ปุ๋ยสูตร 15-15-15", "ปุ๋ยสูตร 46-0-0", "ยาฆ่าหญ้า 1 ลิตร", "ถุงห่อผลไม้"} {
		stmas = append(stmas, []string{fmt.Sprintf("P%03d", i+1), n, fmt.Sprintf("%d.00", (i+1)*40)})
	}
	for i := range 40 {
		rec := []string{"1", "3", "3", "9"}[i%4]
		artrn = append(artrn, []string{fmt.Sprintf("IV69%05d", i+1), day(60 - i), rec, fmt.Sprintf("C%03d", i%5+1), fmt.Sprintf("%d.25", 800+i*37), "0.00"})
	}
	type mv struct{ typ, out, amt, chq, stat, ref, name string }
	for i, m := range []mv{
		{"BD", "0", "5000.00", "", "", "", "นำฝากเงินสด"}, {"bR", "0", "3250.50", "", "", "", "ร้านสวนสมบูรณ์"},
		{"QP", "1", "4200.00", "QP01234567", "10", "", "บริษัทปุ๋ยตัวอย่าง"}, {"QP", "1", "1800.00", "QP01234568", "02", "", "บริษัทปุ๋ยตัวอย่าง"},
		{"QR", "0", "2100.00", "QR7654321", "10", "BQ6900001", "คุณสมชาย ใจดี"}, {"BQ", "0", "2100.00", "BQ6900001", "10", "", "นำฝากเช็ค"},
		{"BV", "1", "30.00", "", "", "", "ค่าธรรมเนียม"}, {"BT", "1", "2500.00", "", "", "", "โอนไปบัญชี 02"}, {"BU", "0", "12.34", "", "", "", "ดอกเบี้ย"},
	} {
		bktrn = append(bktrn, []string{"01", m.typ, day(45 - i*5), m.amt, m.out, m.chq, day(45 - i*5), m.stat, m.ref, fmt.Sprintf("JV69%05d", i+1), m.name, ""})
	}
	bktrn = append(bktrn, []string{"02", "Bx", day(10), "2500.00", "0", "", "", "", "", "JV6900008", "โอนจากบัญชี 01", ""})
	for name, body := range map[string][]byte{
		"ARMAS.DBF": Table([]Col{{"CUSCOD", 'C', 10, 0}, {"CUSNAM", 'C', 60, 0}, {"TELNUM", 'C', 20, 0}, {"CRLINE", 'N', 15, 2}, {"BALANCE", 'N', 15, 2}}, armas),
		"STMAS.DBF": Table([]Col{{"STKCOD", 'C', 20, 0}, {"STKDES", 'C', 60, 0}, {"TOTBAL", 'N', 15, 2}}, stmas),
		"ARTRN.DBF": Table([]Col{{"DOCNUM", 'C', 12, 0}, {"DOCDAT", 'D', 8, 0}, {"RECTYP", 'C', 1, 0}, {"CUSCOD", 'C', 10, 0}, {"NETAMT", 'N', 15, 2}, {"REMAMT", 'N', 15, 2}}, artrn),
		"BKMAS.DBF": Table([]Col{{"BNKACC", 'C', 10, 0}, {"BNKNAM", 'C', 60, 0}, {"BNKNUM", 'C', 20, 0}},
			[][]string{{"01", "ร้านตัวอย่าง ออมทรัพย์", "000-0-00001-0"}, {"02", "ร้านตัวอย่าง กระแสรายวัน", "000-0-00002-0"}}),
		"BKTRN.DBF": Table([]Col{{"BNKACC", 'C', 10, 0}, {"BKTRNTYP", 'C', 2, 0}, {"TRNDAT", 'D', 8, 0}, {"NETAMT", 'N', 15, 2}, {"JNLTRNTYP", 'C', 1, 0},
			{"CHQNUM", 'C', 20, 0}, {"CHQDAT", 'D', 8, 0}, {"CHQSTAT", 'C', 2, 0}, {"REFDOC", 'C', 12, 0}, {"VOUCHER", 'C', 12, 0}, {"NAME", 'C', 60, 0}, {"REMARK", 'C', 40, 0}}, bktrn),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
			return err
		}
	}
	return nil
}
