package web

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"expressstarter/internal/express"
)

// แท็บ "ดูตาราง": เปิดตารางใดก็ได้ ค้นหาในทุกช่อง และนำออก Excel

const maxRows = 500 // จำนวนแถวที่แสดงบนจอ (Excel ได้ครบทุกแถว)

type tablesData struct {
	Tables  []string
	Table   string
	Query   string
	Fields  []express.Field
	Rows    []*express.Record
	Found   int // จำนวนแถวที่ตรงคำค้น
	Seconds float64
}

// scan อ่านตารางที่เลือก เรียก each กับทุกแถวที่ตรงคำค้น
func (s *Server) scan(c express.Company, table, query string, head func([]express.Field) error, each func(*express.Record)) error {
	return s.Sync.Read(func() error {
		t, err := c.Open(table)
		if err != nil {
			return err
		}
		defer t.Close()
		if err := head(t.Fields); err != nil {
			return err
		}
		query = strings.ToLower(query)
		for r := range t.Records() {
			if query == "" || slices.ContainsFunc(r.Values, func(v any) bool {
				if n, ok := v.(express.Number); ok && strings.Contains(string(n), query) {
					return true // ค้นตัวเลขได้ทั้งแบบมีและไม่มีลูกน้ำ
				}
				return strings.Contains(strings.ToLower(express.Show(v)), query)
			}) {
				each(r)
			}
		}
		return t.Err()
	})
}

// pickTable ตรวจชื่อตารางที่ขอมา ต้องเป็นตารางที่มีอยู่จริงเท่านั้น
func pickTable(p *page, r *http.Request) (tables []string, table string, err error) {
	if p.Company.Name == "" {
		return nil, "", nil
	}
	if tables, err = p.Company.Tables(); err != nil {
		return nil, "", err
	}
	if t := r.URL.Query().Get("t"); slices.Contains(tables, t) {
		table = t
	}
	return tables, table, nil
}

func (s *Server) tablesPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.open(r, "ดูตาราง")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := &tablesData{Query: strings.TrimSpace(r.URL.Query().Get("q"))}
	if d.Tables, d.Table, err = pickTable(p, r); err != nil {
		s.fail(w, r, err)
		return
	}
	if d.Table != "" {
		start := time.Now()
		err = s.scan(p.Company, d.Table, d.Query,
			func(f []express.Field) error { d.Fields = f; return nil },
			func(rec *express.Record) {
				if d.Found++; d.Found <= maxRows {
					d.Rows = append(d.Rows, rec)
				}
			})
		if err != nil {
			s.fail(w, r, err)
			return
		}
		d.Seconds = time.Since(start).Seconds()
	}
	p.Data = d
	s.render(w, r, "tables", p)
}

func (s *Server) tablesExcel(w http.ResponseWriter, r *http.Request) {
	p, err := s.open(r, "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, table, err := pickTable(p, r)
	if err != nil || table == "" {
		http.Redirect(w, r, "/tables", http.StatusSeeOther)
		return
	}
	// อ่านหัวตารางก่อน แล้วค่อยเริ่มส่งไฟล์
	headers := []string{"แถว"}
	t, err := p.Company.Open(table)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, f := range t.Fields {
		headers = append(headers, f.Name)
	}
	t.Close()
	s.excel(w, r, p.Company.Name+"-"+table, headers, func(add func([]any)) error {
		return s.scan(p.Company, table, strings.TrimSpace(r.URL.Query().Get("q")),
			func([]express.Field) error { return nil },
			func(rec *express.Record) { add(append([]any{rec.Number}, rec.Values...)) })
	})
}
