package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"expressstarter/internal/app"
	"expressstarter/internal/syncer"
)

func TestDataFolder(t *testing.T) {
	dir, other, project := t.TempDir(), t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(project, "go.mod"), nil, 0o644)
	for wd, want := range map[string]string{other: dir, "": dir, project: project} {
		if got, err := dataFor(dir, wd); err != nil || got != filepath.Join(want, "data") {
			t.Error(wd, got, err)
		}
	}
	// ลงด้วยตัวติดตั้ง: ใช้ที่เก็บของตัวเองเสมอ แม้สั่งเปิดจากโฟลเดอร์โปรเจกต์
	os.WriteFile(filepath.Join(dir, installedFile), nil, 0o644)
	for _, wd := range []string{other, project} {
		got, err := dataFor(dir, wd)
		if err != nil || strings.HasPrefix(got, dir) || strings.HasPrefix(got, wd) || !strings.HasSuffix(got, filepath.Join(app.Name, "data")) {
			t.Error(got, err)
		}
	}
}

func TestTrayStatus(t *testing.T) {
	at := time.Date(2026, 12, 19, 8, 5, 0, 0, time.Local)
	ok, bad := syncer.Result{Folder: "A"}, syncer.Result{Folder: "B", Problem: "x"}
	for want, st := range map[string]syncer.State{
		"กำลัง sync":                   {Running: true, Results: []syncer.Result{bad}},
		"ยังไม่เคย":                    {},
		"ไม่ครบ":                       {FinishedAt: at, Results: []syncer.Result{ok, bad}},
		"sync ล่าสุด 19/12/2569 08:05": {FinishedAt: at, Results: []syncer.Result{ok}},
	} {
		if got := trayStatus(st); !strings.Contains(got, want) {
			t.Errorf("%q want %q", got, want)
		}
	}
}
