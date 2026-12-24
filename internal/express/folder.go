package express

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Express สร้างโฟลเดอร์ใหม่ทุกปีบัญชี เช่น COMPANY68, COMPANY69 ใช้ตัวอักษรหน้าเป็นชื่อบริษัท เลขท้ายเป็นปี

// Company คือโฟลเดอร์ข้อมูลหนึ่งบริษัท หนึ่งปี
type Company struct {
	Name   string // COMPANY69
	Dir    string // ที่อยู่เต็ม
	Prefix string // COMPANY
	Year   int    // 69 (-1 = ชื่อโฟลเดอร์ไม่มีปี)
}

var yearFolder = regexp.MustCompile(`^(.*?)(\d{2})$`)

// requiredFiles ต้องมีและไม่ว่าง จึงนับว่าโฟลเดอร์พร้อมใช้ (ปีที่ Express เพิ่งสร้างจะยังไม่ครบ)
var requiredFiles = []string{"ARTRN.DBF", "STMAS.DBF"}

// Companies คือโฟลเดอร์ที่ข้อมูลครบใน dataDir เรียงปีใหม่สุดก่อน
func Companies(dataDir string) ([]Company, error) {
	entries, err := os.ReadDir(dataDir)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var list []Company
	for _, e := range entries {
		c := Company{Name: e.Name(), Dir: filepath.Join(dataDir, e.Name()), Prefix: e.Name(), Year: -1}
		if !complete(c.Dir) {
			continue
		}
		if m := yearFolder.FindStringSubmatch(c.Name); m != nil {
			c.Prefix = m[1]
			c.Year, _ = strconv.Atoi(m[2])
		}
		list = append(list, c)
	}
	// ปีไทย 2 หลัก: หลัง 99 คือ 00 ถ้ามีทั้ง 9x และ 0x ให้ 0x ใหม่กว่า
	wraps := slices.ContainsFunc(list, func(c Company) bool { return c.Year >= 90 }) &&
		slices.ContainsFunc(list, func(c Company) bool { return c.Year >= 0 && c.Year < 10 })
	order := func(c Company) int {
		if wraps && c.Year >= 0 && c.Year < 10 {
			return c.Year + 100
		}
		return c.Year
	}
	slices.SortFunc(list, func(a, b Company) int {
		if d := order(b) - order(a); d != 0 {
			return d
		}
		return strings.Compare(a.Name, b.Name)
	})
	return list, nil
}

func complete(dir string) bool {
	for _, name := range requiredFiles {
		p, err := FindFile(dir, name)
		if err != nil {
			return false
		}
		if info, err := os.Stat(p); err != nil || info.Size() == 0 {
			return false
		}
	}
	return true
}

// FindFile หาไฟล์ในโฟลเดอร์โดยไม่สนตัวพิมพ์เล็กใหญ่
func FindFile(dir, name string) (string, error) {
	p := filepath.Join(dir, name)
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(e.Name(), name) {
			return filepath.Join(dir, e.Name()), nil
		}
	}
	return "", fmt.Errorf("ไม่มีไฟล์ %s ใน %s", name, dir)
}

// Open เปิดตารางของบริษัทนี้ เช่น c.Open("ARMAS")
func (c Company) Open(table string) (*Table, error) {
	p, err := FindFile(c.Dir, table+".DBF")
	if err != nil {
		return nil, err
	}
	return Open(p)
}

// Tables คือชื่อตารางทั้งหมดของบริษัท (ไม่มี .DBF ต่อท้าย)
func (c Company) Tables() ([]string, error) {
	entries, err := os.ReadDir(c.Dir)
	if err != nil {
		return nil, err
	}
	var list []string
	for _, e := range entries {
		if up := strings.ToUpper(e.Name()); !e.IsDir() && strings.HasSuffix(up, ".DBF") && !strings.HasPrefix(up, ".") {
			list = append(list, strings.TrimSuffix(up, ".DBF"))
		}
	}
	slices.Sort(list)
	return list, nil
}
