package web

import (
	"net/http"
	"time"

	"expressstarter/internal/express"
)

// แท็บ "บัญชีธนาคาร": รายการที่บันทึกใน Express ของบัญชีหนึ่ง ตามช่วงวันที่
// เป็นจุดเริ่มต้นของแบบฝึกหัดตรวจ Statement

type bankData struct {
	Accounts []express.BankAccount
	Account  string
	From, To time.Time
	Moves    []express.BankMove
	In, Out  express.Money // เฉพาะที่เข้าบัญชีแล้ว
	Waiting  int           // จำนวนรายการรอผ่าน
	Missing  string        // บริษัทนี้ไม่มีตารางธนาคาร
}

func (s *Server) loadBank(p *page, r *http.Request) (*bankData, error) {
	d := &bankData{}
	if p.Company.Name == "" {
		return d, nil
	}
	return d, s.Sync.Read(func() error {
		for _, name := range []string{"BKMAS.DBF", "BKTRN.DBF"} {
			if _, err := express.FindFile(p.Company.Dir, name); err != nil {
				d.Missing = name
				return nil
			}
		}
		var err error
		if d.Accounts, err = p.Company.BankAccounts(); err != nil || len(d.Accounts) == 0 {
			return err
		}
		d.Account = d.Accounts[0].Code
		for _, a := range d.Accounts {
			if a.Code == r.URL.Query().Get("a") {
				d.Account = a.Code
			}
		}
		all, err := p.Company.BankMoves(d.Account)
		if err != nil {
			return err
		}

		d.From, _ = time.Parse("2006-01-02", r.URL.Query().Get("from"))
		d.To, _ = time.Parse("2006-01-02", r.URL.Query().Get("to"))
		if d.To.IsZero() { // ยังไม่ได้เลือก: ใช้เดือนล่าสุดที่มีรายการ
			d.To = lastDate(all)
		}
		if d.From.IsZero() {
			d.From = time.Date(d.To.Year(), d.To.Month(), 1, 0, 0, 0, 0, time.UTC)
		}
		for _, m := range all {
			if m.Date.Before(d.From) || m.Date.After(d.To) {
				continue
			}
			d.Moves = append(d.Moves, m)
			switch {
			case m.Kind() == express.Pending:
				d.Waiting++
			case m.Kind() == express.Counted && m.Out:
				d.Out += m.Amount
			case m.Kind() == express.Counted:
				d.In += m.Amount
			}
		}
		return nil
	})
}

// lastDate คือวันที่ล่าสุดที่มีรายการ ไม่นับวันล่วงหน้า (เช่นเช็คลงวันที่ปีหน้า หรือพิมพ์ปีผิด)
func lastDate(moves []express.BankMove) time.Time {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	last := time.Time{}
	for _, m := range moves {
		if m.Date.After(last) && !m.Date.After(today) {
			last = m.Date
		}
	}
	if last.IsZero() {
		return today
	}
	return last
}

func (s *Server) bankPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.open(r, "บัญชีธนาคาร")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if p.Data, err = s.loadBank(p, r); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "bank", p)
}

func (s *Server) bankExcel(w http.ResponseWriter, r *http.Request) {
	p, err := s.open(r, "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d, err := s.loadBank(p, r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	headers := []string{"วันที่", "ประเภท", "เลขที่", "รับ", "จ่าย", "สถานะ", "วันที่เช็ค", "ใบสำคัญ", "ชื่อ", "หมายเหตุ"}
	name := p.Company.Name + "-bank-" + d.Account + "-" + d.From.Format("20060102") + "-" + d.To.Format("20060102")
	s.excel(w, r, name, headers, func(add func([]any)) error {
		for _, m := range d.Moves {
			var in, out any
			if m.Out {
				out = m.Amount
			} else {
				in = m.Amount
			}
			add([]any{m.Date, m.TypeName(), m.ChequeNo, in, out, m.Kind(), m.ChequeDate, m.Voucher, m.Name, m.Remark})
		}
		return nil
	})
}
