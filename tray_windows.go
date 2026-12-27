package main

import (
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"

	"expressstarter/internal/app"
)

// run แสดงไอคอนใน System Tray จนกว่าโปรแกรมจะปิด ต้องเรียกจาก main เท่านั้น (ข้อกำหนดของ Windows)
func (t tray) run() {
	systray.Run(t.ready, nil)
	t.quit() // Windows สั่งปิดไอคอนเอง เช่น ตอนออกจากระบบ
}

func (t tray) ready() {
	systray.SetIcon(app.Icon)
	systray.SetOnTapped(t.open) // คลิกซ้าย = เปิดหน้าจอ คลิกขวา = เมนู
	status := systray.AddMenuItem("", "")
	status.Disable()
	systray.AddSeparator()
	open := systray.AddMenuItem("เปิดหน้าจอ", "")
	sync := systray.AddMenuItem("Sync ตอนนี้", "")
	systray.AddSeparator()
	quit := systray.AddMenuItem("ปิดโปรแกรม", "")

	go func() {
		shown := ""
		for {
			if s := trayStatus(t.sync.State()); s != shown {
				shown = s
				status.SetTitle(s)
				systray.SetTooltip(app.Title + "\n" + s)
			}
			select {
			case <-open.ClickedCh:
				t.open()
			case <-sync.ClickedCh:
				t.syncNow()
			case <-quit.ClickedCh:
				t.quit()
			case <-t.ctx.Done():
				systray.Quit()
				return
			case <-time.After(time.Second):
			}
		}
	}()
}

// showError แสดงกล่องข้อความ เพราะโปรแกรมที่สร้างด้วย tools/build ไม่มีหน้าต่างดำให้พิมพ์
func showError(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(app.Title)
	windows.MessageBox(0, t, c, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}
