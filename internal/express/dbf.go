// Package express อ่านข้อมูลของโปรแกรมบัญชี Express (ไฟล์ .DBF)
// อ่านอย่างเดียว: ในแพ็กเกจนี้ไม่มีคำสั่งเขียนไฟล์เลย
package express

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// Field คือหนึ่งช่อง (คอลัมน์) ของตาราง
type Field struct {
	Name     string
	Type     byte // C ข้อความ · N F ตัวเลข · D วันที่ · L จริง/เท็จ · B I Y T แบบ Visual FoxPro
	Length   int
	Decimals int
	offset   int
}

// Number คือตัวเลขตามที่เขียนในไฟล์ เช่น "1234.50" เก็บเป็นข้อความเพื่อไม่ให้เศษเพี้ยน
type Number string

// Record คือหนึ่งแถว ค่าใน Values: ข้อความ → string · ตัวเลข → Number · วันที่ → time.Time · จริง/เท็จ → bool
// ช่องว่างหรืออ่านไม่ได้ → nil
type Record struct {
	Number  int // ลำดับแถวในไฟล์ เริ่มที่ 1
	Deleted bool
	Values  []any
	table   *Table
}

// Table คือไฟล์ .DBF ที่เปิดอ่านอยู่ อ่านทีละแถว ไฟล์ใหญ่จึงไม่กินหน่วยความจำ
type Table struct {
	Path     string
	Count    int // จำนวนแถวใน header (รวมแถวที่ถูกลบ)
	Fields   []Field
	index    map[string]int
	file     *os.File
	r        *bufio.Reader
	buf      []byte
	visualFP bool
	err      error
}

// Open เปิดไฟล์ .DBF เพื่ออ่าน ใช้เสร็จต้อง Close
func Open(path string) (*Table, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	t := &Table{Path: path, file: f, r: bufio.NewReaderSize(f, 256<<10), index: map[string]int{}}
	if err := t.readHeader(); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: อ่านหัวไฟล์ DBF ไม่ได้: %w", path, err)
	}
	return t, nil
}

func (t *Table) Close() error { return t.file.Close() }

func (t *Table) readHeader() error {
	var head [32]byte
	if _, err := io.ReadFull(t.r, head[:]); err != nil {
		return err
	}
	t.visualFP = head[0] >= 0x30 && head[0] <= 0x32
	t.Count = int(binary.LittleEndian.Uint32(head[4:]))
	headerLen := int(binary.LittleEndian.Uint16(head[8:]))
	recordLen := int(binary.LittleEndian.Uint16(head[10:]))
	if headerLen < 33 || recordLen < 1 {
		return errors.New("ไม่ใช่ไฟล์ DBF")
	}
	consumed, offset := 32, 0
	for {
		b, err := t.r.ReadByte()
		if err != nil {
			return err
		}
		consumed++
		if b == 0x0D { // จบรายชื่อช่อง
			break
		}
		desc := [32]byte{b}
		if _, err := io.ReadFull(t.r, desc[1:]); err != nil {
			return err
		}
		if consumed += 31; consumed > headerLen {
			return errors.New("header เสีย")
		}
		name, _, _ := strings.Cut(string(desc[:11]), "\x00")
		f := Field{Name: strings.TrimSpace(name), Type: desc[11], Length: int(desc[16]), Decimals: int(desc[17]), offset: offset}
		offset += f.Length   // คิดตำแหน่งเอง เพราะ dBase III เก็บตำแหน่งในไฟล์เป็น 0
		if desc[18]&1 == 0 { // ข้ามช่องระบบที่ซ่อนอยู่ของ Visual FoxPro
			if _, dup := t.index[f.Name]; !dup {
				t.index[f.Name] = len(t.Fields)
			}
			t.Fields = append(t.Fields, f)
		}
	}
	if offset+1 > recordLen {
		return errors.New("ความยาวช่องเกินความยาวแถว")
	}
	if _, err := t.r.Discard(max(0, headerLen-consumed)); err != nil {
		return err
	}
	t.buf = make([]byte, recordLen)
	return nil
}

// Has บอกว่าตารางมีช่องนี้ไหม
func (t *Table) Has(field string) bool { _, ok := t.index[strings.ToUpper(field)]; return ok }

// Records วนทุกแถวที่ไม่ถูกลบ วนจบแล้วให้ตรวจ t.Err()
func (t *Table) Records() iter.Seq[*Record] {
	return func(yield func(*Record) bool) {
		for n := 1; n <= t.Count; n++ {
			if _, err := io.ReadFull(t.r, t.buf); err != nil {
				// ไฟล์สั้นกว่าที่ header บอก: เกิดได้ถ้าคัดลอกตอน Express กำลังเขียน อ่านเท่าที่มี
				if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
					t.err = fmt.Errorf("%s แถว %d: %w", t.Path, n, err)
				}
				return
			}
			if t.buf[0] == 0x1A {
				return
			}
			if t.buf[0] == '*' {
				continue
			}
			rec := &Record{Number: n, Values: make([]any, len(t.Fields)), table: t}
			for i, f := range t.Fields {
				rec.Values[i] = t.decode(f, t.buf[1+f.offset:1+f.offset+f.Length])
			}
			if !yield(rec) {
				return
			}
		}
	}
}

// Err คือข้อผิดพลาดระหว่างวน Records (nil = อ่านครบ)
func (t *Table) Err() error { return t.err }

func (t *Table) decode(f Field, raw []byte) any {
	switch f.Type {
	case 'C':
		return DecodeThai([]byte(strings.TrimRight(string(raw), " \x00")))
	case 'N', 'F':
		s := strings.Trim(string(raw), " \x00")
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return nil // ว่าง หรือค่าเสียที่ Express มีบ้าง เช่น "." หรือ "****"
		}
		return Number(s)
	case 'D':
		if d, err := time.Parse("20060102", strings.Trim(string(raw), " \x00")); err == nil {
			return d
		}
	case 'L':
		switch raw[0] {
		case 'T', 't', 'Y', 'y':
			return true
		case 'F', 'f', 'N', 'n':
			return false
		}
	case 'I':
		if len(raw) == 4 {
			return Number(strconv.Itoa(int(int32(binary.LittleEndian.Uint32(raw)))))
		}
	case 'B':
		if t.visualFP && len(raw) == 8 {
			if v := math.Float64frombits(binary.LittleEndian.Uint64(raw)); !math.IsNaN(v) && !math.IsInf(v, 0) {
				return Number(strconv.FormatFloat(v, 'f', -1, 64))
			}
		}
	case 'Y':
		if len(raw) == 8 {
			return Number(Money(binary.LittleEndian.Uint64(raw)).Plain())
		}
	case 'T':
		if len(raw) == 8 {
			day, ms := int32(binary.LittleEndian.Uint32(raw)), int32(binary.LittleEndian.Uint32(raw[4:]))
			if day != 0 {
				return time.Unix((int64(day)-2440588)*86400, int64(ms)*1e6).UTC()
			}
		}
	}
	return nil // memo และชนิดอื่นไม่รองรับ
}

// value หยุดโปรแกรมส่วนนั้นพร้อมข้อความชัดเจนถ้าชื่อช่องผิด (ดีกว่าได้ค่าว่างแล้วไม่รู้ตัว)
func (r *Record) value(field string) any {
	i, ok := r.table.index[strings.ToUpper(field)]
	if !ok {
		panic(fmt.Sprintf("ไม่มีช่อง %s ในตาราง %s", field, r.table.Path))
	}
	return r.Values[i]
}

// Str คือข้อความ ("" ถ้าว่าง)
func (r *Record) Str(field string) string {
	switch v := r.value(field).(type) {
	case string:
		return v
	case Number:
		return string(v)
	}
	return ""
}

// Num คือตัวเลขหรือจำนวนเงิน (0 ถ้าว่าง)
func (r *Record) Num(field string) Money {
	v, _ := r.value(field).(Number)
	m, _ := ParseMoney(string(v))
	return m
}

// Date คือวันที่ (ถ้าว่าง IsZero() เป็นจริง)
func (r *Record) Date(field string) time.Time {
	v, _ := r.value(field).(time.Time)
	return v
}

// Show แปลงค่าใน Values เป็นข้อความสำหรับแสดงบนจอ
func Show(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case Number:
		return Comma(string(v))
	case Money:
		return v.String()
	case time.Time:
		return ThaiDate(v)
	case bool:
		if v {
			return "T"
		}
		return "F"
	case int:
		return strconv.Itoa(v)
	}
	return ""
}
