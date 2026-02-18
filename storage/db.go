package storage

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"go.etcd.io/bbolt"
)

// Buckets
const (
	BucketConfig    = "Config"
	BucketLogs      = "Logs"
	BucketSchedules = "Schedules"
)

// Keys
const (
	KeySettings = "app_settings"
)

// Models

type Settings struct {
	ID                 uint      `json:"ID"`
	Mode               string    `json:"Mode"` // standalone / remote
	ApiKey             string    `json:"ApiKey"`
	ServerPort         string    `json:"ServerPort"`         // default: 9000
	Theme              string    `json:"Theme"`              // light / dark
	RetentionCount     int       `json:"RetentionCount"`     // number of backup copies to keep per VM
	Archiver           string    `json:"Archiver"`           // zip / 7z / zstd
	CompressionLevel   int       `json:"CompressionLevel"`   // 0-9 (0=store, 1=fastest, 5=normal, 9=ultra)
	TelegramBotToken   string    `json:"TelegramBotToken"`   // Telegram bot token
	TelegramChatID     string    `json:"TelegramChatID"`     // Telegram chat ID
	TelegramEnabled    bool      `json:"TelegramEnabled"`    // enable TG notifications
	TelegramOnlyErrors bool      `json:"TelegramOnlyErrors"` // true = only errors, false = all events
	LogRetentionCount  int       `json:"LogRetentionCount"`  // max log entries to keep (0 = 1000)
	S3Enabled          bool      `json:"S3Enabled"`
	S3Endpoint         string    `json:"S3Endpoint"` // https://s3.amazonaws.com or https://storage.yandexcloud.net
	S3Region           string    `json:"S3Region"`   // us-east-1, ru-central1, etc.
	S3Bucket           string    `json:"S3Bucket"`
	S3AccessKey        string    `json:"S3AccessKey"`
	S3SecretKey        string    `json:"S3SecretKey"`
	S3Prefix           string    `json:"S3Prefix"`         // optional folder prefix in bucket
	S3RetentionCount   int       `json:"S3RetentionCount"` // max archives to keep on S3 per VM prefix (0 = unlimited)
	BackupPath         string    `json:"BackupPath"`       // default backup directory for listing/restoring
	SMBEnabled         bool      `json:"SMBEnabled"`       // enable SMB/network share upload
	SMBPath            string    `json:"SMBPath"`          // UNC path e.g. \\192.168.1.100\backups
	SMBUser            string    `json:"SMBUser"`          // optional domain\user
	SMBPassword        string    `json:"SMBPassword"`      // optional password
	WebDAVEnabled      bool      `json:"WebDAVEnabled"`    // enable WebDAV upload
	WebDAVURL          string    `json:"WebDAVURL"`        // e.g. https://webdav.yandex.ru or https://cloud.example.com/remote.php/dav/files/user
	WebDAVUser         string    `json:"WebDAVUser"`       // username
	WebDAVPassword     string    `json:"WebDAVPassword"`   // password or app-password
	WebDAVPath         string    `json:"WebDAVPath"`       // remote folder path e.g. /backups
	SwaggerEnabled     bool      `json:"SwaggerEnabled"`   // enable Swagger UI on /swagger
	CreatedAt          time.Time `json:"CreatedAt"`
	UpdatedAt          time.Time `json:"UpdatedAt"`
}

type OperationLog struct {
	ID        uint      `json:"ID"`
	Type      string    `json:"Type"`     // Backup, Start, Stop, Restart, Error, Info
	TargetVM  string    `json:"TargetVM"` // VM Name
	Status    string    `json:"Status"`   // Success, Failed
	Message   string    `json:"Message"`  // Details
	Timestamp time.Time `json:"Timestamp"`
}

type Schedule struct {
	ID          uint      `json:"ID"`
	CronString  string    `json:"CronString"`
	VMList      string    `json:"VMList"` // JSON array string
	Destination string    `json:"Destination"`
	Enabled     bool      `json:"Enabled"`
	CreatedAt   time.Time `json:"CreatedAt"`
	UpdatedAt   time.Time `json:"UpdatedAt"`
}

// LoggerService implements the storage layer using BoltDB
type LoggerService struct {
	db *bbolt.DB
}

// InitDB initializes the BoltDB database
func InitDB() (*LoggerService, error) {
	ex, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("failed to get executable path: %w", err)
	}
	dbPath := filepath.Join(filepath.Dir(ex), "antigravity.db")

	// Open BoltDB
	db, err := bbolt.Open(dbPath, 0600, &bbolt.Options{Timeout: 1 * time.Second})
	if err != nil {
		return nil, fmt.Errorf("failed to open bolt db: %w", err)
	}

	// Initialize buckets
	err = db.Update(func(tx *bbolt.Tx) error {
		_, _ = tx.CreateBucketIfNotExists([]byte(BucketConfig))
		_, _ = tx.CreateBucketIfNotExists([]byte(BucketLogs))
		_, _ = tx.CreateBucketIfNotExists([]byte(BucketSchedules))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to init buckets: %w", err)
	}

	service := &LoggerService{db: db}

	// Ensure default settings exist
	_, err = service.GetSettings()
	if err != nil {
		// Create default settings
		defaultSettings := &Settings{
			ID:         1,
			Mode:       "standalone",
			ServerPort: "9000",
			Theme:      "dark",
			CreatedAt:  time.Now(),
			UpdatedAt:  time.Now(),
		}
		_ = service.SaveSettings(defaultSettings)
	}

	return service, nil
}

// Close closes the database connection
func (s *LoggerService) Close() error {
	return s.db.Close()
}

// --- Logs ---

func (s *LoggerService) LogInfo(actionType, targetVM, message string) {
	_ = s.db.Update(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketLogs))
		id, _ := b.NextSequence()

		log := OperationLog{
			ID:        uint(id),
			Type:      actionType,
			TargetVM:  targetVM,
			Status:    "Success",
			Message:   message,
			Timestamp: time.Now(),
		}

		buf, err := json.Marshal(log)
		if err != nil {
			return err
		}
		if err := b.Put(itob(log.ID), buf); err != nil {
			return err
		}
		return trimLogs(tx, b, s.getLogRetention())
	})
}

func (s *LoggerService) LogError(actionType, targetVM string, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}

	_ = s.db.Update(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketLogs))
		id, _ := b.NextSequence()

		log := OperationLog{
			ID:        uint(id),
			Type:      actionType,
			TargetVM:  targetVM,
			Status:    "Failed",
			Message:   msg,
			Timestamp: time.Now(),
		}

		buf, err := json.Marshal(log)
		if err != nil {
			return err
		}
		if err := b.Put(itob(log.ID), buf); err != nil {
			return err
		}
		return trimLogs(tx, b, s.getLogRetention())
	})
}

func (s *LoggerService) GetLastLogs(limit int) ([]OperationLog, error) {
	var logs []OperationLog

	err := s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketLogs))
		c := b.Cursor()

		// Traverse in reverse order (newest first)
		for k, v := c.Last(); k != nil; k, v = c.Prev() {
			var log OperationLog
			if err := json.Unmarshal(v, &log); err != nil {
				continue
			}
			logs = append(logs, log)
			if len(logs) >= limit {
				break
			}
		}
		return nil
	})

	return logs, err
}

// --- Settings ---

func (s *LoggerService) GetSettings() (Settings, error) {
	var settings Settings
	err := s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketConfig))
		v := b.Get([]byte(KeySettings))
		if v == nil {
			return fmt.Errorf("settings not found")
		}
		return json.Unmarshal(v, &settings)
	})
	return settings, err
}

func (s *LoggerService) SaveSettings(settings *Settings) error {
	settings.UpdatedAt = time.Now()
	if settings.ID == 0 {
		settings.ID = 1
		settings.CreatedAt = time.Now()
	}

	return s.db.Update(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketConfig))
		buf, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		return b.Put([]byte(KeySettings), buf)
	})
}

// --- Schedules ---

func (s *LoggerService) SaveSchedule(schedule *Schedule) error {
	return s.db.Update(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketSchedules))

		if schedule.ID == 0 {
			id, _ := b.NextSequence()
			schedule.ID = uint(id)
			schedule.CreatedAt = time.Now()
		}
		schedule.UpdatedAt = time.Now()

		buf, err := json.Marshal(schedule)
		if err != nil {
			return err
		}
		return b.Put(itob(schedule.ID), buf)
	})
}

func (s *LoggerService) GetSchedules() ([]Schedule, error) {
	var schedules []Schedule
	err := s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketSchedules))
		return b.ForEach(func(k, v []byte) error {
			var sch Schedule
			if err := json.Unmarshal(v, &sch); err != nil {
				return nil
			}
			if sch.Enabled {
				schedules = append(schedules, sch)
			}
			return nil
		})
	})
	return schedules, err
}

func (s *LoggerService) GetAllSchedules() ([]Schedule, error) {
	var schedules []Schedule
	err := s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketSchedules))
		return b.ForEach(func(k, v []byte) error {
			var sch Schedule
			if err := json.Unmarshal(v, &sch); err != nil {
				return nil
			}
			schedules = append(schedules, sch)
			return nil
		})
	})
	return schedules, err
}

func (s *LoggerService) DeleteSchedule(id uint) error {
	return s.db.Update(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketSchedules))
		return b.Delete(itob(id))
	})
}

// --- Log management ---

func (s *LoggerService) getLogRetention() int {
	settings, err := s.GetSettings()
	if err != nil || settings.LogRetentionCount <= 0 {
		return 1000
	}
	return settings.LogRetentionCount
}

// trimLogs removes oldest entries if count exceeds maxCount
func trimLogs(_ *bbolt.Tx, b *bbolt.Bucket, maxCount int) error {
	count := 0
	c := b.Cursor()
	for k, _ := c.First(); k != nil; k, _ = c.Next() {
		count++
	}
	if count <= maxCount {
		return nil
	}
	// Delete oldest entries
	toDelete := count - maxCount
	c2 := b.Cursor()
	for k, _ := c2.First(); k != nil && toDelete > 0; k, _ = c2.Next() {
		_ = b.Delete(k)
		toDelete--
	}
	return nil
}

// PurgeLogs removes all log entries
func (s *LoggerService) PurgeLogs() error {
	return s.db.Update(func(tx *bbolt.Tx) error {
		if err := tx.DeleteBucket([]byte(BucketLogs)); err != nil {
			return err
		}
		_, err := tx.CreateBucket([]byte(BucketLogs))
		return err
	})
}

// GetLogCount returns the total number of log entries
func (s *LoggerService) GetLogCount() int {
	count := 0
	_ = s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketLogs))
		c := b.Cursor()
		for k, _ := c.First(); k != nil; k, _ = c.Next() {
			count++
		}
		return nil
	})
	return count
}

// LogStats holds aggregated log counts for metrics
type LogStats struct {
	Total          int            `json:"total"`
	ByType         map[string]int `json:"byType"`
	ByStatus       map[string]int `json:"byStatus"`
	ErrorsLast1h   int            `json:"errorsLast1h"`
	BackupsLast24h int            `json:"backupsLast24h"`
}

// GetLogStats returns aggregated log statistics for Prometheus/Grafana
func (s *LoggerService) GetLogStats() LogStats {
	stats := LogStats{
		ByType:   make(map[string]int),
		ByStatus: make(map[string]int),
	}
	now := time.Now()
	_ = s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketLogs))
		return b.ForEach(func(k, v []byte) error {
			var log OperationLog
			if err := json.Unmarshal(v, &log); err != nil {
				return nil
			}
			stats.Total++
			stats.ByType[log.Type]++
			stats.ByStatus[log.Status]++
			if log.Status == "Failed" && now.Sub(log.Timestamp) <= time.Hour {
				stats.ErrorsLast1h++
			}
			if log.Type == "Backup" && now.Sub(log.Timestamp) <= 24*time.Hour {
				stats.BackupsLast24h++
			}
			return nil
		})
	})
	return stats
}

// GetLogsAfter returns logs newer than the given timestamp (for Loki push)
func (s *LoggerService) GetLogsAfter(after time.Time, limit int) []OperationLog {
	var logs []OperationLog
	_ = s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(BucketLogs))
		c := b.Cursor()
		for k, v := c.Last(); k != nil; k, v = c.Prev() {
			var log OperationLog
			if err := json.Unmarshal(v, &log); err != nil {
				continue
			}
			if !log.Timestamp.After(after) {
				break
			}
			logs = append(logs, log)
			if limit > 0 && len(logs) >= limit {
				break
			}
		}
		return nil
	})
	return logs
}

// Helpers

// itob returns an 8-byte big endian representation of v.
func itob(v uint) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, uint64(v))
	return b
}
