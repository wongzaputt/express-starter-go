//go:build !windows

package main

import "fmt"

// run: Mac ไม่มีไอคอน (ต้องใช้ CGO) ใช้หน้าต่าง Terminal เหมือนเดิม
func (t tray) run() { <-t.ctx.Done() }

func showError(text string) {
	fmt.Println("\n" + text)
	fmt.Println("กด Enter เพื่อปิด")
	fmt.Scanln()
}
