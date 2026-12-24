package web

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"expressstarter/internal/sample"
	"expressstarter/internal/store"
	"expressstarter/internal/syncer"
)

func setup(t *testing.T) (string, *syncer.Syncer, string) {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join(root, "server", "DEMO69")
	os.MkdirAll(filepath.Dir(src), 0o755)
	if err := sample.Write(src, time.Now()); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(root, "ข้อมูล data #1")
	os.MkdirAll(data, 0o755)
	st, err := store.Open(filepath.Join(data, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := os.Stat(filepath.Join(data, "app.db")); err != nil {
		t.Fatal(err) // ชื่อโฟลเดอร์ภาษาไทยและมี # ต้องใช้ได้
	}
	sy, err := syncer.New(data, st)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(sy, func() {})
	if err != nil {
		t.Fatal(err)
	}
	var h http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	h = s.Handler(strings.TrimPrefix(srv.URL, "http://"))
	return srv.URL, sy, src
}

func body(t *testing.T, res *http.Response, err error, code int, want ...string) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != code {
		t.Fatalf("%s: %d\n%s", res.Request.URL, res.StatusCode, b)
	}
	for _, w := range want {
		if !strings.Contains(string(b), w) {
			t.Errorf("%s: missing %q", res.Request.URL, w)
		}
	}
	return string(b)
}

func get(t *testing.T, u string, code int, want ...string) string {
	t.Helper()
	res, err := http.Get(u)
	return body(t, res, err, code, want...)
}

func post(t *testing.T, base, path, origin string, v url.Values, code int, want ...string) string {
	t.Helper()
	req, _ := http.NewRequest("POST", base+path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", origin)
	res, err := http.DefaultClient.Do(req)
	return body(t, res, err, code, want...)
}

func TestFromSettingsToReports(t *testing.T) {
	u, sy, src := setup(t)
	get(t, u, 200, "ยังไม่มีข้อมูล")
	get(t, u+"/tables", 200, "ยังไม่มีข้อมูลในโปรแกรม")
	get(t, u+"/bank", 200, "ยังไม่มีข้อมูลในโปรแกรม")

	post(t, u, "/settings", u, url.Values{"sources": {filepath.Dir(src)}, "times": {"99:00"}}, 200, "ยังไม่ได้บันทึก", "DEMO69", "99:00")
	if len(sy.Settings().Sources) != 0 {
		t.Fatal("saved a bad source")
	}
	post(t, u, "/settings", u, url.Values{"sources": {src}, "every": {"30"}, "times": {"6.30"}}, 200)
	if !sy.Wait(5 * time.Second) {
		t.Fatal("slow")
	}
	if set := sy.Settings(); set.EveryMinutes != 30 || set.Times[0] != "06:30" {
		t.Error(set)
	}
	get(t, u, 200, "คัดลอก 5 ไฟล์", "DEMO69")
	get(t, u+"/tables?t=ARMAS", 200, "พบ 5 แถว", "ร้านสวนสมบูรณ์", "5,000.00")
	get(t, u+"/tables?t=ARMAS&q="+url.QueryEscape("ใจดี"), 200, "พบ 1 แถว")
	get(t, u+"/tables?t=ARMAS&q=10000", 200, "พบ 1 แถว")
	get(t, u+"/tables?t=..%2F..%2Fsettings", 200, "เลือกตารางที่ต้องการดู")
	get(t, u+"/bank?a=02&from=2020-01-01&to=2100-01-01", 200, "โอนจากบัญชี 01", "2,500.00")
	get(t, u+"/bank?from=2020-01-01&to=2100-01-01", 200, "9 รายการ", "10,362.84", "6,730.00", "รอผ่าน 1 รายการ")

	x := get(t, u+"/bank.xlsx?from=2020-01-01&to=2100-01-01", 200)
	z, err := zip.NewReader(bytes.NewReader([]byte(x)), int64(len(x)))
	if err != nil {
		t.Fatal(err)
	}
	f, _ := z.Open("xl/worksheets/sheet1.xml")
	b, _ := io.ReadAll(f)
	if n := strings.Count(string(b), "<row>"); n != 10 || !strings.Contains(string(b), "<v>3250.5000</v>") {
		t.Error(n)
	}
	get(t, u+"/tables.xlsx?t=ARTRN", 200)

	os.WriteFile(filepath.Join(sy.DataDir, "DEMO69", "ARMAS.DBF"), []byte("broken"), 0o644)
	get(t, u+"/tables?t=ARMAS", 500, "คัดลอกข้อความด้านล่าง", "ARMAS.DBF")
}

func TestOtherSitesCannotUseTheProgram(t *testing.T) {
	u, sy, src := setup(t)
	post(t, u, "/settings", "https://evil.example", url.Values{"sources": {src}}, 403)
	post(t, u, "/quit", "", nil, 403)
	if len(sy.Settings().Sources) != 0 {
		t.Error("changed from another site")
	}
	req, _ := http.NewRequest("GET", u+"/tables", nil)
	req.Host = "evil.example:80" // DNS rebinding
	res, err := http.DefaultClient.Do(req)
	body(t, res, err, 403)
}

// ในห้องอบรมใช้ข้อมูลที่คัดลอกมาไว้ในเครื่อง ใส่แบบ ~/DATA/... ได้
func TestSyncFromHomeFolder(t *testing.T) {
	u, sy, src := setup(t)
	home := filepath.Dir(filepath.Dir(src))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	post(t, u, "/settings", u, url.Values{"sources": {"~/server/DEMO69"}}, 200)
	if !sy.Wait(5 * time.Second) {
		t.Fatal("slow")
	}
	get(t, u, 200, "คัดลอก 5 ไฟล์", src)
	if _, err := os.Stat(filepath.Join(sy.DataDir, "DEMO69", "ARMAS.DBF")); err != nil {
		t.Error(err)
	}
}
