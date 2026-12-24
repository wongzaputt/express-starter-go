// Package statement อ่าน Statement ธนาคารจากไฟล์ PDF, Excel (.xlsx) และ CSV ให้ออกมาเป็นรายการแบบเดียวกัน
//
//	bankpdf/   อ่าน PDF ของธนาคาร (KTB BAY BBL KBANK SCB TTB BAAC KKP GSB) ไฟล์มีรหัสผ่านก็ได้
//	sheet.go   อ่าน Excel และ CSV โดยหาหัวตารางเอง
//
// เปิดอ่านอย่างเดียว ไม่บันทึกไฟล์และไม่เก็บรหัสผ่าน
package statement

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"expressstarter/internal/express"
	"expressstarter/internal/statement/bankpdf"
)

// Line คือหนึ่งรายการใน Statement
type Line struct {
	Date       time.Time
	Time       string // HH:MM หรือ "" ถ้าธนาคารไม่บอก
	Desc       string
	Amount     express.Money // + เงินเข้า · − เงินออก
	Balance    express.Money // ยอดคงเหลือหลังรายการนี้
	HasBalance bool
}

// Statement คือรายการของบัญชีหนึ่งในไฟล์
type Statement struct {
	Bank    string // KTB BAY BBL KBANK ... ("" = ไม่รู้)
	Account string // เลขบัญชีตามที่พิมพ์ (อาจถูกปิดบางหลัก)
	Lines   []Line // เก่าสุดก่อน
	// Breaks คือจำนวนรายการที่ยอดคงเหลือไม่ต่อเนื่องจากรายการก่อนหน้า
	// 0 = อ่านครบและถูกทุกบรรทัด มากกว่า 0 = มีบรรทัดหายหรืออ่านผิด ต้องเตือนผู้ใช้
	Breaks int
}

// ErrPassword: ไฟล์มีรหัสผ่าน และยังไม่ได้ใส่หรือใส่ผิด
var ErrPassword = errors.New("ไฟล์มีรหัสผ่าน กรอกรหัสผ่านของไฟล์แล้วลองใหม่")

// Read อ่านไฟล์ Statement ดูชนิดจากนามสกุลของ name (password ใช้กับ PDF, "" = ไม่มี)
// ไฟล์ PDF หนึ่งไฟล์อาจมีหลายบัญชี
func Read(name string, data []byte, password string) ([]Statement, error) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		return readPDF(data, password)
	case ".csv", ".txt":
		rows, err := csvRows(data)
		if err != nil {
			return nil, err
		}
		return fromRows(rows)
	case ".xlsx":
		rows, err := xlsxRows(data)
		if err != nil {
			return nil, err
		}
		return fromRows(rows)
	case ".xls":
		return nil, errors.New("ไฟล์ .xls แบบเก่าอ่านไม่ได้ เปิดด้วย Excel แล้วบันทึกเป็น .xlsx ก่อน")
	}
	return nil, errors.New("ใช้ได้เฉพาะไฟล์ .pdf .xlsx และ .csv")
}

func readPDF(data []byte, password string) ([]Statement, error) {
	list, err := bankpdf.Parse(data, password)
	if errors.Is(err, bankpdf.ErrPassword) {
		return nil, ErrPassword
	} else if err != nil {
		return nil, err
	}
	var out []Statement
	for _, s := range list {
		st := Statement{Bank: s.Bank, Account: s.Account, Breaks: s.Breaks}
		for _, l := range s.Lines {
			d, err := time.Parse("2006-01-02", l.Date)
			if err != nil {
				return nil, fmt.Errorf("วันที่ %q ไม่ถูกต้อง", l.Date)
			}
			st.Lines = append(st.Lines, Line{Date: d, Time: l.Time, Desc: l.Desc, Amount: baht(l.Amount), Balance: baht(l.Balance), HasBalance: l.HasBalance})
		}
		out = append(out, st)
	}
	return out, nil
}

func baht(f float64) express.Money { return express.Money(math.Round(f*100)) * 100 }
