package web

import (
	"net/http"
	"runtime"
	"strconv"
	"strings"

	"expressstarter/internal/syncer"
)

// แท็บ "ข้อมูล": ตั้งต้นทาง ตั้งเวลา และสั่ง sync

type syncData struct {
	State    syncer.State
	Settings syncer.Settings
	Sources  string   // ข้อความในช่อง บรรทัดละโฟลเดอร์
	Times    string   // ข้อความในช่องเวลา
	Problems []string // ปัญหาที่ต้องแก้ก่อนบันทึก
	Choices  []int    // ตัวเลือก "ทุกกี่นาที"
	DataDir  string
	Mac      bool // โปรแกรมเปิดอยู่บน Mac ใช้เลือกตัวอย่างที่อยู่
}

var intervals = []int{0, 15, 30, 60, 120, 240}

func (s *Server) syncData() *syncData {
	set := s.Sync.Settings()
	return &syncData{State: s.Sync.State(), Settings: set, Sources: strings.Join(set.Sources, "\n"),
		Times: strings.Join(set.Times, ", "), Choices: intervals, DataDir: s.Sync.DataDir,
		Mac: runtime.GOOS == "darwin"}
}

func (s *Server) syncPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.open(r, "ข้อมูล")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p.Data = s.syncData()
	s.render(w, r, "sync", p)
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	set := syncer.Settings{Sources: syncer.CleanSources(r.FormValue("sources"))}
	set.EveryMinutes, _ = strconv.Atoi(r.FormValue("every"))
	set.EveryMinutes = max(0, set.EveryMinutes)

	var problems []string
	for _, src := range set.Sources {
		if err := syncer.CheckSource(src, s.Sync.DataDir); err != nil {
			problems = append(problems, src+" — "+err.Error())
		}
	}
	var err error
	if set.Times, err = syncer.ParseTimes(r.FormValue("times")); err != nil {
		problems = append(problems, err.Error())
	}
	if len(problems) > 0 {
		p, err := s.open(r, "ข้อมูล")
		if err != nil {
			s.fail(w, r, err)
			return
		}
		p.Path = "/"
		d := s.syncData()
		d.Sources, d.Times, d.Settings.EveryMinutes, d.Problems = r.FormValue("sources"), r.FormValue("times"), set.EveryMinutes, problems
		p.Data = d
		s.render(w, r, "sync", p)
		return
	}
	if err := s.Sync.Save(set); err != nil {
		s.fail(w, r, err)
		return
	}
	s.Sync.Start(false)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) startSync(w http.ResponseWriter, r *http.Request) {
	s.Sync.Start(r.FormValue("full") == "1")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
