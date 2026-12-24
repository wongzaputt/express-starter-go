// Package web คือหน้าจอของโปรแกรม เปิดดูในเบราว์เซอร์ แต่ทำงานในเครื่องนี้เครื่องเดียว
// หนึ่งแท็บ = หนึ่งไฟล์ .go + หนึ่งไฟล์ใน templates (ดูตัวอย่างที่ bank.go กับ bank.html)
package web

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"expressstarter/internal/app"
	"expressstarter/internal/express"
	"expressstarter/internal/syncer"
)

//go:embed templates static
var files embed.FS

type Server struct {
	Sync *syncer.Syncer
	Quit func() // ปิดโปรแกรม

	pages map[string]*template.Template
}

// tabs คือแท็บด้านบน เพิ่มแท็บใหม่ที่นี่และใน routes
var tabs = []struct{ Path, Name string }{
	{"/", "ข้อมูล"},
	{"/tables", "ดูตาราง"},
	{"/bank", "บัญชีธนาคาร"},
}

func (s *Server) routes(m *http.ServeMux) {
	m.HandleFunc("GET /{$}", s.syncPage)
	m.HandleFunc("POST /settings", s.saveSettings)
	m.HandleFunc("POST /sync", s.startSync)
	m.HandleFunc("GET /api/status", s.status)
	m.HandleFunc("POST /quit", s.quit)

	m.HandleFunc("GET /tables", s.tablesPage)
	m.HandleFunc("GET /tables.xlsx", s.tablesExcel)
	m.HandleFunc("GET /bank", s.bankPage)
	m.HandleFunc("GET /bank.xlsx", s.bankExcel)
}

func New(sy *syncer.Syncer, quit func()) (*Server, error) {
	s := &Server{Sync: sy, Quit: quit, pages: map[string]*template.Template{}}
	funcs := template.FuncMap{
		"show":     express.Show,
		"date":     express.ThaiDate,
		"thaiTime": thaiTime,
		"comma":    func(n int) string { return express.Comma(fmt.Sprint(n)) },
		"isNumber": func(v any) bool {
			switch v.(type) {
			case express.Number, express.Money, int:
				return true
			}
			return false
		},
	}
	names, err := fs.Glob(files, "templates/*.html")
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if n == "templates/layout.html" {
			continue
		}
		t, err := template.New("layout.html").Funcs(funcs).ParseFS(files, "templates/layout.html", n)
		if err != nil {
			return nil, err
		}
		s.pages[strings.TrimSuffix(strings.TrimPrefix(n, "templates/"), ".html")] = t
	}
	return s, nil
}

func thaiTime(t time.Time) string {
	if t.IsZero() {
		return "ยังไม่เคย"
	}
	t = t.Local()
	return express.ThaiDate(t) + t.Format(" 15:04")
}

// Handler ต่อทุกหน้าเข้าด้วยกัน host คือที่อยู่ของโปรแกรม เช่น 127.0.0.1:8690
func (s *Server) Handler(host string) http.Handler {
	m := http.NewServeMux()
	s.routes(m)
	m.Handle("GET /static/", http.FileServerFS(files))
	local := strings.Replace(host, "127.0.0.1", "localhost", 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// รับเฉพาะหน้าจอของโปรแกรมนี้ เว็บไซต์อื่นที่เปิดอยู่ในเบราว์เซอร์จะอ่านข้อมูลหรือสั่งงานไม่ได้
		if r.Host != host && r.Host != local {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); r.Method != http.MethodGet && o != "http://"+host && o != "http://"+local {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		defer func() {
			if e := recover(); e == http.ErrAbortHandler {
				panic(e)
			} else if e != nil {
				s.fail(w, r, fmt.Errorf("%v\n\n%s", e, debug.Stack()))
			}
		}()
		m.ServeHTTP(w, r)
	})
}

// page คือข้อมูลที่ทุกหน้าใช้ร่วมกัน ข้อมูลเฉพาะหน้าอยู่ใน Data
type page struct {
	App       string
	Title     string
	Path      string
	Tabs      any
	Companies []express.Company
	Company   express.Company // บริษัทที่เลือกอยู่ (ปีใหม่สุดถ้ายังไม่ได้เลือก)
	SyncedAt  time.Time       // ข้อมูลของบริษัทนี้ครบล่าสุดเมื่อไร (ว่าง = ไม่ได้มาจากการ sync)
	Data      any
}

// open เตรียมหน้าและบริษัทที่เลือกจาก ?c=
func (s *Server) open(r *http.Request, title string) (*page, error) {
	p := &page{App: app.Title, Title: title, Path: r.URL.Path, Tabs: tabs}
	var err error
	if p.Companies, err = express.Companies(s.Sync.DataDir); err != nil {
		return nil, err
	}
	for i, c := range p.Companies {
		if i == 0 || c.Name == r.URL.Query().Get("c") {
			p.Company = c
		}
	}
	for _, res := range s.Sync.State().Results {
		if strings.EqualFold(res.Folder, p.Company.Name) {
			p.SyncedAt = res.OKAt
		}
	}
	return p, nil
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, p *page) {
	var b bytes.Buffer
	if err := s.pages[name].Execute(&b, p); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b.WriteTo(w)
}

// fail แสดงหน้าข้อผิดพลาดที่คัดลอกไปให้ Claude ดูได้
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	u, _ := url.QueryUnescape(r.URL.String())
	var b bytes.Buffer
	p := &page{App: app.Title, Title: "เกิดข้อผิดพลาด", Path: r.URL.Path, Tabs: tabs, Data: fmt.Sprintf("หน้า: %s %s\n%v", r.Method, u, err)}
	if s.pages["error"].Execute(&b, p) != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	b.WriteTo(w)
}

// excel ส่งไฟล์ .xlsx ให้ดาวน์โหลด
func (s *Server) excel(w http.ResponseWriter, r *http.Request, name string, headers []string, rows func(add func([]any)) error) {
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name+".xlsx"))
	x, err := NewExcel(w, headers)
	if err == nil {
		err = rows(x.Row)
	}
	if err != nil {
		log.Printf("excel: %v", err)
		panic(http.ErrAbortHandler) // ตัดการดาวน์โหลด ดีกว่าได้ไฟล์ที่ข้อมูลไม่ครบโดยไม่รู้ตัว
	}
	if err := x.Close(); err != nil {
		log.Printf("excel: %v", err)
	}
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st := s.Sync.State()
	pct := 0
	if st.Total > 0 {
		pct = int(st.Done * 100 / st.Total)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"app": app.Name, "data": s.Sync.DataDir, "running": st.Running, "file": st.File, "percent": pct})
}

func (s *Server) quit(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "bye", &page{App: app.Title, Title: "ปิดโปรแกรมแล้ว"})
	go func() {
		time.Sleep(300 * time.Millisecond) // ให้หน้าสุดท้ายส่งถึงเบราว์เซอร์ก่อน
		s.Quit()
	}()
}
