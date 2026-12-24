// Package syncer คัดลอกข้อมูล Express จากต้นทาง (เช่นเครื่อง server) มาไว้ในโฟลเดอร์ data ของโปรแกรม
//
// กฎเหล็ก: ต้นทางถูกเปิด "อ่าน" เท่านั้น ไม่มีคำสั่งเขียน ลบ หรือเปลี่ยนชื่ออะไรที่ต้นทาง
package syncer

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Settings คือค่าที่ผู้ใช้ตั้ง เก็บในฐานข้อมูล data/app.db
type Settings struct {
	Sources      []string `json:"sources"`      // โฟลเดอร์ต้นทาง บริษัทละปี เช่น \\SERVER\EXPRESS\DATA\COMPANY69
	EveryMinutes int      `json:"everyMinutes"` // sync ทุกกี่นาที (0 = ไม่ใช้)
	Times        []string `json:"times"`        // sync ตามเวลา เช่น ["06:30", "12:30"]
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("ไฟล์ %s เสีย: %w", path, err)
	}
	return nil
}

// writeJSON เขียนไฟล์ชั่วคราวก่อนแล้วเปลี่ยนชื่อ ไฟดับกลางคันไฟล์เดิมไม่เสีย
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// CleanSources จัดรายการที่ผู้ใช้พิมพ์ บรรทัดละโฟลเดอร์ (ตัดช่องว่าง เครื่องหมายคำพูด และรายการซ้ำ)
// ~/DATA/COMPANY69 = โฟลเดอร์ DATA ในโฟลเดอร์ผู้ใช้ เก็บเป็นที่อยู่เต็ม
func CleanSources(text string) []string {
	var list []string
	for line := range strings.Lines(text) {
		line = strings.Trim(strings.TrimSpace(line), `"'`)
		if strings.HasPrefix(line, "~/") || strings.HasPrefix(line, `~\`) {
			if home, err := os.UserHomeDir(); err == nil {
				line = filepath.Join(home, line[2:])
			}
		}
		if len(line) > 3 {
			line = strings.TrimRight(line, `/\`)
		}
		if line != "" && !slices.Contains(list, line) {
			list = append(list, line)
		}
	}
	return list
}

// ParseTimes อ่านเวลา เช่น "06:30, 12.30" คืนแบบ HH:MM เรียงตามเวลา
func ParseTimes(text string) ([]string, error) {
	var list []string
	for _, s := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\n' || r == '\r' }) {
		t, err := time.Parse("15:4", strings.Replace(s, ".", ":", 1))
		if err != nil {
			return nil, fmt.Errorf("เวลา %q ไม่ถูกต้อง ใช้แบบ 06:30", s)
		}
		if v := t.Format("15:04"); !slices.Contains(list, v) {
			list = append(list, v)
		}
	}
	slices.Sort(list)
	return list, nil
}

// FolderName คือชื่อโฟลเดอร์ปลายทาง เช่น \\SERVER\EXPRESS\DATA\COMPANY69 → COMPANY69
func FolderName(source string) string {
	parts := strings.FieldsFunc(source, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) == 0 {
		return ""
	}
	name := parts[len(parts)-1]
	if name == "." || name == ".." || strings.HasSuffix(name, ":") {
		return ""
	}
	return name
}

// CheckSource ตรวจว่าใช้เป็นต้นทางได้ คืนข้อความภาษาไทยที่บอกวิธีแก้
func CheckSource(source, dataDir string) error {
	if runtime.GOOS != "windows" && (strings.HasPrefix(source, `\\`) || len(source) > 1 && source[1] == ':') {
		return errors.New(`นี่เป็นที่อยู่แบบ Windows บน Mac ให้เปิด Finder กด ⌘K ใส่ smb://ชื่อเครื่อง/ชื่อที่แชร์ แล้วใช้ที่อยู่ที่ขึ้นต้นด้วย /Volumes/ แทน`)
	}
	if runtime.GOOS == "windows" && strings.HasPrefix(source, "/") && !strings.HasPrefix(source, "//") {
		return errors.New(`นี่เป็นที่อยู่แบบ Mac บน Windows ให้ใส่แบบ C:\DATA\COMPANY69`)
	}
	if !filepath.IsAbs(source) || FolderName(source) == "" {
		return errors.New(`ต้องเป็นที่อยู่เต็มของโฟลเดอร์ข้อมูลบริษัท เช่น C:\DATA\COMPANY69 (Mac: ~/DATA/COMPANY69)`)
	}
	entries, err := os.ReadDir(source)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("เปิดโฟลเดอร์ไม่ได้ เพราะไม่พบโฟลเดอร์นี้ ตรวจว่าพิมพ์ถูก ถ้าเป็นโฟลเดอร์บนเครื่อง server ตรวจว่าเครื่องนั้นเปิดและต่ออยู่")
	}
	if runtime.GOOS == "darwin" && errors.Is(err, os.ErrPermission) {
		return errors.New("Mac ไม่อนุญาตให้เปิดโฟลเดอร์นี้ เปิด System Settings → Privacy & Security → Files and Folders แล้วอนุญาต Terminal หรือย้ายข้อมูลไปไว้ที่ ~/DATA")
	}
	if err != nil {
		return errors.New("เปิดโฟลเดอร์ไม่ได้ ตรวจว่าพิมพ์ถูก เครื่อง server เปิดอยู่ และเครื่องนี้มีสิทธิ์เข้า")
	}
	src, dst := realPath(source), realPath(dataDir)
	if inside(src, dst) || inside(dst, src) {
		return errors.New("ต้นทางกับโฟลเดอร์ data ของโปรแกรมซ้อนกัน เลือกต้นทางอื่น")
	}
	var children []string
	for _, e := range entries {
		if !e.IsDir() && isData(e.Name()) {
			return nil
		}
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(source, e.Name(), "ARTRN.DBF")); err == nil {
				children = append(children, e.Name())
			}
		}
	}
	if len(children) > 0 {
		return fmt.Errorf("ในนี้มีหลายบริษัทหรือหลายปี ให้ใส่ต่อท้ายจนถึงโฟลเดอร์ที่ต้องการ เช่น %s (ที่พบ: %s)",
			filepath.Join(source, children[len(children)-1]), strings.Join(children, ", "))
	}
	return errors.New("ไม่พบไฟล์ .DBF ในโฟลเดอร์นี้")
}

func realPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		p = a
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}

// inside บอกว่า child คือ parent หรืออยู่ใต้ parent
func inside(child, parent string) bool {
	if runtime.GOOS != "linux" { // Windows และ Mac ไม่แยกตัวพิมพ์เล็กใหญ่
		child, parent = strings.ToLower(child), strings.ToLower(parent)
	}
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
