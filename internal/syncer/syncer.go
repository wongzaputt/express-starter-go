package syncer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"expressstarter/internal/store"
)

// Result คือผลของต้นทางหนึ่งโฟลเดอร์
type Result struct {
	Source  string    `json:"source"`
	Folder  string    `json:"folder"`  // ชื่อโฟลเดอร์ใน data
	Copied  int       `json:"copied"`  // ไฟล์ที่เปลี่ยนและคัดลอกแล้ว
	Same    int       `json:"same"`    // ไฟล์ที่ไม่เปลี่ยน
	Failed  []string  `json:"failed"`  // ไฟล์ที่คัดลอกไม่ได้ พร้อมสาเหตุ
	Problem string    `json:"problem"` // ปัญหาของทั้งโฟลเดอร์ เช่น เปิดไม่ได้
	OKAt    time.Time `json:"okAt"`    // ครั้งล่าสุดที่ครบทุกไฟล์
}

// OK บอกว่ารอบล่าสุดครบทุกไฟล์
func (r Result) OK() bool { return r.Problem == "" && len(r.Failed) == 0 }

// State คือสถานะล่าสุด เก็บในฐานข้อมูล data/app.db เพื่อให้เปิดโปรแกรมใหม่แล้วยังรู้ว่า sync เมื่อไร
type State struct {
	Running    bool      `json:"-"`
	File       string    `json:"-"` // ไฟล์ที่กำลังคัดลอก
	Done       int64     `json:"-"` // ไบต์ที่คัดลอกแล้วในรอบนี้
	Total      int64     `json:"-"` // ไบต์ที่ต้องคัดลอกทั้งหมดในรอบนี้
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt"`
	Results    []Result  `json:"results"`
}

// Syncer ดูแลการคัดลอกและตารางเวลา
type Syncer struct {
	DataDir string

	store    *store.Store
	mu       sync.Mutex
	settings Settings
	state    State
	files    sync.RWMutex // คนอ่านข้อมูลถือ RLock ตอนสลับไฟล์ใหม่เข้าไปถือ Lock
	now      func() time.Time
}

// New อ่านค่าตั้งและสถานะเดิมจากฐานข้อมูล
func New(dataDir string, st *store.Store) (*Syncer, error) {
	s := &Syncer{DataDir: dataDir, store: st, now: time.Now}
	if err := st.Load("sync.settings", &s.settings); err != nil {
		return nil, err
	}
	return s, st.Load("sync.state", &s.state)
}

func (s *Syncer) path(name string) string { return filepath.Join(s.DataDir, name) }

func (s *Syncer) Settings() Settings { s.mu.Lock(); defer s.mu.Unlock(); return s.settings }

func (s *Syncer) Save(v Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.Save("sync.settings", v); err != nil {
		return err
	}
	s.settings = v
	return nil
}

func (s *Syncer) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state
	st.Results = append([]Result(nil), st.Results...)
	return st
}

// Read เรียก fn โดยรับรองว่าไฟล์ใน data จะไม่ถูกสลับระหว่างอ่าน
func (s *Syncer) Read(fn func() error) error {
	s.files.RLock()
	defer s.files.RUnlock()
	return fn()
}

// Start เริ่ม sync เบื้องหลัง คืน false ถ้ากำลังทำอยู่แล้วหรือยังไม่ได้ตั้งต้นทาง
// full = คัดลอกทุกไฟล์ใหม่ แม้ดูเหมือนไม่เปลี่ยน
func (s *Syncer) Start(full bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Running || len(s.settings.Sources) == 0 {
		return false
	}
	s.state.Running, s.state.StartedAt = true, s.now()
	s.state.File, s.state.Done, s.state.Total = "", 0, 0
	go s.run(s.settings.Sources, full)
	return true
}

func (s *Syncer) run(sources []string, full bool) {
	previous := map[string]time.Time{}
	for _, r := range s.State().Results {
		previous[r.Source] = r.OKAt
	}
	var results []Result
	used := map[string]string{}
	for _, src := range sources {
		r := Result{Source: src, Folder: FolderName(src), OKAt: previous[src]}
		key := strings.ToUpper(r.Folder)
		if other, dup := used[key]; dup {
			r.Problem = "ชื่อโฟลเดอร์ซ้ำกับ " + other
		} else {
			used[key] = src
			s.folder(&r, full)
		}
		if r.OK() {
			r.OKAt = s.now()
		}
		results = append(results, r)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Running, s.state.File, s.state.FinishedAt, s.state.Results = false, "", s.now(), results
	if err := s.store.Save("sync.state", s.state); err != nil {
		fmt.Println("บันทึกสถานะ sync ไม่ได้:", err)
	}
}

// fileMark คือขนาดและเวลาแก้ไขของไฟล์ต้นทางตอนที่คัดลอกมา ใช้ตัดสินว่าไฟล์เปลี่ยนหรือยัง
type fileMark struct {
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
}

func mark(info os.FileInfo) fileMark { return fileMark{info.Size(), info.ModTime().UTC()} }

const marksFile = ".sync.json"

// isData คือไฟล์ที่โปรแกรมต้องใช้: ตาราง (.DBF) และข้อความยาว (.FPT) ไฟล์ดัชนี .CDX ไม่ต้องใช้
func isData(name string) bool {
	switch strings.ToUpper(filepath.Ext(name)) {
	case ".DBF", ".FPT":
		return !strings.HasPrefix(name, ".")
	}
	return false
}

func (s *Syncer) folder(r *Result, full bool) {
	if err := CheckSource(r.Source, s.DataDir); err != nil {
		r.Problem = err.Error()
		return
	}
	dst := s.path(r.Folder)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		r.Problem = err.Error()
		return
	}
	marks := map[string]fileMark{}
	if err := readJSON(filepath.Join(dst, marksFile), &marks); err != nil {
		marks = map[string]fileMark{} // ไฟล์จดจำเสีย: คัดลอกใหม่ทั้งหมด
	}
	entries, err := os.ReadDir(r.Source)
	if err != nil {
		r.Problem = err.Error()
		return
	}
	type job struct{ from, name string }
	var jobs []job
	var bytes int64
	for _, e := range entries {
		if e.IsDir() || !isData(e.Name()) {
			continue
		}
		from, name := filepath.Join(r.Source, e.Name()), strings.ToUpper(e.Name())
		// ใช้ os.Stat ทีละไฟล์: ข้อมูลจากรายชื่อโฟลเดอร์ใน Windows อาจเก่าเมื่อ Express เปิดไฟล์ค้างอยู่
		info, err := os.Stat(from)
		if err != nil {
			r.Failed = append(r.Failed, name+": "+reason(err))
			continue
		}
		have, err := os.Stat(filepath.Join(dst, name))
		if !full && err == nil && have.Size() == marks[name].Size && marks[name] == mark(info) {
			r.Same++
			continue
		}
		jobs = append(jobs, job{from, name})
		bytes += info.Size()
	}
	s.progress(func(st *State) { st.Total += bytes })
	for _, j := range jobs {
		s.progress(func(st *State) { st.File = r.Folder + "/" + j.name })
		m, err := s.copyFile(j.from, filepath.Join(dst, j.name))
		if err != nil {
			r.Failed = append(r.Failed, j.name+": "+reason(err))
			continue
		}
		marks[j.name] = m
		r.Copied++
	}
	if err := writeJSON(filepath.Join(dst, marksFile), marks); err != nil {
		r.Problem = err.Error()
	}
}

func (s *Syncer) progress(fn func(*State)) { s.mu.Lock(); fn(&s.state); s.mu.Unlock() }

var retryWait = time.Second

// copyFile คัดลอกหนึ่งไฟล์ลงไฟล์ชั่วคราวก่อน แล้วค่อยสลับเข้าแทนไฟล์เดิม
// ถ้าต้นทางเปลี่ยนระหว่างคัดลอก (มีคนกำลังบันทึกใน Express) จะลองใหม่
func (s *Syncer) copyFile(from, to string) (fileMark, error) {
	var last error
	for try := range 3 {
		if try > 0 {
			time.Sleep(retryWait)
		}
		before, err := os.Stat(from)
		if err != nil {
			last = err
			continue
		}
		tmp, err := s.copyTemp(from, filepath.Dir(to))
		if err != nil {
			last = err
			continue
		}
		after, err := os.Stat(from)
		if (err != nil || mark(after) != mark(before)) && try < 2 {
			os.Remove(tmp)
			continue
		}
		// ถ้ายังเปลี่ยนไม่หยุดจนครบ 3 ครั้ง ใช้ชุดที่ได้ไปก่อน จดเวลาเก่าไว้ รอบหน้าจึงคัดลอกใหม่แน่นอน
		s.files.Lock()
		err = os.Rename(tmp, to)
		s.files.Unlock()
		if err != nil {
			os.Remove(tmp)
			last = err
			continue
		}
		return mark(before), nil
	}
	return fileMark{}, last
}

func (s *Syncer) copyTemp(from, dir string) (string, error) {
	in, err := os.Open(from) // เปิดอ่านอย่างเดียว คนอื่นยังเขียนไฟล์นี้ใน Express ได้ตามปกติ
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.CreateTemp(dir, ".copy-*")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(io.MultiWriter(out, counter{s}), in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(out.Name())
		return "", err
	}
	return out.Name(), nil
}

type counter struct{ s *Syncer }

func (c counter) Write(p []byte) (int, error) {
	c.s.progress(func(st *State) { st.Done = min(st.Done+int64(len(p)), st.Total) })
	return len(p), nil
}

func reason(err error) string {
	switch {
	case errors.Is(err, os.ErrPermission):
		return "ไม่มีสิทธิ์อ่าน หรือไฟล์ถูกใช้งานอยู่"
	case errors.Is(err, os.ErrNotExist):
		return "ไม่พบไฟล์"
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// Due บอกว่าถึงเวลา sync อัตโนมัติหรือยัง
// last = ครั้งล่าสุดที่เริ่ม sync ถ้าปิดโปรแกรมอยู่ตอนถึงเวลา เปิดมาแล้วจะ sync ให้ทันที
func Due(set Settings, last, now time.Time) bool {
	if set.EveryMinutes > 0 && now.Sub(last) >= time.Duration(set.EveryMinutes)*time.Minute {
		return true
	}
	for _, v := range set.Times {
		t, err := time.Parse("15:04", v)
		if err != nil {
			continue
		}
		at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if at.After(now) {
			at = at.AddDate(0, 0, -1)
		}
		if last.Before(at) {
			return true
		}
	}
	return false
}

// retryWaitAfterFailure คือเวลารอก่อนลองใหม่เมื่อ sync ไม่ครบ
// ช่วง 10 นาทีแรกหลังเปิดโปรแกรมลองทุก 1 นาที เพราะตอนเพิ่งเข้าระบบ ไดรฟ์เครือข่ายอาจยังต่อไม่เสร็จ
func retryWaitAfterFailure(open time.Duration) time.Duration {
	if open < 10*time.Minute {
		return time.Minute
	}
	return 10 * time.Minute
}

// Loop ตรวจตารางเวลาทุก 30 วินาทีจนกว่า ctx จะจบ
func (s *Syncer) Loop(ctx context.Context) {
	opened := s.now()
	for {
		s.mu.Lock()
		set, st, now := s.settings, s.state, s.now()
		s.mu.Unlock()
		failed := false
		for _, r := range st.Results {
			failed = failed || !r.OK()
		}
		auto := set.EveryMinutes > 0 || len(set.Times) > 0
		if Due(set, st.StartedAt, now) || auto && failed && now.Sub(st.StartedAt) >= retryWaitAfterFailure(now.Sub(opened)) {
			s.Start(false)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

// Wait รอจน sync ที่ทำอยู่เสร็จ (ใช้ตอนปิดโปรแกรมและในเทสต์)
func (s *Syncer) Wait(limit time.Duration) bool {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if !s.State().Running {
			return true
		}
	}
	return false
}
