package main

import (
	"context"

	"expressstarter/internal/express"
	"expressstarter/internal/syncer"
)

// tray คือสิ่งที่ไอคอนใน System Tray ใช้ (มีเฉพาะ Windows ดู tray_windows.go)
type tray struct {
	ctx  context.Context // จบเมื่อสั่งปิดโปรแกรม
	open func()          // เปิดหน้าจอ
	sync *syncer.Syncer
	quit func()
}

// syncNow สั่ง sync ถ้ายังไม่ได้ตั้งโฟลเดอร์ต้นทาง เปิดหน้าจอให้ไปตั้งก่อน
func (t tray) syncNow() {
	if len(t.sync.Settings().Sources) == 0 {
		t.open()
		return
	}
	t.sync.Start(false)
}

// trayStatus คือข้อความสถานะสั้น ๆ ที่ไอคอน
func trayStatus(st syncer.State) string {
	if st.Running {
		return "กำลัง sync…"
	}
	if len(st.Results) == 0 {
		return "ยังไม่เคย sync"
	}
	for _, r := range st.Results {
		if !r.OK() {
			return "sync ล่าสุดไม่ครบ เปิดหน้าจอเพื่อดูสาเหตุ"
		}
	}
	at := st.FinishedAt.Local()
	return "sync ล่าสุด " + express.ThaiDate(at) + at.Format(" 15:04")
}
