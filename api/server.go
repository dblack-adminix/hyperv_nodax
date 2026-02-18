package api

import (
	"crypto/rand"
	"encoding/base64"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"nodax/core"
	"nodax/storage"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/robfig/cron/v3"
)

//go:embed swagger.json
var swaggerJSON []byte

var errSMBPathNotConfigured = errors.New("SMB path not configured")

// VMController - интерфейс для взаимодействия с логикой ВМ
type VMController interface {
	GetVMsAPI() (any, error)
	StartVM(vmName string) error
	StopVM(vmName string) error
	RestartVM(vmName string) error
	GetVMDetailAPI(vmName string) (any, error)
	GetHostInfoAPI() (any, error)
	RenameVM(oldName, newName string) error
	CreateSnapshot(vmName, snapshotName string) error
	DeployVM(name string, cpuCount int, ramGB int, storagePath string, switchName string, diskSizes []int, osType string) error
	DeleteVM(vmName string) error
	GetVMSwitches() ([]string, error)
}

// BackupManager - интерфейс для бэкапов
type BackupManager interface {
	BackupVMAsync(vmName, destination string)
	RestoreVMAsync(archivePath, newVMName, restorePath string) error
	ListBackups(backupDir string) ([]core.BackupFileInfo, error)
}

type Server struct {
	controller    VMController
	backupManager BackupManager
	healthChecker *core.HealthChecker
	storage       *storage.LoggerService
	apiKey        string
	scheduler     *cron.Cron // Added scheduler reference
	hostInfoCache any
	hostInfoTime  time.Time
	mu            sync.RWMutex
}

// NewServer now accepts scheduler
func NewServer(controller VMController, backupMgr BackupManager, store *storage.LoggerService, scheduler *cron.Cron, hc ...*core.HealthChecker) *Server {
	var (
		settings storage.Settings
		err      error
	)
	if store != nil {
		settings, err = store.GetSettings()
	}
	key := settings.ApiKey
	if key == "" {
		key = generateSecureKey()
		if store != nil && key != "" && err == nil {
			settings.ApiKey = key
			_ = store.SaveSettings(&settings)
		}
	}

	var healthCheck *core.HealthChecker
	if len(hc) > 0 {
		healthCheck = hc[0]
	}

	return &Server{
		controller:    controller,
		backupManager: backupMgr,
		healthChecker: healthCheck,
		storage:       store,
		apiKey:        key,
		scheduler:     scheduler,
	}
}

func (s *Server) Start(port string) {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/v1/logs", s.handleLogs)
	mux.HandleFunc("/api/v1/status", s.handleStatus)
	mux.HandleFunc("/api/v1/vms", s.handleVMs)
	mux.HandleFunc("/api/v1/vm/{name}/action", s.handleVMAction)
	mux.HandleFunc("/api/v1/vm/{name}/backup", s.handleBackup)
	mux.HandleFunc("/api/v1/vm/{name}/detail", s.handleVMDetail)
	mux.HandleFunc("/api/v1/vm/{name}/rename", s.handleVMRename)
	mux.HandleFunc("/api/v1/vm/{name}/snapshot", s.handleVMSnapshot)
	mux.HandleFunc("/api/v1/vm/{name}/delete", s.handleVMDelete)
	mux.HandleFunc("/api/v1/vm/deploy", s.handleVMDeploy)
	mux.HandleFunc("/api/v1/vm/switches", s.handleVMSwitches)
	mux.HandleFunc("/api/v1/host/info", s.handleHostInfo)

	// mux.HandleFunc("/api/v1/oplogs", s.handleLogs) // Removed old attempt

	mux.HandleFunc("/api/v1/settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			s.handleGetSettings(w, r)
		} else if r.Method == http.MethodPost {
			s.handleSaveSettings(w, r)
		} else {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/v1/schedules", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			s.handleGetSchedules(w, r)
		} else if r.Method == http.MethodPost {
			s.handleSaveSchedule(w, r)
		} else {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/v1/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			s.handleDeleteSchedule(w, r)
		} else if r.Method == http.MethodPut {
			s.handleUpdateSchedule(w, r)
		} else {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/v1/s3/browse", s.handleS3Browse)
	mux.HandleFunc("/api/v1/s3/delete", s.handleS3Delete)
	mux.HandleFunc("/api/v1/s3/download", s.handleS3Download)
	mux.HandleFunc("/api/v1/smb/browse", s.handleSMBBrowse)
	mux.HandleFunc("/api/v1/smb/delete", s.handleSMBDelete)
	mux.HandleFunc("/api/v1/smb/download", s.handleSMBDownload)
	mux.HandleFunc("/api/v1/webdav/browse", s.handleWebDAVBrowse)
	mux.HandleFunc("/api/v1/webdav/delete", s.handleWebDAVDelete)
	mux.HandleFunc("/api/v1/webdav/download", s.handleWebDAVDownload)
	mux.HandleFunc("/api/v1/test/smb", s.handleTestSMB)
	mux.HandleFunc("/api/v1/test/webdav", s.handleTestWebDAV)
	mux.HandleFunc("/api/v1/health", s.handleHealth)
	mux.HandleFunc("/api/v1/backups/list", s.handleListBackups)
	mux.HandleFunc("/api/v1/vm/restore", s.handleRestoreVM)
	mux.HandleFunc("/api/v1/backups/logs", s.handleBackupLogs)
	mux.HandleFunc("/api/v1/logs/purge", s.handlePurgeLogs)
	mux.HandleFunc("/api/v1/logs/count", s.handleLogCount)
	mux.HandleFunc("/api/v1/metrics", s.handleMetrics)
	mux.HandleFunc("/api/v1/loki/api/v1/push", s.handleLokiReady) // Loki push — not used, stub
	mux.HandleFunc("/api/v1/loki/ready", s.handleLokiReady)       // Loki readiness
	mux.HandleFunc("/api/v1/logs/stream", s.handleLogStream)      // JSON log stream for Grafana

	// Swagger UI (no auth)
	mux.HandleFunc("/swagger.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(swaggerJSON)
	})
	mux.HandleFunc("/swagger", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!DOCTYPE html><html><head><title>NODAX API — Swagger</title>
<link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css">
<style>body{margin:0} .topbar{display:none}</style>
</head><body>
<div id="swagger-ui"></div>
<script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
<script>SwaggerUIBundle({url:'/swagger.json',dom_id:'#swagger-ui',deepLinking:true,presets:[SwaggerUIBundle.presets.apis,SwaggerUIBundle.SwaggerUIStandalonePreset],layout:'BaseLayout'})</script>
</body></html>`)
	})

	handler := s.authMiddleware(mux)

	addr := ":" + port
	fmt.Printf("API Server starting on %s\n", addr)

	if err := http.ListenAndServe(addr, handler); err != nil {
		fmt.Printf("API Server failed: %v\n", err)
	}
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS, DELETE")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		// Swagger — no auth, but check if enabled
		if r.URL.Path == "/swagger" || r.URL.Path == "/swagger.json" {
			if s.storage != nil {
				if settings, err := s.storage.GetSettings(); err == nil && !settings.SwaggerEnabled {
					http.Error(w, "Swagger UI disabled", http.StatusNotFound)
					return
				}
			}
			next.ServeHTTP(w, r)
			return
		}

		// GET /settings, /status, /metrics, /loki/*, /logs/stream не требуют авторизации
		if r.Method == http.MethodGet && (r.URL.Path == "/api/v1/settings" || r.URL.Path == "/api/v1/status" || r.URL.Path == "/api/v1/metrics" || strings.HasPrefix(r.URL.Path, "/api/v1/loki/") || r.URL.Path == "/api/v1/logs/stream") {
			next.ServeHTTP(w, r)
			return
		}

		// Перечитываем актуальный ключ из БД
		if s.storage != nil {
			if settings, err := s.storage.GetSettings(); err == nil && settings.ApiKey != "" {
				s.setAPIKey(settings.ApiKey)
			}
		}

		key := r.Header.Get("X-API-Key")
		if key != s.getAPIKey() {
			http.Error(w, "Unauthorized", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// --- Handlers ---

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	hostname, _ := os.Hostname()

	resp := map[string]interface{}{
		"app":     "NODAX Hyper-V Borg",
		"version": "1.0.0",
		"host":    hostname,
		"time":    time.Now(),
		"status":  "online",
	}

	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleVMs(w http.ResponseWriter, r *http.Request) {
	vms, err := s.controller.GetVMsAPI()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(vms)
}

func (s *Server) handleVMAction(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req struct {
		Action string `json:"action"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid body", http.StatusBadRequest)
		return
	}

	var err error
	switch req.Action {
	case "start":
		err = s.controller.StartVM(name)
	case "stop":
		err = s.controller.StopVM(name)
	case "restart":
		err = s.controller.RestartVM(name)
	default:
		http.Error(w, "Unknown action", http.StatusBadRequest)
		return
	}

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(map[string]string{"status": "ok", "action": req.Action, "vm": name})
}

func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req struct {
		Destination string `json:"destination"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid body", http.StatusBadRequest)
		return
	}

	if req.Destination == "" {
		http.Error(w, "Destination required", http.StatusBadRequest)
		return
	}

	// Запускаем бэкап асинхронно
	s.backupManager.BackupVMAsync(name, req.Destination)

	json.NewEncoder(w).Encode(map[string]string{
		"status":      "started",
		"vm":          name,
		"destination": req.Destination,
		"message":     "Backup started in background",
	})
}

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	backupDir := r.URL.Query().Get("dir")
	if backupDir == "" {
		// Берём путь из настроек
		if s.storage != nil {
			settings, err := s.storage.GetSettings()
			if err == nil && settings.BackupPath != "" {
				backupDir = settings.BackupPath
			}
		}
	}
	if backupDir == "" {
		http.Error(w, "Backup directory not specified. Pass ?dir= or configure BackupPath in settings", http.StatusBadRequest)
		return
	}

	backups, err := s.backupManager.ListBackups(backupDir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(backups)
}

func (s *Server) handleRestoreVM(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		ArchivePath string `json:"archivePath"`
		NewVMName   string `json:"newVMName"`
		RestorePath string `json:"restorePath"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ArchivePath == "" {
		http.Error(w, "archivePath is required", http.StatusBadRequest)
		return
	}

	if err := s.backupManager.RestoreVMAsync(req.ArchivePath, req.NewVMName, req.RestorePath); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	json.NewEncoder(w).Encode(map[string]string{
		"status":  "started",
		"message": "Restore started in background",
		"archive": req.ArchivePath,
		"vmName":  req.NewVMName,
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if s.healthChecker == nil {
		http.Error(w, "health checker not initialized", http.StatusInternalServerError)
		return
	}
	s.healthChecker.StartBackgroundChecks()
	cached := s.healthChecker.GetCachedReport()
	w.Header().Set("Content-Type", "application/json")
	if cached != nil {
		json.NewEncoder(w).Encode(cached)
	} else {
		json.NewEncoder(w).Encode(s.healthChecker.RunAllChecks())
	}
}

func (s *Server) handleVMDetail(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	detail, err := s.controller.GetVMDetailAPI(name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(detail)
}

func (s *Server) handleVMRename(w http.ResponseWriter, r *http.Request) {
	oldName := r.PathValue("name")
	var req struct {
		NewName string `json:"newName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if err := s.controller.RenameVM(oldName, req.NewName); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleVMSnapshot(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req struct {
		SnapshotName string `json:"snapshotName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if err := s.controller.CreateSnapshot(name, req.SnapshotName); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleVMDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.controller.DeleteVM(name); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleVMDeploy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		CPUCount    int    `json:"cpuCount"`
		RAMGB       int    `json:"ramGB"`
		StoragePath string `json:"storagePath"`
		SwitchName  string `json:"switchName"`
		DiskSizes   []int  `json:"diskSizes"`
		OSType      string `json:"osType"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if len(req.DiskSizes) == 0 {
		req.DiskSizes = []int{127}
	}

	if req.OSType == "" {
		req.OSType = "windows"
	}

	if err := s.controller.DeployVM(req.Name, req.CPUCount, req.RAMGB, req.StoragePath, req.SwitchName, req.DiskSizes, req.OSType); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleVMSwitches(w http.ResponseWriter, r *http.Request) {
	switches, err := s.controller.GetVMSwitches()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(switches)
}

func (s *Server) handleHostInfo(w http.ResponseWriter, r *http.Request) {
	// Return cached data if fresh (< 30s)
	s.mu.RLock()
	cached := s.hostInfoCache
	cacheTime := s.hostInfoTime
	s.mu.RUnlock()
	if cached != nil && time.Since(cacheTime) < 30*time.Second {
		json.NewEncoder(w).Encode(cached)
		return
	}
	info, err := s.controller.GetHostInfoAPI()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	s.hostInfoCache = info
	s.hostInfoTime = time.Now()
	s.mu.Unlock()
	json.NewEncoder(w).Encode(info)
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	limit := 1000
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			limit = n
		}
	}
	logs, err := s.storage.GetLastLogs(limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(logs)
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.storage.GetSettings()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(sanitizeSettings(settings))
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var incoming storage.Settings
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		http.Error(w, "Invalid body", http.StatusBadRequest)
		return
	}

	// Merge: read existing, then overwrite with incoming non-zero values
	existing, _ := s.storage.GetSettings()
	existing.Mode = incoming.Mode
	if incoming.ApiKey != "" {
		existing.ApiKey = incoming.ApiKey
	}
	if incoming.ServerPort != "" {
		existing.ServerPort = incoming.ServerPort
	}
	if incoming.Theme != "" {
		existing.Theme = incoming.Theme
	}
	if incoming.RetentionCount > 0 {
		existing.RetentionCount = incoming.RetentionCount
	}
	if incoming.Archiver != "" {
		existing.Archiver = incoming.Archiver
	}
	existing.CompressionLevel = incoming.CompressionLevel
	if incoming.TelegramBotToken != "" {
		existing.TelegramBotToken = incoming.TelegramBotToken
	}
	if incoming.TelegramChatID != "" {
		existing.TelegramChatID = incoming.TelegramChatID
	}
	existing.TelegramEnabled = incoming.TelegramEnabled
	existing.TelegramOnlyErrors = incoming.TelegramOnlyErrors
	existing.S3Enabled = incoming.S3Enabled
	if incoming.S3Endpoint != "" {
		existing.S3Endpoint = incoming.S3Endpoint
	}
	if incoming.S3Region != "" {
		existing.S3Region = incoming.S3Region
	}
	if incoming.S3Bucket != "" {
		existing.S3Bucket = incoming.S3Bucket
	}
	if incoming.S3AccessKey != "" {
		existing.S3AccessKey = incoming.S3AccessKey
	}
	if incoming.S3SecretKey != "" {
		existing.S3SecretKey = incoming.S3SecretKey
	}
	existing.S3Prefix = incoming.S3Prefix
	existing.S3RetentionCount = incoming.S3RetentionCount
	if incoming.BackupPath != "" {
		existing.BackupPath = incoming.BackupPath
	}
	if incoming.LogRetentionCount > 0 {
		existing.LogRetentionCount = incoming.LogRetentionCount
	}
	existing.SMBEnabled = incoming.SMBEnabled
	if strings.TrimSpace(incoming.SMBPath) != "" {
		existing.SMBPath = strings.TrimSpace(incoming.SMBPath)
	}
	if strings.TrimSpace(incoming.SMBUser) != "" {
		existing.SMBUser = strings.TrimSpace(incoming.SMBUser)
	}
	if incoming.SMBPassword != "" {
		existing.SMBPassword = incoming.SMBPassword
	}
	existing.WebDAVEnabled = incoming.WebDAVEnabled
	existing.WebDAVURL = incoming.WebDAVURL
	existing.WebDAVUser = incoming.WebDAVUser
	if incoming.WebDAVPassword != "" {
		existing.WebDAVPassword = incoming.WebDAVPassword
	}
	existing.WebDAVPath = incoming.WebDAVPath
	existing.SwaggerEnabled = incoming.SwaggerEnabled

	err := s.storage.SaveSettings(&existing)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Update in-memory if needed
	if existing.ApiKey != "" {
		s.setAPIKey(existing.ApiKey)
	}

	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleGetSchedules(w http.ResponseWriter, r *http.Request) {
	schedules, err := s.storage.GetSchedules()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(schedules)
}

func (s *Server) handleSaveSchedule(w http.ResponseWriter, r *http.Request) {
	var schedule storage.Schedule
	if err := json.NewDecoder(r.Body).Decode(&schedule); err != nil {
		http.Error(w, "Invalid body", http.StatusBadRequest)
		return
	}

	err := s.storage.SaveSchedule(&schedule)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// IMPORTANT: Hot-reload the schedule in the running Cron
	if s.scheduler != nil {
		// Logic to add to cron
		s.addScheduleToCron(schedule)
	}

	json.NewEncoder(w).Encode(map[string]string{"status": "ok", "id": fmt.Sprintf("%d", schedule.ID)})
}

func (s *Server) handleUpdateSchedule(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	var id uint
	_, err := fmt.Sscanf(idStr, "%d", &id)
	if err != nil {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}

	var incoming storage.Schedule
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		http.Error(w, "Invalid body", http.StatusBadRequest)
		return
	}

	incoming.ID = id
	incoming.Enabled = true
	s.storage.LogInfo("SCHEDULER", "", fmt.Sprintf("UPDATE расписание ID=%d: cron='%s', VMs='%s', dest='%s'", id, incoming.CronString, incoming.VMList, incoming.Destination))

	err = s.storage.SaveSchedule(&incoming)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Restart scheduler to pick up changes
	s.reloadScheduler()

	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	var id uint
	_, err := fmt.Sscanf(idStr, "%d", &id)
	if err != nil {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}

	err = s.storage.DeleteSchedule(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.reloadScheduler()

	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) reloadScheduler() {
	if s.scheduler == nil {
		return
	}
	s.scheduler.Stop()
	s.scheduler = cron.New(cron.WithSeconds())

	schedules, err := s.storage.GetSchedules()
	if err != nil {
		s.storage.LogError("SCHEDULER", "", fmt.Errorf("Ошибка загрузки расписаний при перезапуске: %v", err))
		s.scheduler.Start()
		return
	}

	for _, sch := range schedules {
		s.storage.LogInfo("SCHEDULER", "", fmt.Sprintf("Reload: добавляю расписание ID=%d cron='%s' enabled=%v VMs='%s'", sch.ID, sch.CronString, sch.Enabled, sch.VMList))
		s.addScheduleToCron(sch)
	}
	s.scheduler.Start()
	s.storage.LogInfo("SCHEDULER", "", fmt.Sprintf("Планировщик перезапущен, загружено расписаний: %d", len(schedules)))
}

func (s *Server) addScheduleToCron(schedule storage.Schedule) {
	var vmList []string
	json.Unmarshal([]byte(schedule.VMList), &vmList)

	s.scheduler.AddFunc(schedule.CronString, func() {
		s.storage.LogInfo("SCHEDULER", "", fmt.Sprintf("Запущена задача по расписанию: %v → %s", vmList, schedule.Destination))
		for _, vm := range vmList {
			s.backupManager.BackupVMAsync(vm, schedule.Destination)
		}
	})
	s.storage.LogInfo("SCHEDULER", "", fmt.Sprintf("HOT RELOAD: Добавлено расписание: %s", schedule.CronString))
}

func (s *Server) handleBackupLogs(w http.ResponseWriter, r *http.Request) {
	exePath, err := os.Executable()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	logPath := filepath.Join(filepath.Dir(exePath), "logs", "backups.log")

	content, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			json.NewEncoder(w).Encode(map[string]string{"content": "Логи бэкапов пока отсутствуют. Запустите бэкап для создания записей."})
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(map[string]string{"content": string(content)})
}

// handleMetrics — Prometheus-compatible metrics endpoint для Grafana
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")

	// Получаем информацию о хосте
	hostInfo, err := s.controller.GetHostInfoAPI()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Получаем список ВМ
	vmsRaw, err := s.controller.GetVMsAPI()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Сериализуем в JSON и обратно для доступа к полям
	hostJSON, _ := json.Marshal(hostInfo)
	var host map[string]interface{}
	json.Unmarshal(hostJSON, &host)

	vmsJSON, _ := json.Marshal(vmsRaw)
	var vms []map[string]interface{}
	json.Unmarshal(vmsJSON, &vms)

	// Host metrics
	fmt.Fprintf(w, "# HELP nodax_host_cpu_usage_percent Host CPU usage percentage\n")
	fmt.Fprintf(w, "# TYPE nodax_host_cpu_usage_percent gauge\n")
	fmt.Fprintf(w, "nodax_host_cpu_usage_percent %.1f\n", toFloat(host["cpuUsage"]))

	fmt.Fprintf(w, "# HELP nodax_host_ram_total_bytes Total RAM in bytes\n")
	fmt.Fprintf(w, "# TYPE nodax_host_ram_total_bytes gauge\n")
	fmt.Fprintf(w, "nodax_host_ram_total_bytes %.0f\n", toFloat(host["totalRAM"]))

	fmt.Fprintf(w, "# HELP nodax_host_ram_used_bytes Used RAM in bytes\n")
	fmt.Fprintf(w, "# TYPE nodax_host_ram_used_bytes gauge\n")
	fmt.Fprintf(w, "nodax_host_ram_used_bytes %.0f\n", toFloat(host["usedRAM"]))

	fmt.Fprintf(w, "# HELP nodax_host_ram_usage_percent RAM usage percentage\n")
	fmt.Fprintf(w, "# TYPE nodax_host_ram_usage_percent gauge\n")
	fmt.Fprintf(w, "nodax_host_ram_usage_percent %.0f\n", toFloat(host["ramUsePct"]))

	fmt.Fprintf(w, "# HELP nodax_host_uptime_seconds Host uptime in seconds\n")
	fmt.Fprintf(w, "# TYPE nodax_host_uptime_seconds gauge\n")
	fmt.Fprintf(w, "nodax_host_uptime_seconds %.0f\n", toFloat(host["uptimeSeconds"]))

	fmt.Fprintf(w, "# HELP nodax_vm_count Total number of VMs\n")
	fmt.Fprintf(w, "# TYPE nodax_vm_count gauge\n")
	fmt.Fprintf(w, "nodax_vm_count %.0f\n", toFloat(host["vmCount"]))

	fmt.Fprintf(w, "# HELP nodax_vm_running Number of running VMs\n")
	fmt.Fprintf(w, "# TYPE nodax_vm_running gauge\n")
	fmt.Fprintf(w, "nodax_vm_running %.0f\n", toFloat(host["vmRunning"]))

	// Disk metrics
	if disks, ok := host["disks"].([]interface{}); ok {
		fmt.Fprintf(w, "# HELP nodax_disk_total_gb Total disk size in GB\n")
		fmt.Fprintf(w, "# TYPE nodax_disk_total_gb gauge\n")
		fmt.Fprintf(w, "# HELP nodax_disk_free_gb Free disk space in GB\n")
		fmt.Fprintf(w, "# TYPE nodax_disk_free_gb gauge\n")
		fmt.Fprintf(w, "# HELP nodax_disk_usage_percent Disk usage percentage\n")
		fmt.Fprintf(w, "# TYPE nodax_disk_usage_percent gauge\n")
		for _, d := range disks {
			if disk, ok := d.(map[string]interface{}); ok {
				drive := fmt.Sprintf("%v", disk["drive"])
				fmt.Fprintf(w, "nodax_disk_total_gb{drive=%q} %.0f\n", drive, toFloat(disk["totalGB"]))
				fmt.Fprintf(w, "nodax_disk_free_gb{drive=%q} %.0f\n", drive, toFloat(disk["freeGB"]))
				fmt.Fprintf(w, "nodax_disk_usage_percent{drive=%q} %.0f\n", drive, toFloat(disk["usePct"]))
			}
		}
	}

	// Per-VM metrics
	fmt.Fprintf(w, "# HELP nodax_vm_cpu_usage VM CPU usage percentage\n")
	fmt.Fprintf(w, "# TYPE nodax_vm_cpu_usage gauge\n")
	fmt.Fprintf(w, "# HELP nodax_vm_memory_bytes VM assigned memory in bytes\n")
	fmt.Fprintf(w, "# TYPE nodax_vm_memory_bytes gauge\n")
	fmt.Fprintf(w, "# HELP nodax_vm_state VM state (1=running, 0=stopped)\n")
	fmt.Fprintf(w, "# TYPE nodax_vm_state gauge\n")
	for _, vm := range vms {
		name := fmt.Sprintf("%v", vm["name"])
		state := fmt.Sprintf("%v", vm["state"])
		stateVal := 0.0
		if state == "Running" || state == "2" {
			stateVal = 1.0
		}
		fmt.Fprintf(w, "nodax_vm_cpu_usage{vm=%q} %.1f\n", name, toFloat(vm["cpuUsage"]))
		fmt.Fprintf(w, "nodax_vm_memory_bytes{vm=%q} %.0f\n", name, toFloat(vm["memoryAssigned"]))
		fmt.Fprintf(w, "nodax_vm_state{vm=%q} %.0f\n", name, stateVal)
	}

	// Health check metrics
	if s.healthChecker != nil {
		s.healthChecker.StartBackgroundChecks()
		cached := s.healthChecker.GetCachedReport()
		if cached != nil {
			overallVal := 0.0 // 0=ok, 1=warning, 2=error
			switch cached.Overall {
			case "warning":
				overallVal = 1.0
			case "error":
				overallVal = 2.0
			}
			fmt.Fprintf(w, "# HELP nodax_health_overall Overall health status (0=ok, 1=warning, 2=error)\n")
			fmt.Fprintf(w, "# TYPE nodax_health_overall gauge\n")
			fmt.Fprintf(w, "nodax_health_overall %.0f\n", overallVal)

			fmt.Fprintf(w, "# HELP nodax_health_check Health check status per component (0=ok, 1=warning, 2=error)\n")
			fmt.Fprintf(w, "# TYPE nodax_health_check gauge\n")
			for _, c := range cached.Checks {
				val := 0.0
				switch c.Status {
				case "warning":
					val = 1.0
				case "error":
					val = 2.0
				}
				fmt.Fprintf(w, "nodax_health_check{name=%q} %.0f\n", c.Name, val)
			}
		}
	}

	// Log statistics
	if s.storage != nil {
		logStats := s.storage.GetLogStats()

		fmt.Fprintf(w, "# HELP nodax_logs_total Total number of log entries\n")
		fmt.Fprintf(w, "# TYPE nodax_logs_total gauge\n")
		fmt.Fprintf(w, "nodax_logs_total %d\n", logStats.Total)

		fmt.Fprintf(w, "# HELP nodax_logs_by_type Log count by type\n")
		fmt.Fprintf(w, "# TYPE nodax_logs_by_type gauge\n")
		for t, count := range logStats.ByType {
			fmt.Fprintf(w, "nodax_logs_by_type{type=%q} %d\n", t, count)
		}

		fmt.Fprintf(w, "# HELP nodax_logs_by_status Log count by status\n")
		fmt.Fprintf(w, "# TYPE nodax_logs_by_status gauge\n")
		for st, count := range logStats.ByStatus {
			fmt.Fprintf(w, "nodax_logs_by_status{status=%q} %d\n", st, count)
		}

		fmt.Fprintf(w, "# HELP nodax_errors_last_1h Errors in last hour\n")
		fmt.Fprintf(w, "# TYPE nodax_errors_last_1h gauge\n")
		fmt.Fprintf(w, "nodax_errors_last_1h %d\n", logStats.ErrorsLast1h)

		fmt.Fprintf(w, "# HELP nodax_backups_last_24h Backups in last 24 hours\n")
		fmt.Fprintf(w, "# TYPE nodax_backups_last_24h gauge\n")
		fmt.Fprintf(w, "nodax_backups_last_24h %d\n", logStats.BackupsLast24h)

		// Schedule metrics
		schedules, err := s.storage.GetAllSchedules()
		if err == nil {
			activeCount := 0
			for _, sch := range schedules {
				if sch.Enabled {
					activeCount++
				}
			}
			fmt.Fprintf(w, "# HELP nodax_schedules_total Total number of schedules\n")
			fmt.Fprintf(w, "# TYPE nodax_schedules_total gauge\n")
			fmt.Fprintf(w, "nodax_schedules_total %d\n", len(schedules))

			fmt.Fprintf(w, "# HELP nodax_schedules_active Number of active schedules\n")
			fmt.Fprintf(w, "# TYPE nodax_schedules_active gauge\n")
			fmt.Fprintf(w, "nodax_schedules_active %d\n", activeCount)
		}
	}
}

// handleLokiReady — Loki readiness endpoint
func (s *Server) handleLokiReady(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "ready")
}

// handleLogStream — JSON log stream endpoint for Grafana Infinity / JSON datasource
// GET /api/v1/logs/stream?limit=100&since=1h&type=Backup&status=Failed
func (s *Server) handleLogStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	limitStr := r.URL.Query().Get("limit")
	limit := 200
	if limitStr != "" {
		if n, err := strconv.Atoi(limitStr); err == nil && n > 0 {
			limit = n
		}
	}

	sinceStr := r.URL.Query().Get("since")
	since := time.Now().Add(-24 * time.Hour)
	if sinceStr != "" {
		if d, err := time.ParseDuration(sinceStr); err == nil {
			since = time.Now().Add(-d)
		}
	}

	filterType := r.URL.Query().Get("type")
	filterStatus := r.URL.Query().Get("status")

	logs := s.storage.GetLogsAfter(since, 0)

	// Apply filters
	var filtered []storage.OperationLog
	for _, log := range logs {
		if filterType != "" && !strings.EqualFold(log.Type, filterType) {
			continue
		}
		if filterStatus != "" && !strings.EqualFold(log.Status, filterStatus) {
			continue
		}
		filtered = append(filtered, log)
		if len(filtered) >= limit {
			break
		}
	}

	// Return in Grafana JSON datasource friendly format
	type logEntry struct {
		Timestamp string `json:"timestamp"`
		Level     string `json:"level"`
		Type      string `json:"type"`
		VM        string `json:"vm"`
		Message   string `json:"message"`
		Status    string `json:"status"`
	}

	entries := make([]logEntry, 0, len(filtered))
	for _, l := range filtered {
		level := "info"
		if l.Status == "Failed" {
			level = "error"
		}
		entries = append(entries, logEntry{
			Timestamp: l.Timestamp.Format(time.RFC3339),
			Level:     level,
			Type:      l.Type,
			VM:        l.TargetVM,
			Message:   l.Message,
			Status:    l.Status,
		})
	}

	json.NewEncoder(w).Encode(entries)
}

func (s *Server) handlePurgeLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := s.storage.PurgeLogs(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleLogCount(w http.ResponseWriter, r *http.Request) {
	count := s.storage.GetLogCount()
	json.NewEncoder(w).Encode(map[string]int{"count": count})
}

// --- S3 Browser ---

func (s *Server) getS3Uploader() (*core.S3Uploader, error) {
	settings, err := s.storage.GetSettings()
	if err != nil {
		return nil, fmt.Errorf("ошибка чтения настроек: %w", err)
	}
	if !settings.S3Enabled {
		return nil, fmt.Errorf("S3 не включён в настройках")
	}
	cfg := core.S3Config{
		Enabled:   true,
		Endpoint:  settings.S3Endpoint,
		Region:    settings.S3Region,
		Bucket:    settings.S3Bucket,
		AccessKey: settings.S3AccessKey,
		SecretKey: settings.S3SecretKey,
		Prefix:    settings.S3Prefix,
	}
	return core.NewS3Uploader(cfg)
}

func (s *Server) handleS3Browse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", 405)
		return
	}
	prefix := r.URL.Query().Get("prefix")
	uploader, err := s.getS3Uploader()
	if err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	result, err := uploader.ListObjects(prefix, "/")
	if err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(result)
}

func (s *Server) handleS3Delete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Key == "" {
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]string{"error": "key is required"})
		return
	}
	uploader, err := s.getS3Uploader()
	if err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	// If key ends with '/', it's a folder — delete all objects recursively
	if strings.HasSuffix(body.Key, "/") {
		result, err := uploader.ListObjects(body.Key, "")
		if err != nil {
			w.WriteHeader(500)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		deleted := 0
		for _, obj := range result.Objects {
			if !obj.IsDir {
				if err := uploader.DeleteObject(obj.Key); err == nil {
					deleted++
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok", "deleted": deleted})
		return
	}
	if err := uploader.DeleteObject(body.Key); err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleS3Download(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", 405)
		return
	}
	key := r.URL.Query().Get("key")
	if key == "" {
		http.Error(w, "key is required", 400)
		return
	}
	uploader, err := s.getS3Uploader()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	reader, size, contentType, err := uploader.GetObjectReader(key)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	defer reader.Close()

	fileName := key
	if idx := strings.LastIndex(key, "/"); idx >= 0 {
		fileName = key[idx+1:]
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", fileName))
	if size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	io.Copy(w, reader)
}

// ============ SMB Browser ============

func (s *Server) smbBasePath() (string, error) {
	settings, err := s.storage.GetSettings()
	if err != nil {
		return "", fmt.Errorf("cannot read settings: %v", err)
	}
	basePath := strings.TrimSpace(settings.SMBPath)
	if basePath == "" {
		return "", errSMBPathNotConfigured
	}
	return basePath, nil
}

func (s *Server) handleSMBBrowse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", 405)
		return
	}
	basePath, err := s.smbBasePath()
	if err != nil {
		if errors.Is(err, errSMBPathNotConfigured) {
			w.WriteHeader(http.StatusBadRequest)
		} else {
			w.WriteHeader(http.StatusInternalServerError)
		}
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	settings, err := s.storage.GetSettings()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": fmt.Sprintf("cannot read settings: %v", err)})
		return
	}
	mountRootPath := basePath
	if strings.HasPrefix(basePath, `\\`) {
		trimmed := strings.TrimPrefix(basePath, `\\`)
		parts := strings.Split(trimmed, `\`)
		if len(parts) >= 2 {
			mountRootPath = `\\` + parts[0] + `\` + parts[1]
		}
	}
	if settings.SMBUser != "" && settings.SMBPassword != "" && strings.HasPrefix(mountRootPath, `\\`) {
		server, share := parseSMBServerShare(mountRootPath)
		cleanupSMBConnections(server, share)
		if err := connectSMBShare(mountRootPath, settings.SMBUser, settings.SMBPassword); err != nil {
			w.WriteHeader(http.StatusBadGateway)
			json.NewEncoder(w).Encode(map[string]string{"error": fmt.Sprintf("SMB mount error: %v", err)})
			return
		}
		defer disconnectSMBShare(mountRootPath)
	}
	subPath := r.URL.Query().Get("path")
	fullPath := filepath.Join(basePath, filepath.FromSlash(subPath))

	// Security: ensure fullPath is inside basePath
	if !isWithinBase(basePath, fullPath, true) {
		w.WriteHeader(403)
		json.NewEncoder(w).Encode(map[string]string{"error": "access denied"})
		return
	}

	entries, err := os.ReadDir(fullPath)
	if err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	type FileObj struct {
		Key          string `json:"key"`
		LastModified string `json:"lastModified"`
		Size         int64  `json:"size"`
		IsDir        bool   `json:"isDir"`
	}
	var objects []FileObj
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		key := subPath
		if key != "" && !strings.HasSuffix(key, "/") {
			key += "/"
		}
		key += e.Name()
		if e.IsDir() {
			key += "/"
		}
		objects = append(objects, FileObj{
			Key:          key,
			LastModified: info.ModTime().Format(time.RFC3339),
			Size:         info.Size(),
			IsDir:        e.IsDir(),
		})
	}
	if objects == nil {
		objects = []FileObj{}
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"objects": objects, "path": subPath})
}

func (s *Server) handleSMBDelete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Key == "" {
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]string{"error": "key is required"})
		return
	}
	basePath, err := s.smbBasePath()
	if err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	cleanKey := strings.TrimSuffix(body.Key, "/")
	fullPath := filepath.Join(basePath, filepath.FromSlash(cleanKey))

	if !isWithinBase(basePath, fullPath, false) {
		w.WriteHeader(403)
		json.NewEncoder(w).Encode(map[string]string{"error": "access denied"})
		return
	}

	fi, err := os.Stat(fullPath)
	if err != nil {
		w.WriteHeader(404)
		json.NewEncoder(w).Encode(map[string]string{"error": "not found"})
		return
	}
	if fi.IsDir() {
		err = os.RemoveAll(fullPath)
	} else {
		err = os.Remove(fullPath)
	}
	if err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleSMBDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", 405)
		return
	}
	key := r.URL.Query().Get("key")
	if key == "" {
		http.Error(w, "key is required", 400)
		return
	}
	basePath, err := s.smbBasePath()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	fullPath := filepath.Join(basePath, filepath.FromSlash(key))

	if !isWithinBase(basePath, fullPath, false) {
		http.Error(w, "access denied", 403)
		return
	}

	f, err := os.Open(fullPath)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	defer f.Close()

	fi, _ := f.Stat()
	fileName := filepath.Base(fullPath)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", fileName))
	if fi != nil {
		w.Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
	}
	io.Copy(w, f)
}

// ============ WebDAV Browser ============

func (s *Server) webdavSettings() (baseURL, user, password, basePath string, err error) {
	settings, e := s.storage.GetSettings()
	if e != nil {
		return "", "", "", "", fmt.Errorf("cannot read settings: %v", e)
	}
	if settings.WebDAVURL == "" {
		return "", "", "", "", fmt.Errorf("WebDAV URL not configured")
	}
	basePath = settings.WebDAVPath
	if basePath == "" {
		basePath = "/"
	}
	if !strings.HasSuffix(basePath, "/") {
		basePath += "/"
	}
	return strings.TrimSuffix(settings.WebDAVURL, "/"), settings.WebDAVUser, settings.WebDAVPassword, basePath, nil
}

func (s *Server) handleWebDAVBrowse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", 405)
		return
	}
	baseURL, user, password, basePath, err := s.webdavSettings()
	if err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	subPath := r.URL.Query().Get("path")
	dirURL := baseURL + basePath + subPath
	if !strings.HasSuffix(dirURL, "/") {
		dirURL += "/"
	}

	req, err := http.NewRequest("PROPFIND", dirURL, nil)
	if err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	req.Header.Set("Depth", "1")
	if user != "" {
		req.SetBasicAuth(user, password)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		w.WriteHeader(502)
		json.NewEncoder(w).Encode(map[string]string{"error": fmt.Sprintf("WebDAV error: %v", err)})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		w.WriteHeader(502)
		json.NewEncoder(w).Encode(map[string]string{"error": fmt.Sprintf("WebDAV HTTP %d", resp.StatusCode)})
		return
	}

	// Parse WebDAV PROPFIND XML response
	type DavProp struct {
		DisplayName  string `xml:"displayname"`
		LastModified string `xml:"getlastmodified"`
		ContentLen   string `xml:"getcontentlength"`
		ResourceType struct {
			Collection *struct{} `xml:"collection"`
		} `xml:"resourcetype"`
	}
	type DavResponse struct {
		Href     string `xml:"href"`
		PropStat []struct {
			Prop DavProp `xml:"prop"`
		} `xml:"propstat"`
	}
	type DavMultiStatus struct {
		Responses []DavResponse `xml:"response"`
	}

	var ms DavMultiStatus
	bodyBytes, _ := io.ReadAll(resp.Body)
	if err := xml.Unmarshal(bodyBytes, &ms); err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": fmt.Sprintf("XML parse: %v", err)})
		return
	}

	type FileObj struct {
		Key          string `json:"key"`
		LastModified string `json:"lastModified"`
		Size         int64  `json:"size"`
		IsDir        bool   `json:"isDir"`
	}

	// The request path for comparison (to skip the directory itself)
	reqPath := basePath + subPath
	if !strings.HasSuffix(reqPath, "/") {
		reqPath += "/"
	}

	var objects []FileObj
	for _, dr := range ms.Responses {
		href, _ := url.PathUnescape(dr.Href)
		// Skip the directory itself
		hrefTrimmed := strings.TrimSuffix(href, "/")
		reqTrimmed := strings.TrimSuffix(reqPath, "/")
		if hrefTrimmed == reqTrimmed || href == reqPath {
			continue
		}

		isDir := false
		var prop DavProp
		if len(dr.PropStat) > 0 {
			prop = dr.PropStat[0].Prop
			if prop.ResourceType.Collection != nil {
				isDir = true
			}
		}

		// Extract relative path from basePath
		relPath := href
		idx := strings.Index(href, basePath)
		if idx >= 0 {
			relPath = href[idx+len(basePath):]
		}

		var size int64
		if prop.ContentLen != "" {
			fmt.Sscanf(prop.ContentLen, "%d", &size)
		}

		// Parse lastModified
		lastMod := prop.LastModified
		if t, err := time.Parse(time.RFC1123, lastMod); err == nil {
			lastMod = t.Format(time.RFC3339)
		}

		objects = append(objects, FileObj{
			Key:          relPath,
			LastModified: lastMod,
			Size:         size,
			IsDir:        isDir,
		})
	}
	if objects == nil {
		objects = []FileObj{}
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"objects": objects, "path": subPath})
}

func (s *Server) handleWebDAVDelete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Key == "" {
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]string{"error": "key is required"})
		return
	}
	baseURL, user, password, basePath, err := s.webdavSettings()
	if err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	fileURL := baseURL + basePath + body.Key
	req, err := http.NewRequest("DELETE", fileURL, nil)
	if err != nil {
		w.WriteHeader(500)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	if user != "" {
		req.SetBasicAuth(user, password)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		w.WriteHeader(502)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	} else {
		w.WriteHeader(502)
		json.NewEncoder(w).Encode(map[string]string{"error": fmt.Sprintf("WebDAV DELETE returned HTTP %d", resp.StatusCode)})
	}
}

func (s *Server) handleWebDAVDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", 405)
		return
	}
	key := r.URL.Query().Get("key")
	if key == "" {
		http.Error(w, "key is required", 400)
		return
	}
	baseURL, user, password, basePath, err := s.webdavSettings()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}

	fileURL := baseURL + basePath + key
	req, err := http.NewRequest("GET", fileURL, nil)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if user != "" {
		req.SetBasicAuth(user, password)
	}
	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		http.Error(w, fmt.Sprintf("WebDAV GET returned HTTP %d", resp.StatusCode), 502)
		return
	}

	fileName := key
	if idx := strings.LastIndex(key, "/"); idx >= 0 {
		fileName = key[idx+1:]
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", fileName))
	if resp.ContentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	io.Copy(w, resp.Body)
}

func (s *Server) handleTestSMB(w http.ResponseWriter, r *http.Request) {
	settings, err := s.storage.GetSettings()
	if err != nil {
		http.Error(w, "Cannot read settings", 500)
		return
	}
	if settings.SMBPath == "" {
		http.Error(w, "SMB path not configured", 400)
		return
	}

	// Connect via net use and test UNC path accessibility
	testDir := settings.SMBPath
	mountRootPath := settings.SMBPath
	if strings.HasPrefix(settings.SMBPath, `\\`) {
		trimmed := strings.TrimPrefix(settings.SMBPath, `\\`)
		parts := strings.Split(trimmed, `\`)
		if len(parts) >= 2 {
			mountRootPath = `\\` + parts[0] + `\` + parts[1]
		}
	}

	if settings.SMBUser != "" && settings.SMBPassword != "" {
		server, share := parseSMBServerShare(mountRootPath)
		cleanupSMBConnections(server, share)
		err := connectSMBShare(mountRootPath, settings.SMBUser, settings.SMBPassword)
		if err != nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "error": fmt.Sprintf("Mount error: %v", err)})
			return
		}
		defer func() {
			disconnectSMBShare(mountRootPath)
		}()
		_ = server
		_ = share
	}

	_, err = os.Stat(testDir)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "error": fmt.Sprintf("Cannot access: %v", err)})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "message": fmt.Sprintf("SMB path accessible: %s", settings.SMBPath)})
}

func parseSMBServerShare(uncPath string) (string, string) {
	if !strings.HasPrefix(uncPath, `\\`) {
		return "", ""
	}
	trimmed := strings.TrimPrefix(uncPath, `\\`)
	parts := strings.Split(trimmed, `\`)
	if len(parts) < 2 {
		return "", ""
	}
	return parts[0], parts[1]
}

func cleanupSMBConnections(server, share string) {
	if server == "" {
		return
	}
	paths := []string{`\\` + server + `\` + share, `\\` + server + `\IPC$`}
	for _, p := range paths {
		cmd := exec.Command("net", "use", p, "/delete", "/y")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_, _ = cmd.CombinedOutput()
	}
}

func connectSMBShare(mountRootPath, user, password string) error {
	cmd := exec.Command("net", "use", mountRootPath, password, "/user:"+user, "/persistent:no")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v — %s", err, string(out))
	}
	return nil
}

func disconnectSMBShare(mountRootPath string) {
	dc := exec.Command("net", "use", mountRootPath, "/delete", "/y")
	dc.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	dc.Run()
}

func (s *Server) handleTestWebDAV(w http.ResponseWriter, r *http.Request) {
	settings, err := s.storage.GetSettings()
	if err != nil {
		http.Error(w, "Cannot read settings", 500)
		return
	}
	if settings.WebDAVURL == "" {
		http.Error(w, "WebDAV URL not configured", 400)
		return
	}

	// Try PROPFIND on the root to test connectivity
	req, err := http.NewRequest("PROPFIND", strings.TrimSuffix(settings.WebDAVURL, "/")+"/", nil)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	req.Header.Set("Depth", "0")
	if settings.WebDAVUser != "" {
		req.SetBasicAuth(settings.WebDAVUser, settings.WebDAVPassword)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "error": fmt.Sprintf("Connection error: %v", err)})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "message": fmt.Sprintf("WebDAV OK (HTTP %d): %s", resp.StatusCode, settings.WebDAVURL)})
	} else {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "error": fmt.Sprintf("WebDAV returned HTTP %d", resp.StatusCode)})
	}
}

func (s *Server) getAPIKey() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.apiKey
}

func (s *Server) setAPIKey(key string) {
	s.mu.Lock()
	s.apiKey = key
	s.mu.Unlock()
}

func generateSecureKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("nodax_%d", time.Now().UnixNano())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func isWithinBase(basePath, targetPath string, allowEqual bool) bool {
	base := filepath.Clean(basePath)
	target := filepath.Clean(targetPath)
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return allowEqual
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return !filepath.IsAbs(rel)
}

func sanitizeSettings(settings storage.Settings) storage.Settings {
	settings.ApiKey = ""
	settings.TelegramBotToken = ""
	settings.S3AccessKey = ""
	settings.S3SecretKey = ""
	settings.SMBUser = ""
	settings.SMBPassword = ""
	settings.WebDAVUser = ""
	settings.WebDAVPassword = ""
	return settings
}

func toFloat(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}
