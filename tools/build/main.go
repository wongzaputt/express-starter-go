// สร้างไฟล์โปรแกรมลงโฟลเดอร์ dist (ใช้ได้ทั้ง Windows และ Mac)
//
//	go run ./tools/build         สร้างของเครื่องที่ใช้อยู่
//	go run ./tools/build -all    สร้างครบ Windows, Mac ชิป Apple และ Mac ชิป Intel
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
	flag.Parse()

	fmt.Println("กำลังรันเทสต์…")
	run(nil, "test", "./...")

	type target struct{ os, arch, file string }
	targets := []target{{runtime.GOOS, runtime.GOARCH, app.Name}}
	if runtime.GOOS == "windows" {
		targets[0].file += ".exe"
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
		run([]string{"GOOS=" + t.os, "GOARCH=" + t.arch, "CGO_ENABLED=0"}, "build", "-trimpath", "-ldflags=-s -w", "-o", out, ".")
		fmt.Println("สร้างแล้ว:", out)
	}
}

func run(env []string, args ...string) {
	c := exec.Command("go", args...)
	c.Env = append(os.Environ(), env...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		fmt.Println("ไม่สำเร็จ:", err)
		os.Exit(1)
	}
}
