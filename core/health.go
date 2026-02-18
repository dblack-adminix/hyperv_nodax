package core

import (
	"fmt"
	"net/http"
	"nodax/storage"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// HealthStatus — статус одной проверки
type HealthStatus struct {
	Name    string `json:"name"`    // Имя проверки
	Status  string `json:"status"`  // ok / warning / error
	Message string `json:"message"` // Описание
	Value   string `json:"value"`   // Значение (например, "45.2 GB free")
}

// HealthReport — полный отчёт о здоровье системы
type HealthReport struct {
	Timestamp string         `json:"timestamp"`
	Overall   string         `json:"overall"` // ok / warning / error
	Checks    []HealthStatus `json:"checks"`
}

// HealthChecker — сервис мониторинга здоровья
type HealthChecker struct {
	logger   *storage.LoggerService
	notifier *Notifier
	mu       sync.Mutex
	last     *HealthReport
	bgOnce   sync.Once
}

func NewHealthChecker(logger *storage.LoggerService, notifier *Notifier) *HealthChecker {
	return &HealthChecker{
		logger:   logger,
		notifier: notifier,
	}
}

// StartBackgroundChecks запускает фоновый цикл проверок каждые 30 сек
func (hc *HealthChecker) StartBackgroundChecks() {
	hc.bgOnce.Do(func() {
		go func() {
			// Первая проверка сразу
			hc.RunAllChecks()
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				hc.RunAllChecks()
			}
		}()
	})
}

// GetCachedReport возвращает последний кэшированный отчёт (мгновенно)
func (hc *HealthChecker) GetCachedReport() *HealthReport {
	hc.mu.Lock()
	defer hc.mu.Unlock()
	return hc.last
}

// RunAllChecks выполняет все проверки ПАРАЛЛЕЛЬНО и возвращает отчёт
func (hc *HealthChecker) RunAllChecks() HealthReport {
	report := HealthReport{
		Timestamp: time.Now().Format("2006-01-02 15:04:05"),
		Overall:   "ok",
	}

	var settings storage.Settings
	if hc.logger != nil {
		settings, _ = hc.logger.GetSettings()
	}

	// Запускаем все проверки параллельно
	type checkResult struct {
		checks []HealthStatus
		order  int
	}
	ch := make(chan checkResult, 5)

	go func() { ch <- checkResult{checks: hc.checkAllDisks(), order: 0} }()
	go func() { ch <- checkResult{checks: []HealthStatus{hc.checkS3(settings)}, order: 1} }()
	go func() { ch <- checkResult{checks: []HealthStatus{hc.checkService()}, order: 2} }()
	go func() { ch <- checkResult{checks: []HealthStatus{hc.checkAPI(settings.ServerPort)}, order: 3} }()
	go func() { ch <- checkResult{checks: []HealthStatus{hc.checkHyperV()}, order: 4} }()

	// Собираем результаты
	results := make([]checkResult, 0, 5)
	for i := 0; i < 5; i++ {
		results = append(results, <-ch)
	}

	// Сортируем по order чтобы порядок был стабильный
	for i := 0; i < len(results)-1; i++ {
		for j := i + 1; j < len(results); j++ {
			if results[i].order > results[j].order {
				results[i], results[j] = results[j], results[i]
			}
		}
	}

	for _, r := range results {
		report.Checks = append(report.Checks, r.checks...)
	}

	// Определяем общий статус
	for _, c := range report.Checks {
		if c.Status == "error" {
			report.Overall = "error"
			break
		}
		if c.Status == "warning" && report.Overall != "error" {
			report.Overall = "warning"
		}
	}

	// Отправляем Telegram алерт если есть проблемы
	hc.mu.Lock()
	prevOverall := ""
	if hc.last != nil {
		prevOverall = hc.last.Overall
	}
	hc.last = &report
	hc.mu.Unlock()

	// Алерт только при ухудшении (не спамим повторно)
	if report.Overall != "ok" && prevOverall != report.Overall {
		hc.sendHealthAlert(report)
	}
	// Уведомление о восстановлении
	if report.Overall == "ok" && (prevOverall == "error" || prevOverall == "warning") {
		hc.sendHealthRecovery()
	}

	return report
}

// checkAllDisks проверяет свободное место на всех логических дисках системы
func (hc *HealthChecker) checkAllDisks() []HealthStatus {
	var results []HealthStatus

	// Получаем все логические диски через Windows API
	buf := make([]uint16, 256)
	n, err := windows.GetLogicalDriveStrings(uint32(len(buf)), &buf[0])
	if err != nil || n == 0 {
		// Fallback — проверяем только C:
		results = append(results, hc.checkDiskSpace("C:"))
		return results
	}

	// buf содержит строки вида "C:\\\0D:\\\0E:\\\0\0"
	drives := windows.UTF16ToString(buf[:n])
	// Парсим вручную — нуль-разделённые строки
	start := 0
	for i := 0; i < int(n); i++ {
		if buf[i] == 0 {
			if i > start {
				drive := string(windows.UTF16ToString(buf[start:i]))
				if len(drive) >= 2 {
					letter := strings.ToUpper(drive[:2]) // "C:"
					// Проверяем только фиксированные диски (тип 3 = DRIVE_FIXED)
					driveRoot := letter + "\\"
					rootPtr, _ := windows.UTF16PtrFromString(driveRoot)
					driveType := windows.GetDriveType(rootPtr)
					if driveType == windows.DRIVE_FIXED {
						results = append(results, hc.checkDiskSpace(letter))
					}
				}
			}
			start = i + 1
		}
	}

	_ = drives // используется выше через buf

	if len(results) == 0 {
		results = append(results, hc.checkDiskSpace("C:"))
	}

	return results
}

// checkDiskSpace проверяет свободное место на конкретном диске
func (hc *HealthChecker) checkDiskSpace(drive string) HealthStatus {
	name := fmt.Sprintf("Диск %s", drive)
	path := drive + "\\"

	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return HealthStatus{Name: name, Status: "error", Message: "Не удалось проверить диск", Value: "N/A"}
	}

	var freeBytesAvailable, totalBytes, totalFreeBytes uint64
	err = windows.GetDiskFreeSpaceEx(pathPtr, &freeBytesAvailable, &totalBytes, &totalFreeBytes)
	if err != nil {
		return HealthStatus{Name: name, Status: "error", Message: fmt.Sprintf("Диск недоступен: %v", err), Value: "N/A"}
	}

	freeGB := float64(freeBytesAvailable) / (1024 * 1024 * 1024)
	totalGB := float64(totalBytes) / (1024 * 1024 * 1024)
	usedPercent := 0.0
	if totalGB > 0 {
		usedPercent = ((totalGB - freeGB) / totalGB) * 100
	}

	value := fmt.Sprintf("%.1f GB свободно / %.1f GB всего (%.0f%% занято)", freeGB, totalGB, usedPercent)

	if freeGB < 5 {
		return HealthStatus{Name: name, Status: "error", Message: "Критически мало места!", Value: value}
	}
	if freeGB < 20 {
		return HealthStatus{Name: name, Status: "warning", Message: "Мало свободного места", Value: value}
	}
	return HealthStatus{Name: name, Status: "ok", Message: "Достаточно места", Value: value}
}

// checkS3 проверяет доступность S3 бакета
func (hc *HealthChecker) checkS3(settings storage.Settings) HealthStatus {
	name := "S3 хранилище"

	if !settings.S3Enabled {
		return HealthStatus{Name: name, Status: "ok", Message: "S3 отключён", Value: "—"}
	}

	cfg := S3Config{
		Enabled:   true,
		Endpoint:  settings.S3Endpoint,
		Region:    settings.S3Region,
		Bucket:    settings.S3Bucket,
		AccessKey: settings.S3AccessKey,
		SecretKey: settings.S3SecretKey,
		Prefix:    settings.S3Prefix,
	}

	uploader, err := NewS3Uploader(cfg)
	if err != nil {
		return HealthStatus{Name: name, Status: "error", Message: fmt.Sprintf("Ошибка конфигурации: %v", err), Value: settings.S3Endpoint}
	}

	err = uploader.TestConnection()
	if err != nil {
		return HealthStatus{Name: name, Status: "error", Message: fmt.Sprintf("Недоступен: %v", err), Value: settings.S3Endpoint}
	}

	return HealthStatus{Name: name, Status: "ok", Message: "Подключение успешно", Value: fmt.Sprintf("%s/%s", settings.S3Endpoint, settings.S3Bucket)}
}

// checkService проверяет статус Windows-службы NODAX
func (hc *HealthChecker) checkService() HealthStatus {
	name := "Служба NODAX"

	// Проверяем через sc query
	psPath := "C:\\Windows\\System32\\sc.exe"
	cmd := execCommand(psPath, "query", "NodaxHyperVBorg")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return HealthStatus{Name: name, Status: "warning", Message: "Служба не установлена или недоступна", Value: "N/A"}
	}

	outStr := string(output)
	if strings.Contains(outStr, "RUNNING") {
		return HealthStatus{Name: name, Status: "ok", Message: "Служба запущена", Value: "RUNNING"}
	}
	if strings.Contains(outStr, "STOPPED") {
		return HealthStatus{Name: name, Status: "error", Message: "Служба остановлена", Value: "STOPPED"}
	}
	if strings.Contains(outStr, "START_PENDING") || strings.Contains(outStr, "STOP_PENDING") {
		return HealthStatus{Name: name, Status: "warning", Message: "Служба в переходном состоянии", Value: "PENDING"}
	}

	return HealthStatus{Name: name, Status: "warning", Message: "Неизвестный статус", Value: strings.TrimSpace(outStr)}
}

// checkAPI проверяет доступность API
func (hc *HealthChecker) checkAPI(port string) HealthStatus {
	name := "API сервер"

	if port == "" {
		port = "9000"
	}

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://localhost:%s/api/v1/status", port))
	if err != nil {
		return HealthStatus{Name: name, Status: "error", Message: fmt.Sprintf("API недоступен: %v", err), Value: fmt.Sprintf("порт %s", port)}
	}
	defer resp.Body.Close()

	if resp.StatusCode == 200 {
		return HealthStatus{Name: name, Status: "ok", Message: "API отвечает", Value: fmt.Sprintf("порт %s — HTTP 200", port)}
	}

	return HealthStatus{Name: name, Status: "warning", Message: fmt.Sprintf("API вернул HTTP %d", resp.StatusCode), Value: fmt.Sprintf("порт %s", port)}
}

// checkHyperV проверяет доступность Hyper-V
func (hc *HealthChecker) checkHyperV() HealthStatus {
	name := "Hyper-V"

	psPath := "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe"
	cmd := execCommand(psPath,
		"-NoLogo", "-NoProfile", "-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-Command", `$count = (Get-VM -ErrorAction SilentlyContinue | Measure-Object).Count; Write-Output "OK:$count"`)
	cmd.SysProcAttr = &hiddenSysProcAttr

	output, err := cmd.CombinedOutput()
	if err != nil {
		return HealthStatus{Name: name, Status: "error", Message: "Hyper-V недоступен", Value: "N/A"}
	}

	outStr := strings.TrimSpace(string(output))
	if strings.HasPrefix(outStr, "OK:") {
		count := strings.TrimPrefix(outStr, "OK:")
		return HealthStatus{Name: name, Status: "ok", Message: "Hyper-V работает", Value: fmt.Sprintf("%s ВМ", count)}
	}

	return HealthStatus{Name: name, Status: "warning", Message: "Неожиданный ответ", Value: outStr}
}

// sendHealthAlert отправляет Telegram алерт о проблемах
func (hc *HealthChecker) sendHealthAlert(report HealthReport) {
	if hc.notifier == nil {
		return
	}

	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}

	var problems []string
	for _, c := range report.Checks {
		if c.Status == "error" || c.Status == "warning" {
			icon := "⚠️"
			if c.Status == "error" {
				icon = "🔴"
			}
			problems = append(problems, fmt.Sprintf("%s <b>%s</b>: %s\n   <code>%s</code>", icon, c.Name, c.Message, c.Value))
		}
	}

	if len(problems) == 0 {
		return
	}

	msg := fmt.Sprintf("🏥 <b>Health Check — проблемы обнаружены</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🕐 %s\n\n%s",
		hostname, report.Timestamp, strings.Join(problems, "\n\n"))

	_ = hc.notifier.SendTelegram(msg)
}

// sendHealthRecovery отправляет уведомление о восстановлении
func (hc *HealthChecker) sendHealthRecovery() {
	if hc.notifier == nil {
		return
	}

	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}

	msg := fmt.Sprintf("✅ <b>Health Check — всё в норме</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🕐 %s\n\n"+
		"Все проверки пройдены успешно.",
		hostname, time.Now().Format("2006-01-02 15:04:05"))

	_ = hc.notifier.SendTelegram(msg)
}

// helper: скрытое окно для exec
var hiddenSysProcAttr = syscall.SysProcAttr{
	HideWindow:    true,
	CreationFlags: 0x08000000,
}

func execCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	return cmd
}
