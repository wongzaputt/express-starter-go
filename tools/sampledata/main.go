// สร้างข้อมูลสมมติไว้ลองโปรแกรม: go run ./tools/sampledata
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"expressstarter/internal/sample"
)

func main() {
	now := time.Now()
	dir := filepath.Join("data", fmt.Sprintf("DEMO%02d", (now.Year()+543)%100))
	if err := sample.Write(dir, now); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println("สร้างข้อมูลตัวอย่างแล้วที่", dir)
}
