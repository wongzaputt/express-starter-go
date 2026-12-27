// สร้างไฟล์โปรแกรมลงโฟลเดอร์ dist (ใช้ได้ทั้ง Windows และ Mac)
//
//	go run ./tools/build         สร้างของเครื่องที่ใช้อยู่
//	go run ./tools/build -all    สร้างครบ Windows, Mac ชิป Apple และ Mac ชิป Intel
//	go run ./tools/build -installer  สร้างตัวติดตั้งของ Windows (ต้องมี Inno Setup 7)
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"expressstarter/internal/app"
)

func main() {
	all := flag.Bool("all", false, "สร้างของทุกระบบ")
	installer := flag.Bool("installer", false, "สร้างตัวติดตั้งของ Windows ด้วย Inno Setup 7")
	flag.Parse()
	iscc := ""
	if *installer {
		iscc = findInno()
		if app.Name == "ExpressStarter" {
			fmt.Println("คำเตือน: ยังใช้ชื่อเริ่มต้น ExpressStarter อยู่ ให้เปลี่ยน Name และ Title ใน internal/app/app.go ก่อนแจก ไม่เช่นนั้นอาจติดตั้งทับโปรแกรมของคนอื่น")
		}
	}

	fmt.Println("กำลังรันเทสต์…")
	run(nil, "test", "./...")

	type target struct{ os, arch, file string }
	targets := []target{{runtime.GOOS, runtime.GOARCH, app.Name}}
	if runtime.GOOS == "windows" {
		targets[0].file += ".exe"
	}
	if *installer { // แบบ amd64 ใช้ได้ทั้งเครื่อง Intel/AMD และ ARM (Windows 11)
		targets = []target{{"windows", "amd64", app.Name + ".exe"}}
	}
	if *all {
		targets = []target{
			{"windows", "amd64", app.Name + ".exe"},
			{"darwin", "arm64", app.Name + "-mac-apple"},
			{"darwin", "amd64", app.Name + "-mac-intel"},
		}
	}
	for _, t := range targets {
		out := filepath.Join("dist", t.file)
		flags := "-s -w"
		if t.os == "windows" {
			flags += " -H windowsgui" // ไม่มีหน้าต่างดำ ใช้ไอคอนที่ System Tray แทน
		}
		run([]string{"GOOS=" + t.os, "GOARCH=" + t.arch, "CGO_ENABLED=0"}, "build", "-trimpath", "-ldflags="+flags, "-o", out, ".")
		fmt.Println("สร้างแล้ว:", out)
	}
	if *installer {
		command(nil, iscc, "/Qp", "/DAppName="+app.Name, "/DAppTitle="+app.Title, "/DAppVersion="+app.Version, filepath.Join("installer", "setup.iss"))
		fmt.Println("สร้างแล้ว:", filepath.Join("dist", app.Name+"-Setup.exe"))
	}
}

// findInno หาโปรแกรม ISCC.exe ของ Inno Setup 7
func findInno() string {
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")} {
		p := filepath.Join(root, "Inno Setup 7", "ISCC.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("ISCC"); err == nil {
		return p
	}
	fmt.Println("ไม่พบ Inno Setup 7 ติดตั้งจาก jrsoftware.org ก่อน (ใช้ได้เฉพาะ Windows)")
	os.Exit(1)
	return ""
}

func run(env []string, args ...string) { command(env, "go", args...) }

func command(env []string, name string, args ...string) {
	c := exec.Command(name, args...)
	c.Env = append(os.Environ(), env...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		fmt.Println("ไม่สำเร็จ:", err)
		os.Exit(1)
	}
}
