package express

import "time"

// BankAccount คือบัญชีธนาคารที่ตั้งไว้ใน Express (BKMAS)
type BankAccount struct {
	Code   string // BNKACC รหัสบัญชีใน Express ใช้เชื่อมกับ BKTRN
	Name   string // BNKNAM
	Number string // BNKNUM เลขที่บัญชีของธนาคาร
}

// BankMove คือรายการเคลื่อนไหวหนึ่งรายการ (BKTRN)
type BankMove struct {
	Row          int
	Type         string    // BKTRNTYP ดู BankTypes
	Date         time.Time // TRNDAT
	Amount       Money     // NETAMT เป็นบวกเสมอ
	Out          bool      // JNLTRNTYP: 0 = เงินเข้า, 1 = เงินออก
	ChequeNo     string    // CHQNUM
	ChequeDate   time.Time // CHQDAT
	ChequeStatus string    // CHQSTAT
	RefDoc       string    // REFDOC ของ QR: เลขใบนำฝากที่รวมไป ("" หรือ "~" = ไม่มี)
	Voucher      string    // VOUCHER
	Name         string    // NAME
	Remark       string    // REMARK
}

// สถานะของรายการเทียบกับยอดในธนาคารจริง
const (
	Counted = "เข้าบัญชีแล้ว"
	Pending = "รอผ่าน"
	NoMove  = "ไม่กระทบยอด"
)

var BankTypes = map[string]string{
	"BD": "ฝากเงิน", "BW": "ถอนเงิน", "BT": "โอนออก", "Bx": "โอนเข้า",
	"BU": "ดอกเบี้ยรับ", "BV": "ค่าธรรมเนียม/ภาษี", "bP": "จ่ายโดยโอน", "bR": "รับโดยโอน",
	"QP": "เช็คจ่าย", "BQ": "นำฝากเช็ค", "QR": "รับเช็ค/เงินโอน",
}

// TypeName คือชื่อประเภทรายการเป็นภาษาไทย
func (m BankMove) TypeName() string {
	if n, ok := BankTypes[m.Type]; ok {
		return m.Type + " " + n
	}
	return m.Type
}

// Kind บอกว่ารายการนี้ทำให้ยอดในธนาคารเปลี่ยนแล้วหรือยัง (ใช้ตอนเทียบกับ Statement)
func (m BankMove) Kind() string {
	switch m.Type {
	case "QP", "BQ": // เช็คจ่าย และใบนำฝากเช็ค: นับเมื่อผ่านแล้ว
		switch m.ChequeStatus {
		case "10":
			return Counted
		case "20", "21", "22", "30":
			return NoMove
		}
		return Pending
	case "QR": // รับเช็ค/เงินโอน: ถ้ามีเลขใบนำฝาก ยอดไปรวมกับ BQ แล้ว ห้ามนับซ้ำ
		if m.RefDoc != "" && m.RefDoc != "~" {
			return NoMove
		}
		switch m.ChequeStatus {
		case "10":
			return Counted
		case "00", "01", "02":
			return Pending
		}
		return NoMove
	}
	return Counted
}

// BankAccounts อ่านบัญชีธนาคารทั้งหมดของบริษัท
func (c Company) BankAccounts() ([]BankAccount, error) {
	t, err := c.Open("BKMAS")
	if err != nil {
		return nil, err
	}
	defer t.Close()
	var list []BankAccount
	seen := map[string]bool{}
	for r := range t.Records() {
		code := r.Str("BNKACC")
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		list = append(list, BankAccount{Code: code, Name: r.Str("BNKNAM"), Number: r.Str("BNKNUM")})
	}
	return list, t.Err()
}

// BankMoves อ่านรายการของบัญชีหนึ่ง ทุกวันที่ ตามลำดับในไฟล์
func (c Company) BankMoves(account string) ([]BankMove, error) {
	t, err := c.Open("BKTRN")
	if err != nil {
		return nil, err
	}
	defer t.Close()
	var list []BankMove
	for r := range t.Records() {
		if r.Str("BNKACC") != account || r.Str("BKTRNTYP") == "" || r.Date("TRNDAT").IsZero() {
			continue
		}
		list = append(list, BankMove{
			Row: r.Number, Type: r.Str("BKTRNTYP"), Date: r.Date("TRNDAT"), Amount: r.Num("NETAMT"), Out: r.Str("JNLTRNTYP") == "1",
			ChequeNo: r.Str("CHQNUM"), ChequeDate: r.Date("CHQDAT"), ChequeStatus: r.Str("CHQSTAT"), RefDoc: r.Str("REFDOC"),
			Voucher: r.Str("VOUCHER"), Name: r.Str("NAME"), Remark: r.Str("REMARK"),
		})
	}
	return list, t.Err()
}
