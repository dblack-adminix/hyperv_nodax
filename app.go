package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"nodax/api"
	"nodax/core"
	"nodax/storage"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/robfig/cron/v3"
	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx           context.Context
	logger        *storage.LoggerService
	service       *core.Service
	backupManager *core.BackupManager
	healthChecker *core.HealthChecker
	scheduler     *cron.Cron
	httpClient    *http.Client
	cachedApiKey  string
	cachedApiPort string
}

func NewApp() *App {
	return &App{
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
}

// generateAPIKey creates a random API key
func generateAPIKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	if err := a.Initialize(); err != nil {
		fmt.Printf("Ошибка инициализации: %v\n", err)
	}

	a.StartAPIServer()
	a.StartScheduler()
}

// Initialize инициализирует БД и базовые компоненты
func (a *App) Initialize() error {
	var err error
	a.logger, err = storage.InitDB()
	if err != nil {
		fmt.Printf("ВНИМАНИЕ: БД занята или недоступна (%v). Переход в режим КЛИЕНТА.\n", err)
		// Не возвращаем ошибку, чтобы приложение запустилось
	} else {
		fmt.Println("База данных успешно подключена")
		a.logger.LogInfo("SYSTEM", "", "NODAX Hyper-V Borg запущен. Версия 1.0.0")
	}

	// Инициализация сервиса ядра (работает даже если logger == nil)
	a.service = core.NewService(a.logger)
	if a.logger != nil {
		a.logger.LogInfo("SYSTEM", "", "Сервис Hyper-V инициализирован")
	}

	// Инициализация менеджера бэкапов
	a.backupManager = core.NewBackupManager(a.logger)
	if a.logger != nil {
		a.logger.LogInfo("SYSTEM", "", "Менеджер бэкапов инициализирован")
	}

	// Инициализация health checker
	notifier := core.NewNotifier(a.logger)
	a.healthChecker = core.NewHealthChecker(a.logger, notifier)

	// Инициализация планировщика
	a.scheduler = cron.New(cron.WithSeconds())

	return nil
}

// StartAPIServer запускает API сервер (ТОЛЬКО если БД доступна)
func (a *App) StartAPIServer() {
	if a.logger == nil || a.service == nil {
		return
	}

	go func() {
		server := api.NewServer(a.service, a.backupManager, a.logger, a.scheduler, a.healthChecker)

		settings, _ := a.logger.GetSettings()
		port := "9000"
		if settings.ServerPort != "" {
			port = settings.ServerPort
		}
		a.logger.LogInfo("SYSTEM", "", fmt.Sprintf("API сервер запущен на порту %s", port))
		server.Start(port)
	}()
}

// StartScheduler (ТОЛЬКО если БД доступна)
func (a *App) StartScheduler() {
	if a.scheduler == nil || a.logger == nil {
		return
	}

	schedules, err := a.logger.GetSchedules()
	if err != nil {
		a.logger.LogError("SCHEDULER", "", fmt.Errorf("Ошибка загрузки расписаний: %v", err))
		return
	}

	if len(schedules) == 0 {
		a.logger.LogInfo("SCHEDULER", "", "Нет активных расписаний бэкапов")
	} else {
		for _, schedule := range schedules {
			a.addScheduleJob(schedule)
		}
		a.logger.LogInfo("SCHEDULER", "", fmt.Sprintf("Загружено расписаний: %d", len(schedules)))
	}

	a.scheduler.Start()
	a.logger.LogInfo("SCHEDULER", "", "Планировщик запущен и готов к работе")
}

func (a *App) addScheduleJob(schedule storage.Schedule) {
	var vmList []string
	err := json.Unmarshal([]byte(schedule.VMList), &vmList)
	if err != nil {
		a.logger.LogError("SCHEDULER", "", fmt.Errorf("Ошибка парсинга VM списка для расписания %d: %v", schedule.ID, err))
		return
	}

	_, err = a.scheduler.AddFunc(schedule.CronString, func() {
		a.logger.LogInfo("SCHEDULER", "", fmt.Sprintf("Запущена задача по расписанию: %v → %s", vmList, schedule.Destination))
		for _, vmName := range vmList {
			a.logger.LogInfo("SCHEDULER", vmName, fmt.Sprintf("Начало запланированного бэкапа в %s", schedule.Destination))
			a.backupManager.BackupVMAsync(vmName, schedule.Destination)
		}
	})

	if err != nil {
		a.logger.LogError("SCHEDULER", "", fmt.Errorf("Ошибка добавления задачи: cron='%s', ошибка: %v", schedule.CronString, err))
	} else {
		a.logger.LogInfo("SCHEDULER", "", fmt.Sprintf("Добавлено расписание: cron='%s', VMs=%v, путь=%s", schedule.CronString, vmList, schedule.Destination))
	}
}

// --- Wails Methods & API Client Fallback ---

// Helper for API calls
func (a *App) apiRequest(method, path string, body interface{}, result interface{}) error {
	port := a.cachedServerPort()
	requestURL := fmt.Sprintf("http://localhost:%s/api/v1%s", port, path)
	var bodyReader io.Reader
	if body != nil {
		jsonBody, err := json.Marshal(body)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewBuffer(jsonBody)
	}

	req, err := http.NewRequest(method, requestURL, bodyReader)
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	// Use cached API key, fallback to env var, then default
	apiKey := a.cachedApiKey
	if apiKey == "" {
		apiKey = os.Getenv("NODAX_API_KEY")
	}
	if apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("API request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("API error: %s", resp.Status)
	}

	if result != nil {
		return json.NewDecoder(resp.Body).Decode(result)
	}
	return nil
}

func (a *App) GetVMs() ([]core.VM, error) {
	if a.service == nil {
		return nil, fmt.Errorf("service not initialized")
	}
	return a.service.GetVMs()
}

func (a *App) StartVM(vmName string) error {
	if a.service == nil {
		return fmt.Errorf("service not initialized")
	}
	return a.service.StartVM(vmName)
}

func (a *App) StopVM(vmName string) error {
	if a.service == nil {
		return fmt.Errorf("service not initialized")
	}
	return a.service.StopVM(vmName)
}

func (a *App) RestartVM(vmName string) error {
	if a.service == nil {
		return fmt.Errorf("service not initialized")
	}
	return a.service.RestartVM(vmName)
}

func (a *App) GetLogs(limit int) ([]storage.OperationLog, error) {
	if a.logger == nil {
		var logs []storage.OperationLog
		err := a.apiRequest("GET", "/logs", nil, &logs)
		return logs, err
	}
	return a.logger.GetLastLogs(limit)
}

func (a *App) GetVMsAPI() (any, error) {
	return a.GetVMs()
}

func (a *App) GetVMDetail(vmName string) (core.VMDetail, error) {
	if a.service == nil {
		return core.VMDetail{}, fmt.Errorf("service not initialized")
	}
	return a.service.GetVMDetail(vmName)
}

func (a *App) GetHostInfo() (core.HostInfo, error) {
	if a.service == nil {
		return core.HostInfo{}, fmt.Errorf("service not initialized")
	}
	return a.service.GetHostInfo()
}

func (a *App) CreateSnapshot(vmName, snapshotName string) error {
	if a.service == nil {
		return fmt.Errorf("service not initialized")
	}
	return a.service.CreateSnapshot(vmName, snapshotName)
}

func (a *App) RenameVM(oldName, newName string) error {
	if a.service == nil {
		return fmt.Errorf("service not initialized")
	}
	return a.service.RenameVM(oldName, newName)
}

func (a *App) DeleteVM(vmName string) error {
	if a.service == nil {
		return fmt.Errorf("service not initialized")
	}
	return a.service.DeleteVM(vmName)
}

func (a *App) DeployVM(name string, cpuCount int, ramGB int, storagePath string, switchName string, disksJSON string, osType string) error {
	if a.service == nil {
		return fmt.Errorf("service not initialized")
	}
	// Парсим массив размеров дисков из JSON
	var diskSizes []int
	if disksJSON != "" {
		json.Unmarshal([]byte(disksJSON), &diskSizes)
	}
	if len(diskSizes) == 0 {
		diskSizes = []int{127}
	}
	if osType == "" {
		osType = "windows"
	}
	return a.service.DeployVM(name, cpuCount, ramGB, storagePath, switchName, diskSizes, osType)
}

func (a *App) BackupNow(vmName, destination string) error {
	// В режиме клиента (БД занята службой) — всегда через API
	if a.logger == nil {
		return a.apiRequest("POST", fmt.Sprintf("/vm/%s/backup", vmName), map[string]string{
			"destination": destination,
		}, nil)
	}
	if a.backupManager == nil {
		return fmt.Errorf("backup manager not initialized")
	}
	a.backupManager.BackupVMAsync(vmName, destination)
	return nil
}

func (a *App) RestoreVM(archivePath, newVMName, restorePath string) error {
	if a.logger == nil {
		return a.apiRequest("POST", "/vm/restore", map[string]string{
			"archivePath": archivePath,
			"newVMName":   newVMName,
			"restorePath": restorePath,
		}, nil)
	}
	if a.backupManager == nil {
		return fmt.Errorf("backup manager not initialized")
	}
	return a.backupManager.RestoreVMAsync(archivePath, newVMName, restorePath)
}

func (a *App) ListBackups(backupDir string) ([]core.BackupFileInfo, error) {
	if a.logger == nil {
		var result []core.BackupFileInfo
		err := a.apiRequest("GET", fmt.Sprintf("/backups/list?dir=%s", url.QueryEscape(backupDir)), nil, &result)
		return result, err
	}
	if a.backupManager == nil {
		return nil, fmt.Errorf("backup manager not initialized")
	}
	return a.backupManager.ListBackups(backupDir)
}

func (a *App) BrowseDirectory(title string) (string, error) {
	dir, err := wailsrt.OpenDirectoryDialog(a.ctx, wailsrt.OpenDialogOptions{
		Title: title,
	})
	return dir, err
}

func (a *App) GetHealthReport() (core.HealthReport, error) {
	if a.logger == nil {
		var report core.HealthReport
		err := a.apiRequest("GET", "/health", nil, &report)
		return report, err
	}
	if a.healthChecker == nil {
		return core.HealthReport{}, fmt.Errorf("health checker not initialized")
	}
	// Запускаем фоновые проверки (один раз)
	a.healthChecker.StartBackgroundChecks()
	// Возвращаем кэш мгновенно
	cached := a.healthChecker.GetCachedReport()
	if cached != nil {
		return *cached, nil
	}
	// Если кэша ещё нет — первый вызов, запускаем синхронно
	return a.healthChecker.RunAllChecks(), nil
}

func (a *App) SetSchedule(cronString string, vmList []string, destination string) error {
	if a.logger == nil {
		vmListJSON, _ := json.Marshal(vmList)
		body := storage.Schedule{
			CronString:  cronString,
			VMList:      string(vmListJSON),
			Destination: destination,
			Enabled:     true,
		}
		return a.apiRequest("POST", "/schedules", body, nil)
	}

	vmListJSON, err := json.Marshal(vmList)
	if err != nil {
		return fmt.Errorf("failed to marshal VM list: %w", err)
	}

	schedule := &storage.Schedule{
		CronString:  cronString,
		VMList:      string(vmListJSON),
		Destination: destination,
		Enabled:     true,
	}

	err = a.logger.SaveSchedule(schedule)
	if err != nil {
		a.logger.LogError("CONFIG", "", fmt.Errorf("Ошибка сохранения расписания: %v", err))
		return err
	}

	a.logger.LogInfo("CONFIG", "", fmt.Sprintf("Создано новое расписание: cron='%s', VMs=%v, путь=%s", cronString, vmList, destination))
	a.addScheduleJob(*schedule)

	return nil
}

func (a *App) GetSchedules() ([]storage.Schedule, error) {
	if a.logger == nil {
		var schedules []storage.Schedule
		err := a.apiRequest("GET", "/schedules", nil, &schedules)
		return schedules, err
	}
	return a.logger.GetAllSchedules()
}

func (a *App) UpdateSchedule(id uint, cronString string, vmList []string, destination string) error {
	vmListJSON, err := json.Marshal(vmList)
	if err != nil {
		return fmt.Errorf("failed to marshal VM list: %w", err)
	}

	if a.logger == nil {
		body := storage.Schedule{
			ID:          id,
			CronString:  cronString,
			VMList:      string(vmListJSON),
			Destination: destination,
			Enabled:     true,
		}
		return a.apiRequest("PUT", fmt.Sprintf("/schedules/%d", id), body, nil)
	}

	schedule := &storage.Schedule{
		ID:          id,
		CronString:  cronString,
		VMList:      string(vmListJSON),
		Destination: destination,
		Enabled:     true,
	}

	err = a.logger.SaveSchedule(schedule)
	if err != nil {
		a.logger.LogError("CONFIG", "", fmt.Errorf("Ошибка обновления расписания: %v", err))
		return err
	}

	a.logger.LogInfo("CONFIG", "", fmt.Sprintf("Обновлено расписание ID=%d: cron='%s', VMs=%v, путь=%s", id, cronString, vmList, destination))

	// Restart scheduler to pick up changes
	if a.scheduler != nil {
		a.scheduler.Stop()
		a.scheduler = cron.New(cron.WithSeconds())
		a.StartScheduler()
	}

	return nil
}

func (a *App) DeleteSchedule(id uint) error {
	if a.logger == nil {
		return a.apiRequest("DELETE", fmt.Sprintf("/schedules/%d", id), nil, nil)
	}
	a.logger.LogInfo("CONFIG", "", fmt.Sprintf("Удалено расписание ID=%d", id))
	return a.logger.DeleteSchedule(id)
}

func (a *App) GetSettings() (storage.Settings, error) {
	if a.logger == nil {
		var settings storage.Settings
		err := a.apiRequest("GET", "/settings", nil, &settings)
		if err != nil {
			return storage.Settings{Mode: "standalone", ServerPort: "9000", Theme: "dark", RetentionCount: 3}, nil
		}
		// Cache the API key for subsequent requests
		if settings.ApiKey != "" {
			a.cachedApiKey = settings.ApiKey
		}
		if settings.ServerPort != "" {
			a.cachedApiPort = settings.ServerPort
		}
		return settings, nil
	}
	settings, err := a.logger.GetSettings()
	if err != nil {
		return storage.Settings{}, err
	}
	if settings.ApiKey != "" {
		a.cachedApiKey = settings.ApiKey
	}
	if settings.ServerPort != "" {
		a.cachedApiPort = settings.ServerPort
	}
	return settings, nil
}

func (a *App) cachedServerPort() string {
	if a.cachedApiPort != "" {
		return a.cachedApiPort
	}
	if p := os.Getenv("NODAX_API_PORT"); p != "" {
		return p
	}
	return "9000"
}

func (a *App) SaveSettings(mode string, apiKey string, serverPort string, theme string, retentionCount int, archiver string, compressionLevel int, tgBotToken string, tgChatID string, tgEnabled bool, tgOnlyErrors bool, s3Enabled bool, s3Endpoint string, s3Region string, s3Bucket string, s3AccessKey string, s3SecretKey string, s3Prefix string, s3RetentionCount int, backupPath string, smbEnabled bool, smbPath string, smbUser string, smbPassword string, webdavEnabled bool, webdavURL string, webdavUser string, webdavPassword string, webdavPath string, swaggerEnabled bool) error {
	if retentionCount < 1 {
		retentionCount = 3
	}
	if archiver == "" {
		archiver = "zip"
	}
	if compressionLevel < 0 || compressionLevel > 9 {
		compressionLevel = 5
	}
	// Auto-generate API key if empty
	if apiKey == "" {
		apiKey = generateAPIKey()
	}

	if a.logger == nil {
		// Сначала получаем текущие настройки для API ключа (GET /settings публичный)
		var current storage.Settings
		_ = a.apiRequest("GET", "/settings", nil, &current)
		if current.ApiKey != "" {
			a.cachedApiKey = current.ApiKey
		}

		// Merge with current settings
		body := current
		body.Mode = mode
		if apiKey != "" {
			body.ApiKey = apiKey
		}
		if serverPort != "" {
			body.ServerPort = serverPort
		}
		if theme != "" {
			body.Theme = theme
		}
		body.RetentionCount = retentionCount
		body.Archiver = archiver
		body.CompressionLevel = compressionLevel
		if tgBotToken != "" {
			body.TelegramBotToken = tgBotToken
		}
		if tgChatID != "" {
			body.TelegramChatID = tgChatID
		}
		body.TelegramEnabled = tgEnabled
		body.TelegramOnlyErrors = tgOnlyErrors
		body.S3Enabled = s3Enabled
		if s3Endpoint != "" {
			body.S3Endpoint = s3Endpoint
		}
		if s3Region != "" {
			body.S3Region = s3Region
		}
		if s3Bucket != "" {
			body.S3Bucket = s3Bucket
		}
		if s3AccessKey != "" {
			body.S3AccessKey = s3AccessKey
		}
		if s3SecretKey != "" {
			body.S3SecretKey = s3SecretKey
		}
		body.S3Prefix = s3Prefix
		body.S3RetentionCount = s3RetentionCount
		body.BackupPath = backupPath
		body.SMBEnabled = smbEnabled
		body.SMBPath = smbPath
		body.SMBUser = smbUser
		body.SMBPassword = smbPassword
		body.WebDAVEnabled = webdavEnabled
		body.WebDAVURL = webdavURL
		body.WebDAVUser = webdavUser
		body.WebDAVPassword = webdavPassword
		body.WebDAVPath = webdavPath
		body.SwaggerEnabled = swaggerEnabled

		err := a.apiRequest("POST", "/settings", body, nil)
		if err == nil && apiKey != "" {
			a.cachedApiKey = apiKey
		}
		return err
	}

	// Merge with existing settings
	existing, _ := a.logger.GetSettings()
	existing.Mode = mode
	if apiKey != "" {
		existing.ApiKey = apiKey
	}
	if serverPort != "" {
		existing.ServerPort = serverPort
	}
	if theme != "" {
		existing.Theme = theme
	}
	existing.RetentionCount = retentionCount
	existing.Archiver = archiver
	existing.CompressionLevel = compressionLevel
	if tgBotToken != "" {
		existing.TelegramBotToken = tgBotToken
	}
	if tgChatID != "" {
		existing.TelegramChatID = tgChatID
	}
	existing.TelegramEnabled = tgEnabled
	existing.TelegramOnlyErrors = tgOnlyErrors
	existing.S3Enabled = s3Enabled
	if s3Endpoint != "" {
		existing.S3Endpoint = s3Endpoint
	}
	if s3Region != "" {
		existing.S3Region = s3Region
	}
	if s3Bucket != "" {
		existing.S3Bucket = s3Bucket
	}
	if s3AccessKey != "" {
		existing.S3AccessKey = s3AccessKey
	}
	if s3SecretKey != "" {
		existing.S3SecretKey = s3SecretKey
	}
	existing.S3Prefix = s3Prefix
	existing.S3RetentionCount = s3RetentionCount
	existing.BackupPath = backupPath
	existing.SMBEnabled = smbEnabled
	existing.SMBPath = smbPath
	existing.SMBUser = smbUser
	existing.SMBPassword = smbPassword
	existing.WebDAVEnabled = webdavEnabled
	existing.WebDAVURL = webdavURL
	existing.WebDAVUser = webdavUser
	existing.WebDAVPassword = webdavPassword
	existing.WebDAVPath = webdavPath
	existing.SwaggerEnabled = swaggerEnabled

	err := a.logger.SaveSettings(&existing)
	if err != nil {
		a.logger.LogError("CONFIG", "", fmt.Errorf("Ошибка сохранения настроек: %v", err))
		return err
	}

	a.logger.LogInfo("CONFIG", "", fmt.Sprintf("Настройки обновлены: режим=%s, архиватор=%s, сжатие=%d", mode, archiver, compressionLevel))
	return nil
}

func (a *App) TestTelegram(botToken string, chatID string) error {
	notifier := &core.Notifier{}
	return notifier.SendTelegramDirect(botToken, chatID, "✅ <b>NODAX</b> — тестовое уведомление работает!")
}

func (a *App) TestS3(endpoint string, region string, bucket string, accessKey string, secretKey string, prefix string) error {
	cfg := core.S3Config{
		Enabled:   true,
		Endpoint:  endpoint,
		Region:    region,
		Bucket:    bucket,
		AccessKey: accessKey,
		SecretKey: secretKey,
		Prefix:    prefix,
	}
	uploader, err := core.NewS3Uploader(cfg)
	if err != nil {
		return err
	}
	return uploader.TestConnection()
}

func (a *App) TestSMB(smbPath string, smbUser string, smbPassword string) error {
	if smbPath == "" {
		return fmt.Errorf("UNC путь не указан")
	}
	// Extract \\server\share root for net use
	mountRootPath := smbPath
	if strings.HasPrefix(smbPath, `\\`) {
		trimmed := strings.TrimPrefix(smbPath, `\\`)
		parts := strings.Split(trimmed, `\`)
		if len(parts) >= 2 {
			mountRootPath = `\\` + parts[0] + `\` + parts[1]
		}
	}
	if smbUser != "" && smbPassword != "" {
		// Cleanup stale connections
		server, share := "", ""
		if strings.HasPrefix(mountRootPath, `\\`) {
			trimmed := strings.TrimPrefix(mountRootPath, `\\`)
			parts := strings.Split(trimmed, `\`)
			if len(parts) >= 2 {
				server, share = parts[0], parts[1]
			}
		}
		if server != "" {
			paths := []string{`\\` + server + `\` + share, `\\` + server + `\IPC$`}
			for _, p := range paths {
				dc := exec.Command("net", "use", p, "/delete", "/y")
				dc.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
				dc.Run()
			}
		}
		cmd := exec.Command("net", "use", mountRootPath, smbPassword, "/user:"+smbUser, "/persistent:no")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("ошибка подключения: %v — %s", err, string(out))
		}
		defer func() {
			dc := exec.Command("net", "use", mountRootPath, "/delete", "/y")
			dc.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			dc.Run()
		}()
	}
	_, err := os.Stat(smbPath)
	if err != nil {
		return fmt.Errorf("путь недоступен: %v", err)
	}
	return nil
}

func (a *App) TestWebDAV(webdavURL string, webdavUser string, webdavPassword string) error {
	if webdavURL == "" {
		return fmt.Errorf("WebDAV URL не указан")
	}
	req, err := http.NewRequest("PROPFIND", strings.TrimSuffix(webdavURL, "/")+"/", nil)
	if err != nil {
		return fmt.Errorf("ошибка создания запроса: %v", err)
	}
	req.Header.Set("Depth", "0")
	if webdavUser != "" {
		req.SetBasicAuth(webdavUser, webdavPassword)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ошибка подключения: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("WebDAV вернул HTTP %d", resp.StatusCode)
	}
	return nil
}

func (a *App) GetBackupLogs() (string, error) {
	if a.logger == nil {
		var logsStr struct {
			Content string `json:"content"`
		}
		err := a.apiRequest("GET", "/backups/logs", nil, &logsStr)
		if err != nil {
			return "", err
		}
		return logsStr.Content, nil
	}

	// Read local file
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	logPath := filepath.Join(filepath.Dir(exePath), "logs", "backups.log")

	content, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "No backup logs found yet.", nil
		}
		return "", err
	}

	return string(content), nil
}

func (a *App) PurgeLogs() error {
	if a.logger == nil {
		return a.apiRequest("POST", "/logs/purge", nil, nil)
	}
	return a.logger.PurgeLogs()
}

func (a *App) GetLogCount() int {
	if a.logger == nil {
		var result struct {
			Count int `json:"count"`
		}
		_ = a.apiRequest("GET", "/logs/count", nil, &result)
		return result.Count
	}
	return a.logger.GetLogCount()
}

// --- Service Management ---

type ServiceInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Status      string `json:"status"`
}

// hiddenCmd creates an exec.Command that does not flash a terminal window
func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd
}

func (a *App) GetServiceStatus() ServiceInfo {
	info := ServiceInfo{
		Name:        "NODAXHyperVBorg",
		DisplayName: "NODAX Hyper-V Borg Server",
		Status:      "Unknown",
	}

	cmd := hiddenCmd("powershell", "-NoProfile", "-Command",
		"(Get-Service -Name 'NODAXHyperVBorg' -ErrorAction SilentlyContinue).Status")
	out, err := cmd.Output()
	if err != nil {
		info.Status = "NotInstalled"
		return info
	}

	status := strings.TrimSpace(string(out))
	switch status {
	case "Running":
		info.Status = "Running"
	case "Stopped":
		info.Status = "Stopped"
	case "StartPending":
		info.Status = "Starting"
	case "StopPending":
		info.Status = "Stopping"
	default:
		if status == "" {
			info.Status = "NotInstalled"
		} else {
			info.Status = status
		}
	}
	return info
}

func (a *App) StartServiceCmd() error {
	cmd := hiddenCmd("powershell", "-NoProfile", "-Command",
		"Start-Service -Name 'NODAXHyperVBorg'")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("start service: %s (%v)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func (a *App) StopServiceCmd() error {
	cmd := hiddenCmd("powershell", "-NoProfile", "-Command",
		"Stop-Service -Name 'NODAXHyperVBorg' -Force")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("stop service: %s (%v)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func (a *App) RestartServiceCmd() error {
	cmd := hiddenCmd("powershell", "-NoProfile", "-Command",
		"Restart-Service -Name 'NODAXHyperVBorg' -Force")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("restart service: %s (%v)", strings.TrimSpace(string(out)), err)
	}
	return nil
}
