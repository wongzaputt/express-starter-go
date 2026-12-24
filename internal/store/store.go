// Package store เก็บข้อมูลของโปรแกรมเราเองใน SQLite (data/app.db)
// เช่น ค่าตั้ง สถานะการ sync และสิ่งที่ผู้ใช้จดเพิ่ม ไม่เกี่ยวกับไฟล์ .DBF ของ Express
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	_ "modernc.org/sqlite" // SQLite ที่เขียนด้วย Go ล้วน ใช้ได้ทั้ง Windows และ Mac
)

// migrations คือคำสั่งสร้างตาราง ทำงานตามลำดับครั้งละหนึ่งรอบต่อเครื่อง
// ต้องการตารางใหม่หรือช่องใหม่: เพิ่มข้อความต่อท้ายเท่านั้น ห้ามแก้ของเดิม
var migrations = []string{
	`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
}

type Store struct{ DB *sql.DB }

func Open(path string) (*Store, error) {
	q := url.Values{"_pragma": {"journal_mode(WAL)", "busy_timeout(5000)", "foreign_keys(ON)"}}
	u := url.URL{Scheme: "file", Opaque: (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath(), RawQuery: q.Encode()}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // ใช้คนเดียว connection เดียวพอ และไม่มีปัญหา database is locked
	s := &Store{db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("เปิดฐานข้อมูล %s ไม่ได้: %w", path, err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.DB.Close() }

func (s *Store) migrate() error {
	var done int
	if err := s.DB.QueryRow(`PRAGMA user_version`).Scan(&done); err != nil {
		return err
	}
	for i := done; i < len(migrations); i++ {
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		_, err = tx.Exec(migrations[i])
		if err == nil {
			_, err = tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1))
		}
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Load อ่านค่าตั้งชื่อ key ลงใน v ถ้ายังไม่เคยบันทึก v จะไม่เปลี่ยน
func (s *Store) Load(key string, v any) error {
	var text string
	err := s.DB.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	return json.Unmarshal([]byte(text), v)
}

// Save บันทึกค่าตั้งชื่อ key
func (s *Store) Save(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`INSERT INTO settings VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, string(b))
	return err
}
