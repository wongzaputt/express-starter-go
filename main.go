// โปรแกรมอ่านข้อมูล Express ทำงานในเครื่องนี้เครื่องเดียว หน้าจอเปิดในเบราว์เซอร์
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"expressstarter/internal/app"
	"expressstarter/internal/store"
	"expressstarter/internal/syncer"
	"expressstarter/internal/web"
)

func main() {
	background := flag.Bool("background", false, "เปิดเงียบ ๆ ไม่เปิดเบราว์เซอร์ (ใช้ตอนเข้าระบบ)")
	quit := flag.Bool("quit", false, "ปิดโปรแกรมที่เปิดอยู่ (ตัวติดตั้งใช้ก่อนอัปเดตหรือถอน)")
	flag.Parse()
	dataDir, err := dataFolder()
	if err == nil {
		if *quit {
			quitRunning(dataDir)
			return
		}
		err = run(dataDir, *background)
	}
	if err != nil {
		showError("เปิดโปรแกรมไม่ได้: " + err.Error())
		os.Exit(1)
	}
}

func run(dataDir string, background bool) error {
	listener, host, running := listen(dataDir)
	if running { // เปิดโปรแกรมนี้อยู่แล้ว: แค่เปิดหน้าจอเดิม
		if !background {
			openBrowser("http://" + host)
		}
		return nil
	}
	if listener == nil {
		return errors.New("พอร์ตไม่ว่าง ลองปิดโปรแกรมอื่นหรือเริ่มเครื่องใหม่")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	db, err := store.Open(filepath.Join(dataDir, "app.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	sy, err := syncer.New(dataDir, db)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv, err := web.New(sy, stop)
	if err != nil {
		return err
	}
	go sy.Loop(ctx)

	h := &http.Server{Handler: srv.Handler(host), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sy.Wait(5 * time.Second)
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		h.Shutdown(c)
	}()

	url := "http://" + host
	fmt.Printf("%s ทำงานอยู่ที่ %s\nข้อมูลอยู่ที่ %s\n\nปิดหน้าต่างนี้หรือกด Ctrl+C = ปิดโปรแกรม (การ sync อัตโนมัติจะหยุดด้วย)\n", app.Title, url, dataDir)
	served := make(chan error, 1)
	go func() {
		served <- h.Serve(listener)
		stop()
	}()
	if !background {
		openBrowser(url)
	}
	tray{ctx: ctx, open: func() { openBrowser(url) }, sync: sy, quit: stop}.run()
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// installedFile คือไฟล์ที่ตัวติดตั้งวางไว้ข้างโปรแกรม บอกว่าให้เก็บข้อมูลแยกจากตัวโปรแกรม
const installedFile = "installed.txt"

// dataFolder คือโฟลเดอร์ data
//   - ตอนพัฒนา (go run .): ในโฟลเดอร์โปรเจกต์ เพราะตัวโปรแกรมจริงอยู่ในโฟลเดอร์ชั่วคราว
//   - ลงด้วยตัวติดตั้ง: AppData\Local\<ชื่อโปรแกรม>\data ของผู้ใช้ อัปเดตหรือถอนโปรแกรมแล้วไม่หาย
//   - วางไฟล์โปรแกรมเอง: ข้างตัวโปรแกรม
func dataFolder() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	wd, _ := os.Getwd()
	return dataFor(filepath.Dir(exe), wd)
}

// dataFor เลือกโฟลเดอร์ data จากที่อยู่ของโปรแกรม (dir) และโฟลเดอร์ที่สั่งเปิด (wd)
func dataFor(dir, wd string) (string, error) {
	if _, err := os.Stat(filepath.Join(dir, installedFile)); err == nil { // ตรวจก่อนเสมอ ไม่ว่าสั่งเปิดจากโฟลเดอร์ไหน
		local, err := os.UserCacheDir() // Windows: AppData\Local
		if err != nil {
			return "", err
		}
		return filepath.Join(local, app.Name, "data"), nil
	}
	if _, err := os.Stat(filepath.Join(wd, "go.mod")); wd != "" && err == nil {
		return filepath.Join(wd, "data"), nil
	}
	return filepath.Join(dir, "data"), nil
}

// listen จองพอร์ตในเครื่องนี้เท่านั้น (127.0.0.1 เครื่องอื่นในเครือข่ายเข้าไม่ได้)
// running = พบโปรแกรมนี้ที่ใช้ data ชุดเดียวกันเปิดอยู่แล้ว
func listen(dataDir string) (l net.Listener, host string, running bool) {
	for port := app.Port; port < app.Port+20; port++ {
		host = fmt.Sprintf("127.0.0.1:%d", port)
		if l, err := net.Listen("tcp", host); err == nil {
			return l, host, false
		}
		if sameProgram(host, dataDir) {
			return nil, host, true
		}
	}
	return nil, "", false
}

func sameProgram(host, dataDir string) bool {
	c := http.Client{Timeout: time.Second}
	res, err := c.Get("http://" + host + "/api/status")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var v struct{ App, Data string }
	return json.NewDecoder(res.Body).Decode(&v) == nil && v.App == app.Name && v.Data == dataDir
}

// quitRunning ปิดโปรแกรมที่ใช้ data ชุดเดียวกัน แล้วรอจนปิดเสร็จ
func quitRunning(dataDir string) {
	var wait sync.WaitGroup
	for port := app.Port; port < app.Port+20; port++ {
		wait.Go(func() {
			host := fmt.Sprintf("127.0.0.1:%d", port)
			if !sameProgram(host, dataDir) {
				return
			}
			req, err := http.NewRequest("POST", "http://"+host+"/quit", nil)
			if err != nil {
				return
			}
			req.Header.Set("Origin", "http://"+host)
			c := http.Client{Timeout: 5 * time.Second}
			if res, err := c.Do(req); err == nil {
				res.Body.Close()
			}
			for end := time.Now().Add(15 * time.Second); time.Now().Before(end) && sameProgram(host, dataDir); {
				time.Sleep(200 * time.Millisecond)
			}
			time.Sleep(time.Second) // หน้าจอปิดก่อนตัวโปรแกรมเล็กน้อย
		})
	}
	wait.Wait()
}

func openBrowser(url string) {
	if os.Getenv("NO_BROWSER") != "" {
		return
	}
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		c = exec.Command("open", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	if err := c.Start(); err != nil {
		fmt.Println("เปิดเบราว์เซอร์เองไม่ได้ ให้เปิด", url)
	}
}
