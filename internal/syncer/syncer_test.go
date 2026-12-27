package syncer

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"expressstarter/internal/store"
)

func setup(t *testing.T) (*Syncer, string) {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join(root, "server", "COMPANY69")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"ARTRN.DBF": "sales", "armas.dbf": "customers", "NOTE.FPT": "memo", "ARTRN.CDX": "index", "README.TXT": "x"} {
		write(t, filepath.Join(src, name), body)
	}
	s, err := New(openStore(t, filepath.Join(root, "app", "data")))
	if err != nil {
		t.Fatal(err)
	}
	retryWait = time.Millisecond
	if err := s.Save(Settings{Sources: []string{src}}); err != nil {
		t.Fatal(err)
	}
	return s, src
}

func openStore(t *testing.T, dir string) (string, *store.Store) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return dir, st
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func syncNow(t *testing.T, s *Syncer, full bool) Result {
	t.Helper()
	if !s.Start(full) {
		t.Fatal("not started")
	}
	if !s.Wait(5 * time.Second) {
		t.Fatal("too slow")
	}
	return s.State().Results[0]
}

func snapshot(t *testing.T, dir string) (list []string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		i, _ := e.Info()
		b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		list = append(list, e.Name()+i.ModTime().String()+string(b))
	}
	return
}

func TestCopiesOnlyWhatChanged(t *testing.T) {
	s, src := setup(t)
	before := snapshot(t, src)
	if r := syncNow(t, s, false); !r.OK() || r.Copied != 3 || r.Same != 0 {
		t.Fatalf("first: %+v", r)
	}
	if !slices.Equal(before, snapshot(t, src)) {
		t.Fatal("the source was touched")
	}
	dst := filepath.Join(s.DataDir, "COMPANY69")
	entries, _ := os.ReadDir(dst)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{".sync.json", "ARMAS.DBF", "ARTRN.DBF", "NOTE.FPT"}; !slices.Equal(names, want) {
		t.Fatalf("got %v", names) // ไม่เอาดัชนี และไม่เหลือไฟล์ชั่วคราว
	}
	if r := syncNow(t, s, false); r.Copied != 0 || r.Same != 3 {
		t.Fatalf("second: %+v", r)
	}
	write(t, filepath.Join(src, "ARTRN.DBF"), "SALES") // ขนาดเท่าเดิม เวลาเปลี่ยน
	os.Chtimes(filepath.Join(src, "ARTRN.DBF"), time.Now(), time.Now().Add(time.Second))
	if r := syncNow(t, s, false); r.Copied != 1 {
		t.Fatalf("changed: %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "ARTRN.DBF")); string(b) != "SALES" {
		t.Fatalf("got %s", b)
	}
	os.Remove(filepath.Join(dst, "ARMAS.DBF")) // หายไปจาก data ต้องได้กลับมา
	if r := syncNow(t, s, false); r.Copied != 1 {
		t.Fatalf("missing: %+v", r)
	}
	if r := syncNow(t, s, true); r.Copied != 3 {
		t.Fatalf("full: %+v", r)
	}
}

func TestFailureKeepsOldDataAndSaysWhy(t *testing.T) {
	s, src := setup(t)
	ok := syncNow(t, s, false)
	os.Rename(src, src+"-off")
	r := syncNow(t, s, false)
	if r.OK() || !strings.Contains(r.Problem, "เปิดโฟลเดอร์ไม่ได้") || !r.OKAt.Equal(ok.OKAt) {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(s.DataDir, "COMPANY69", "ARTRN.DBF")); err != nil {
		t.Fatal("old data was lost")
	}
	again, err := New(s.DataDir, s.store) // เปิดโปรแกรมใหม่ยังจำได้
	if err != nil || len(again.State().Results) != 1 || again.Settings().Sources[0] != src {
		t.Fatalf("%+v %v", again.State(), err)
	}
}

func TestCheckSource(t *testing.T) {
	s, src := setup(t)
	if err := CheckSource(src, s.DataDir); err != nil {
		t.Error(err)
	}
	if err := CheckSource(filepath.Dir(src), s.DataDir); err == nil || !strings.Contains(err.Error(), "COMPANY69") {
		t.Error(err)
	}
	os.MkdirAll(filepath.Join(s.DataDir, "X69"), 0o755)
	write(t, filepath.Join(s.DataDir, "X69", "ARTRN.DBF"), "x")
	if err := CheckSource(filepath.Join(s.DataDir, "X69"), s.DataDir); err == nil || !strings.Contains(err.Error(), "ซ้อนกัน") {
		t.Error(err) // ห้ามใช้ data ของตัวเองเป็นต้นทาง
	}
	for _, bad := range []string{"COMPANY69", "/", filepath.Join(src, "nope")} {
		if CheckSource(bad, s.DataDir) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestDuplicateNames(t *testing.T) {
	s, src := setup(t)
	other := filepath.Join(filepath.Dir(filepath.Dir(src)), "server2", "company69")
	os.MkdirAll(other, 0o755)
	write(t, filepath.Join(other, "ARTRN.DBF"), "other")
	s.Save(Settings{Sources: []string{src, other}})
	syncNow(t, s, false)
	if r := s.State().Results; !r[0].OK() || !strings.Contains(r[1].Problem, "ซ้ำ") {
		t.Fatalf("%+v", r)
	}
}

func TestText(t *testing.T) {
	got := CleanSources(" \"\\\\SERVER\\EXPRESS\\DATA\\COMPANY69\\\" \r\n\n/Volumes/DATA/ACC69/\n/Volumes/DATA/ACC69\n")
	if want := []string{`\\SERVER\EXPRESS\DATA\COMPANY69`, "/Volumes/DATA/ACC69"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	home, _ := os.UserHomeDir()
	got = CleanSources("~/DATA/COMPANY69/\n~\\DATA\n" + `"C:\DATA\COMPANY69"`)
	if want := []string{filepath.Join(home, "DATA", "COMPANY69"), filepath.Join(home, "DATA"), `C:\DATA\COMPANY69`}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	for in, want := range map[string]string{`\\SERVER\EXPRESS\DATA\COMPANY69`: "COMPANY69", `C:\EXPRESS\ACC69`: "ACC69", "/Volumes/X/ACC69": "ACC69", `C:\`: "", `/a/..`: ""} {
		if FolderName(in) != want {
			t.Errorf("%s -> %s", in, FolderName(in))
		}
	}
	times, err := ParseTimes("12.30, 6:30 06:30")
	if err != nil || !slices.Equal(times, []string{"06:30", "12:30"}) {
		t.Error(times, err)
	}
	if _, err := ParseTimes("25:00"); err == nil {
		t.Error("25:00 accepted")
	}
}

func TestDue(t *testing.T) {
	at := func(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, time.Local) }
	cases := []struct {
		name      string
		set       Settings
		last, now time.Time
		want      bool
	}{
		{"off", Settings{}, time.Time{}, at(24, 9, 0), false},
		{"interval not yet", Settings{EveryMinutes: 30}, at(24, 9, 0), at(24, 9, 29), false},
		{"interval", Settings{EveryMinutes: 30}, at(24, 9, 0), at(24, 9, 30), true},
		{"before time", Settings{Times: []string{"12:30"}}, at(23, 13, 0), at(24, 12, 29), false},
		{"at time", Settings{Times: []string{"12:30"}}, at(23, 13, 0), at(24, 12, 30), true},
		{"done today", Settings{Times: []string{"12:30"}}, at(24, 12, 30), at(24, 18, 0), false},
		{"was closed yesterday", Settings{Times: []string{"12:30"}}, at(23, 9, 0), at(24, 8, 0), true},
		{"never", Settings{Times: []string{"12:30"}}, time.Time{}, at(24, 8, 0), true},
	}
	for _, c := range cases {
		if got := Due(c.set, c.last, c.now); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// ตอนเพิ่งเข้าระบบ ไดรฟ์เครือข่ายอาจยังต่อไม่เสร็จ ต้องลองใหม่เองเร็ว ๆ และข้อมูลเดิมต้องไม่หาย
func TestDriveNotReadyAtLogin(t *testing.T) {
	s, src := setup(t)
	if !s.Start(false) || !s.Wait(5*time.Second) || !s.State().Results[0].OK() {
		t.Fatal("first sync", s.State())
	}
	okAt := s.State().Results[0].OKAt
	if err := os.Rename(src, src+"-away"); err != nil {
		t.Fatal(err)
	}
	s.Start(false)
	s.Wait(5 * time.Second)
	if r := s.State().Results[0]; r.OK() || !r.OKAt.Equal(okAt) {
		t.Errorf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(s.DataDir, "COMPANY69", "ARTRN.DBF")); err != nil {
		t.Error("lost the old copy:", err)
	}
	if a, b := retryWaitAfterFailure(0), retryWaitAfterFailure(time.Hour); a != time.Minute || b != 10*time.Minute {
		t.Error(a, b)
	}

	// ไดรฟ์กลับมา: Loop ต้อง sync เองเมื่อครบเวลารอ (นาฬิกาในเทสต์เดินไป 2 นาที)
	if err := os.Rename(src+"-away", src); err != nil {
		t.Fatal(err)
	}
	set := s.Settings()
	set.EveryMinutes = 60
	if err := s.Save(set); err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Loop(ctx); close(done) }()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && !s.State().Results[0].OK(); {
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	<-done
	s.Wait(5 * time.Second)
	if !s.State().Results[0].OK() {
		t.Error("did not retry", s.State())
	}
}
