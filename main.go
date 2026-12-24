// โปรแกรมอ่านข้อมูล Express ทำงานในเครื่องนี้เครื่องเดียว หน้าจอเปิดในเบราว์เซอร์
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"expressstarter/internal/app"
	"expressstarter/internal/store"
	"expressstarter/internal/syncer"
	"expressstarter/internal/web"
)

func main() {
	if err := run(); err != nil {
		fmt.Println("\nเปิดโปรแกรมไม่ได้:", err)
		fmt.Println("กด Enter เพื่อปิด")
		fmt.Scanln()
		os.Exit(1)
	}
}

func run() error {
	dataDir, err := dataFolder()
	if err != nil {
		return err
	}
	listener, host, running := listen(dataDir)
	if running { // เปิดโปรแกรมนี้อยู่แล้ว: แค่เปิดหน้าจอเดิม
		openBrowser("http://" + host)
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
	sync, err := syncer.New(dataDir, db)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv, err := web.New(sync, stop)
	if err != nil {
		return err
	}
	go sync.Loop(ctx)

	h := &http.Server{Handler: srv.Handler(host), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sync.Wait(5 * time.Second)
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		h.Shutdown(c)
	}()

	url := "http://" + host
	fmt.Printf("%s ทำงานอยู่ที่ %s\nข้อมูลอยู่ที่ %s\n\nปิดหน้าต่างนี้ = ปิดโปรแกรม (การ sync อัตโนมัติจะหยุดด้วย)\n", app.Title, url, dataDir)
	openBrowser(url)
	if err := h.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// dataFolder คือโฟลเดอร์ data ข้างตัวโปรแกรม
// ตอนพัฒนา (go run .) ใช้ data ในโฟลเดอร์โปรเจกต์ เพราะตัวโปรแกรมจริงอยู่ในโฟลเดอร์ชั่วคราว
func dataFolder() (string, error) {
	if wd, err := os.Getwd(); err == nil {
		if _, err := os.Stat(filepath.Join(wd, "go.mod")); err == nil {
			return filepath.Join(wd, "data"), nil
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Join(filepath.Dir(exe), "data"), nil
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
