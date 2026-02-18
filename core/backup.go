package core

import (
	"archive/tar"
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"nodax/storage"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/klauspost/compress/zstd"
)

// BackupManager - сервис для управления бэкапами
type BackupManager struct {
	logger        *storage.LoggerService
	notifier      *Notifier
	mu            sync.Mutex
	activeBackups map[string]struct{}
}

func psQuote(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

// BackupTimingDetail holds detailed timing for each backup phase
type BackupTimingDetail struct {
	ExportDur   time.Duration
	ArchiveDur  time.Duration
	TotalDur    time.Duration
	ArchiveSize int64
	S3Dur       time.Duration
	SMBDur      time.Duration
	WebDAVDur   time.Duration
	CopyDur     time.Duration
}

func NewBackupManager(logger *storage.LoggerService) *BackupManager {
	return &BackupManager{
		logger:        logger,
		notifier:      NewNotifier(logger),
		activeBackups: make(map[string]struct{}),
	}
}

func (bm *BackupManager) tryStartBackup(vmName string) bool {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if _, exists := bm.activeBackups[vmName]; exists {
		return false
	}
	bm.activeBackups[vmName] = struct{}{}
	return true
}

func (bm *BackupManager) finishBackup(vmName string) {
	bm.mu.Lock()
	delete(bm.activeBackups, vmName)
	bm.mu.Unlock()
}

// getRetentionCount reads the retention setting from DB, defaults to 3
func (bm *BackupManager) getRetentionCount() int {
	if bm.logger == nil {
		return 3
	}
	settings, err := bm.logger.GetSettings()
	if err != nil || settings.RetentionCount < 1 {
		bm.logToFile("", "RETENTION", fmt.Sprintf("Используется лимит по умолчанию: 3 (err=%v, val=%d)", err, settings.RetentionCount))
		return 3
	}
	bm.logToFile("", "RETENTION", fmt.Sprintf("Лимит из настроек: %d", settings.RetentionCount))
	return settings.RetentionCount
}

// logToFile пишет сообщение в logs/backups.log
func (bm *BackupManager) logToFile(vmName, status, message string) {
	logDir := "logs"
	// Используем абсолютный путь относительно экзешника
	exePath, err := os.Executable()
	if err == nil {
		logDir = filepath.Join(filepath.Dir(exePath), "logs")
	}

	if err := os.MkdirAll(logDir, 0755); err != nil {
		fmt.Printf("Failed to create log dir: %v\n", err)
		return
	}

	logFile := filepath.Join(logDir, "backups.log")
	f, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Printf("Failed to open backup log: %v\n", err)
		return
	}
	defer f.Close()

	timestamp := time.Now().Format("2006-01-02 15:04:05")
	logLine := fmt.Sprintf("[%s] VM: %-15s | STATUS: %-10s | %s\n", timestamp, vmName, status, message)

	if _, err := f.WriteString(logLine); err != nil {
		fmt.Printf("Failed to write to backup log: %v\n", err)
	}
}

// getArchiverSettings возвращает тип архиватора и уровень сжатия из настроек
func (bm *BackupManager) getArchiverSettings() (string, int) {
	if bm.logger == nil {
		return "zip", 5
	}
	settings, err := bm.logger.GetSettings()
	if err != nil {
		return "zip", 5
	}
	archiver := settings.Archiver
	if archiver == "" {
		archiver = "zip"
	}
	level := settings.CompressionLevel
	if level < 0 || level > 9 {
		level = 5
	}
	return archiver, level
}

// find7zPath ищет 7z.exe в стандартных местах
func find7zPath() string {
	paths := []string{
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// archive7z архивирует папку с помощью 7-Zip
func (bm *BackupManager) archive7z(sourceDir, archivePath string, compressionLevel int) error {
	sevenZip := find7zPath()
	if sevenZip == "" {
		return fmt.Errorf("7-Zip не найден. Установите 7-Zip или используйте встроенный ZIP")
	}

	// 7z a -t7z -mx=N archive.7z sourceDir\*
	args := []string{
		"a",
		"-t7z",
		fmt.Sprintf("-mx=%d", compressionLevel),
		"-mmt=on", // многопоточность
		archivePath,
		filepath.Join(sourceDir, "*"),
	}

	cmd := exec.Command(sevenZip, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("7z error: %v, output: %s", err, string(output))
	}
	return nil
}

// archiveZstd архивирует папку в tar.zst с помощью Zstandard
func (bm *BackupManager) archiveZstd(sourceDir, archivePath string, compressionLevel int) error {
	if err := os.MkdirAll(filepath.Dir(archivePath), 0755); err != nil {
		return fmt.Errorf("failed to create target dir: %w", err)
	}

	outFile, err := os.Create(archivePath)
	if err != nil {
		return fmt.Errorf("failed to create archive: %w", err)
	}
	defer outFile.Close()

	// Map compression level 0-9 to zstd encoder level
	var level zstd.EncoderLevel
	switch {
	case compressionLevel <= 1:
		level = zstd.SpeedFastest
	case compressionLevel <= 5:
		level = zstd.SpeedDefault
	case compressionLevel <= 7:
		level = zstd.SpeedBetterCompression
	default:
		level = zstd.SpeedBestCompression
	}

	// Zstd writer
	zw, err := zstd.NewWriter(outFile, zstd.WithEncoderLevel(level))
	if err != nil {
		return fmt.Errorf("failed to create zstd writer: %w", err)
	}
	defer zw.Close()

	// Tar writer
	tw := tar.NewWriter(zw)
	defer tw.Close()

	err = filepath.Walk(sourceDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		relPath, err := filepath.Rel(sourceDir, path)
		if err != nil {
			return err
		}
		if relPath == "." {
			return nil
		}

		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(relPath)

		if err := tw.WriteHeader(header); err != nil {
			return err
		}

		if !info.IsDir() {
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			defer file.Close()
			_, err = io.Copy(tw, file)
			if err != nil {
				return err
			}
		}
		return nil
	})

	return err
}

// extractZstd распаковывает tar.zst архив
func (bm *BackupManager) extractZstd(archivePath, destDir string) error {
	inFile, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer inFile.Close()

	zr, err := zstd.NewReader(inFile)
	if err != nil {
		return fmt.Errorf("failed to create zstd reader: %w", err)
	}
	defer zr.Close()

	tr := tar.NewReader(zr)

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		targetPath := filepath.Join(destDir, filepath.FromSlash(header.Name))

		// Защита от path traversal
		if !strings.HasPrefix(filepath.Clean(targetPath), filepath.Clean(destDir)+string(os.PathSeparator)) {
			continue
		}

		switch header.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(targetPath, 0755)
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
				return err
			}
			outFile, err := os.Create(targetPath)
			if err != nil {
				return err
			}
			_, err = io.Copy(outFile, tr)
			outFile.Close()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// BackupVM выполняет экспорт ВМ и архивирование в отдельную папку для каждой ВМ
func (bm *BackupManager) BackupVM(vmName, destination string) error {
	if !bm.tryStartBackup(vmName) {
		return fmt.Errorf("backup already running for VM %s", vmName)
	}
	defer bm.finishBackup(vmName)

	startTime := time.Now()

	// Каждая ВМ в свою папку: destination/VMName/
	vmDestDir := filepath.Join(destination, vmName)

	// Создаем уникальную временную папку для экспорта
	safeVMName := strings.NewReplacer("\\", "_", "/", "_", ":", "_").Replace(vmName)
	tempDir := filepath.Join(os.TempDir(), fmt.Sprintf("nodax_backup_%s_%d", safeVMName, time.Now().UnixNano()))

	// Получаем настройки архиватора
	archiver, compressionLevel := bm.getArchiverSettings()

	// Логируем начало
	if bm.logger != nil {
		bm.logger.LogInfo("Backup", vmName, fmt.Sprintf("Начат бэкап в %s (архиватор: %s, сжатие: %d)", vmDestDir, archiver, compressionLevel))
	}
	bm.logToFile(vmName, "STARTED", fmt.Sprintf("Начат бэкап в: %s (архиватор: %s, сжатие: %d)", vmDestDir, archiver, compressionLevel))

	// 1. Export-VM
	exportStart := time.Now()
	exportRoot := tempDir
	err := bm.exportVM(vmName, exportRoot)
	if err != nil {
		if bm.logger != nil {
			bm.logger.LogError("Backup", vmName, err)
		}
		bm.logToFile(vmName, "ERROR", fmt.Sprintf("Ошибка экспорта: %v", err))
		if bm.notifier != nil {
			bm.notifier.NotifyBackupError(vmName, err)
		}
		os.RemoveAll(tempDir)
		return fmt.Errorf("export failed: %w", err)
	}
	exportPath := filepath.Join(exportRoot, vmName)
	if st, statErr := os.Stat(exportPath); statErr != nil || !st.IsDir() {
		exportPath = exportRoot
	}
	exportDur := time.Since(exportStart)
	bm.logToFile(vmName, "EXPORT_OK", fmt.Sprintf("Экспорт завершён за %v", exportDur))

	// 2. Архивируем в папку ВМ
	archiveStart := time.Now()
	timestamp := time.Now().Format("2006-01-02_15-04-05")
	var archiveFileName string
	var archivePath string

	os.MkdirAll(vmDestDir, 0755)
	switch archiver {
	case "7z":
		archiveFileName = fmt.Sprintf("%s_backup_%s.7z", vmName, timestamp)
		archivePath = filepath.Join(vmDestDir, archiveFileName)
		err = bm.archive7z(exportPath, archivePath, compressionLevel)
	case "zstd":
		archiveFileName = fmt.Sprintf("%s_backup_%s.tar.zst", vmName, timestamp)
		archivePath = filepath.Join(vmDestDir, archiveFileName)
		err = bm.archiveZstd(exportPath, archivePath, compressionLevel)
	default:
		archiveFileName = fmt.Sprintf("%s_backup_%s.zip", vmName, timestamp)
		archivePath = filepath.Join(vmDestDir, archiveFileName)
		err = bm.zipDirectory(exportPath, archivePath)
	}

	if err != nil {
		if bm.logger != nil {
			bm.logger.LogError("Backup", vmName, err)
		}
		bm.logToFile(vmName, "ERROR", fmt.Sprintf("Ошибка архивации: %v", err))
		if bm.notifier != nil {
			bm.notifier.NotifyBackupError(vmName, err)
		}
		os.RemoveAll(tempDir)
		return fmt.Errorf("archive failed: %w", err)
	}

	archiveDur := time.Since(archiveStart)
	bm.logToFile(vmName, "ARCHIVE_OK", fmt.Sprintf("Архивирование завершено за %v", archiveDur))

	// Get archive file size
	var archiveSize int64
	if fi, err := os.Stat(archivePath); err == nil {
		archiveSize = fi.Size()
	}

	// 3. Удаляем временную папку
	os.RemoveAll(tempDir)

	// 4. Ротация — удаляем старые бэкапы сверх лимита
	retentionCount := bm.getRetentionCount()
	bm.cleanupOldBackups(vmDestDir, vmName, retentionCount)

	// 5. S3 upload
	copyStart := time.Now()
	s3Dur := bm.uploadToS3(vmName, archivePath, archiveFileName)

	// 6. SMB upload (сетевая шара)
	smbDur := bm.uploadToSMB(vmName, archivePath, archiveFileName)

	// 7. WebDAV upload
	davDur := bm.uploadToWebDAV(vmName, archivePath, archiveFileName)
	copyDur := time.Since(copyStart)

	// Логируем успех
	duration := time.Since(startTime)
	if bm.logger != nil {
		bm.logger.LogInfo("Backup", vmName, fmt.Sprintf("Бэкап завершён за %v. Файл: %s", duration, archiveFileName))
	}
	bm.logToFile(vmName, "SUCCESS", fmt.Sprintf("Успешно завершен за %v. Файл: %s", duration, archiveFileName))

	// Telegram уведомление с детальным таймингом
	if bm.notifier != nil {
		detail := BackupTimingDetail{
			ExportDur:   exportDur,
			ArchiveDur:  archiveDur,
			TotalDur:    duration,
			ArchiveSize: archiveSize,
			S3Dur:       s3Dur,
			SMBDur:      smbDur,
			WebDAVDur:   davDur,
			CopyDur:     copyDur,
		}
		bm.notifier.NotifyBackupSuccessDetailed(vmName, archiveFileName, detail)
	}

	return nil
}

// uploadToS3 uploads the backup archive to S3 if configured
func (bm *BackupManager) uploadToS3(vmName, archivePath, archiveFileName string) time.Duration {
	start := time.Now()
	if bm.logger == nil {
		return 0
	}
	settings, err := bm.logger.GetSettings()
	if err != nil || !settings.S3Enabled {
		return 0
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

	// Add VM name to prefix
	if cfg.Prefix != "" {
		cfg.Prefix = cfg.Prefix + "/" + vmName
	} else {
		cfg.Prefix = vmName
	}

	uploader, err := NewS3Uploader(cfg)
	if err != nil {
		bm.logToFile(vmName, "S3_ERROR", fmt.Sprintf("Ошибка создания S3 клиента: %v", err))
		if bm.logger != nil {
			bm.logger.LogError("S3Upload", vmName, err)
		}
		if bm.notifier != nil {
			bm.notifier.NotifyS3Error(vmName, err)
		}
		return 0
	}

	bm.logToFile(vmName, "S3_UPLOAD", fmt.Sprintf("Загрузка на S3: %s -> %s/%s", archiveFileName, cfg.Bucket, cfg.Prefix))
	if bm.logger != nil {
		bm.logger.LogInfo("S3Upload", vmName, fmt.Sprintf("Начата загрузка на S3: %s", archiveFileName))
	}

	key, err := uploader.UploadFile(archivePath)
	if err != nil {
		bm.logToFile(vmName, "S3_ERROR", fmt.Sprintf("Ошибка загрузки на S3: %v", err))
		if bm.logger != nil {
			bm.logger.LogError("S3Upload", vmName, err)
		}
		if bm.notifier != nil {
			bm.notifier.NotifyS3Error(vmName, err)
		}
		return 0
	}

	s3Path := fmt.Sprintf("s3://%s/%s", cfg.Bucket, key)
	bm.logToFile(vmName, "S3_OK", fmt.Sprintf("Загружено на S3: %s", s3Path))
	if bm.logger != nil {
		bm.logger.LogInfo("S3Upload", vmName, fmt.Sprintf("Загружено на S3: %s", s3Path))
	}
	if bm.notifier != nil {
		bm.notifier.NotifyS3Upload(vmName, s3Path)
	}

	// S3 retention: cleanup old archives
	if settings.S3RetentionCount > 0 {
		prefix := cfg.Prefix + "/"
		deleted, err := uploader.CleanupOldFiles(prefix, settings.S3RetentionCount)
		if err != nil {
			bm.logToFile(vmName, "S3_WARN", fmt.Sprintf("Ошибка очистки старых архивов S3: %v", err))
		} else if deleted > 0 {
			msg := fmt.Sprintf("S3 ротация: удалено %d старых архивов, оставлено %d", deleted, settings.S3RetentionCount)
			bm.logToFile(vmName, "S3_CLEANUP", msg)
			if bm.logger != nil {
				bm.logger.LogInfo("S3Cleanup", vmName, msg)
			}
			if bm.notifier != nil {
				bm.notifier.NotifyS3Cleanup(vmName, deleted, settings.S3RetentionCount)
			}
		}
	}
	return time.Since(start)
}

// uploadToSMB copies the backup archive to a network share (SMB/CIFS) if configured
func (bm *BackupManager) uploadToSMB(vmName, archivePath, archiveFileName string) time.Duration {
	start := time.Now()
	if bm.logger == nil {
		return 0
	}
	settings, err := bm.logger.GetSettings()
	if err != nil || !settings.SMBEnabled || settings.SMBPath == "" {
		return 0
	}

	smbPath := settings.SMBPath
	mountRootPath := smbPath
	if strings.HasPrefix(smbPath, `\\`) {
		trimmed := strings.TrimPrefix(smbPath, `\\`)
		parts := strings.Split(trimmed, `\`)
		if len(parts) >= 2 {
			mountRootPath = `\\` + parts[0] + `\` + parts[1]
		}
	}

	// Connect via net use (visible to Go os.* unlike New-PSDrive)
	if settings.SMBUser != "" && settings.SMBPassword != "" {
		server, share := parseSMBServerShare(mountRootPath)
		bm.cleanupSMBConnections(server, share)
		if err := bm.netUseConnect(mountRootPath, settings.SMBUser, settings.SMBPassword); err != nil {
			bm.logToFile(vmName, "SMB_ERROR", fmt.Sprintf("Ошибка подключения к шаре: %v", err))
			if bm.logger != nil {
				bm.logger.LogError("SMBUpload", vmName, fmt.Errorf("mount error: %v", err))
			}
			return 0
		}
		defer bm.netUseDisconnect(mountRootPath)
	}

	// Create VM subfolder on share
	destDir := filepath.Join(smbPath, vmName)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		bm.logToFile(vmName, "SMB_ERROR", fmt.Sprintf("Ошибка создания папки на шаре: %v", err))
		if bm.logger != nil {
			bm.logger.LogError("SMBUpload", vmName, err)
		}
		return 0
	}

	destPath := filepath.Join(destDir, archiveFileName)
	bm.logToFile(vmName, "SMB_UPLOAD", fmt.Sprintf("Копирование на шару: %s -> %s", archiveFileName, destPath))
	if bm.logger != nil {
		bm.logger.LogInfo("SMBUpload", vmName, fmt.Sprintf("Начато копирование на шару: %s", destPath))
	}

	// Copy file
	srcFile, err := os.Open(archivePath)
	if err != nil {
		bm.logToFile(vmName, "SMB_ERROR", fmt.Sprintf("Ошибка открытия архива: %v", err))
		return 0
	}
	defer srcFile.Close()

	dstFile, err := os.Create(destPath)
	if err != nil {
		bm.logToFile(vmName, "SMB_ERROR", fmt.Sprintf("Ошибка создания файла на шаре: %v", err))
		if bm.logger != nil {
			bm.logger.LogError("SMBUpload", vmName, err)
		}
		return 0
	}
	defer dstFile.Close()

	if _, err := io.Copy(dstFile, srcFile); err != nil {
		bm.logToFile(vmName, "SMB_ERROR", fmt.Sprintf("Ошибка копирования на шару: %v", err))
		if bm.logger != nil {
			bm.logger.LogError("SMBUpload", vmName, err)
		}
		return 0
	}

	bm.logToFile(vmName, "SMB_OK", fmt.Sprintf("Скопировано на шару: %s", destPath))
	if bm.logger != nil {
		bm.logger.LogInfo("SMBUpload", vmName, fmt.Sprintf("Скопировано на шару: %s", destPath))
	}
	if bm.notifier != nil {
		bm.notifier.NotifySMBUpload(vmName, destPath)
	}
	return time.Since(start)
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

func (bm *BackupManager) cleanupSMBConnections(server, share string) {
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

func (bm *BackupManager) netUseConnect(mountRootPath, user, password string) error {
	cmd := exec.Command("net", "use", mountRootPath, password, "/user:"+user, "/persistent:no")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("net use connect error: %v — %s", err, string(out))
	}
	return nil
}

func (bm *BackupManager) netUseDisconnect(mountRootPath string) {
	cmd := exec.Command("net", "use", mountRootPath, "/delete", "/y")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_, _ = cmd.CombinedOutput()
}

// uploadToWebDAV uploads the backup archive to WebDAV if configured
func (bm *BackupManager) uploadToWebDAV(vmName, archivePath, archiveFileName string) time.Duration {
	start := time.Now()
	if bm.logger == nil {
		return 0
	}
	settings, err := bm.logger.GetSettings()
	if err != nil || !settings.WebDAVEnabled || settings.WebDAVURL == "" {
		return 0
	}

	// Build remote URL: base/path/vmName/filename
	baseURL := strings.TrimSuffix(settings.WebDAVURL, "/")
	remotePath := strings.TrimSpace(settings.WebDAVPath)
	if remotePath == "" {
		remotePath = "/"
	}

	// Normalize path and ensure VM subfolder exists.
	parts := make([]string, 0, 8)
	for _, p := range strings.Split(strings.Trim(remotePath, "/"), "/") {
		p = strings.TrimSpace(p)
		if p != "" {
			parts = append(parts, p)
		}
	}
	parts = append(parts, vmName)

	// Create path recursively to avoid HTTP 409 when parent folders are missing.
	if err := bm.webdavEnsureDirs(baseURL, parts, settings.WebDAVUser, settings.WebDAVPassword); err != nil {
		errMsg := fmt.Sprintf("Ошибка создания WebDAV директорий: %v", err)
		bm.logToFile(vmName, "WEBDAV_ERROR", errMsg)
		if bm.logger != nil {
			bm.logger.LogError("WebDAVUpload", vmName, fmt.Errorf("%s", errMsg))
		}
		if bm.notifier != nil {
			bm.notifier.NotifyWebDAVError(vmName, fmt.Errorf("%s", errMsg))
		}
		return 0
	}

	escapedParts := make([]string, 0, len(parts)+1)
	for _, p := range parts {
		escapedParts = append(escapedParts, url.PathEscape(p))
	}
	vmDirURL := baseURL + "/" + strings.Join(escapedParts, "/") + "/"

	// Upload file via PUT
	fileURL := vmDirURL + url.PathEscape(archiveFileName)

	bm.logToFile(vmName, "WEBDAV_UPLOAD", fmt.Sprintf("Загрузка на WebDAV: %s", fileURL))
	if bm.logger != nil {
		bm.logger.LogInfo("WebDAVUpload", vmName, fmt.Sprintf("Начата загрузка на WebDAV: %s", fileURL))
	}

	srcFile, err := os.Open(archivePath)
	if err != nil {
		bm.logToFile(vmName, "WEBDAV_ERROR", fmt.Sprintf("Ошибка открытия архива: %v", err))
		return 0
	}
	defer srcFile.Close()

	fi, err := srcFile.Stat()
	if err != nil {
		bm.logToFile(vmName, "WEBDAV_ERROR", fmt.Sprintf("Ошибка stat архива: %v", err))
		return 0
	}

	req, err := http.NewRequest("PUT", fileURL, srcFile)
	if err != nil {
		bm.logToFile(vmName, "WEBDAV_ERROR", fmt.Sprintf("Ошибка создания запроса: %v", err))
		return 0
	}
	req.ContentLength = fi.Size()
	req.Header.Set("Content-Type", "application/octet-stream")
	if settings.WebDAVUser != "" {
		req.SetBasicAuth(settings.WebDAVUser, settings.WebDAVPassword)
	}

	client := &http.Client{Timeout: 0} // no timeout for large files
	resp, err := client.Do(req)
	if err != nil {
		bm.logToFile(vmName, "WEBDAV_ERROR", fmt.Sprintf("Ошибка загрузки на WebDAV: %v", err))
		if bm.logger != nil {
			bm.logger.LogError("WebDAVUpload", vmName, err)
		}
		return 0
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		bm.logToFile(vmName, "WEBDAV_OK", fmt.Sprintf("Загружено на WebDAV: %s (HTTP %d)", fileURL, resp.StatusCode))
		if bm.logger != nil {
			bm.logger.LogInfo("WebDAVUpload", vmName, fmt.Sprintf("Загружено на WebDAV: %s", fileURL))
		}
		if bm.notifier != nil {
			bm.notifier.NotifyWebDAVUpload(vmName, fileURL)
		}
	} else {
		errMsg := fmt.Sprintf("WebDAV ответил HTTP %d для %s", resp.StatusCode, fileURL)
		bm.logToFile(vmName, "WEBDAV_ERROR", errMsg)
		if bm.logger != nil {
			bm.logger.LogError("WebDAVUpload", vmName, fmt.Errorf("%s", errMsg))
		}
		if bm.notifier != nil {
			bm.notifier.NotifyWebDAVError(vmName, fmt.Errorf("%s", errMsg))
		}
	}
	return time.Since(start)
}

// webdavMKCOL creates a directory on WebDAV server.
// Treats 201 as created, and 405/409 as already existing path.
func (bm *BackupManager) webdavMKCOL(dirURL, user, password string) error {
	req, err := http.NewRequest("MKCOL", dirURL, nil)
	if err != nil {
		return err
	}
	if user != "" {
		req.SetBasicAuth(user, password)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusMethodNotAllowed {
		return nil
	}
	if resp.StatusCode == http.StatusConflict {
		// Some WebDAV servers may return 409 for existing directories;
		// verify existence explicitly before treating it as success.
		exists, err := bm.webdavDirExists(dirURL, user, password)
		if err == nil && exists {
			return nil
		}
	}

	return fmt.Errorf("MKCOL %s -> HTTP %d", dirURL, resp.StatusCode)
}

func (bm *BackupManager) webdavDirExists(dirURL, user, password string) (bool, error) {
	req, err := http.NewRequest("PROPFIND", dirURL, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Depth", "0")
	if user != "" {
		req.SetBasicAuth(user, password)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusMultiStatus || resp.StatusCode == http.StatusOK, nil
}

// webdavEnsureDirs creates nested directories one-by-one: /a, /a/b, /a/b/c
func (bm *BackupManager) webdavEnsureDirs(baseURL string, pathParts []string, user, password string) error {
	if len(pathParts) == 0 {
		return nil
	}
	acc := make([]string, 0, len(pathParts))
	for _, p := range pathParts {
		if strings.TrimSpace(p) == "" {
			continue
		}
		acc = append(acc, url.PathEscape(p))
		dirURL := baseURL + "/" + strings.Join(acc, "/") + "/"
		if err := bm.webdavMKCOL(dirURL, user, password); err != nil {
			return err
		}
	}
	return nil
}

// cleanupOldBackups удаляет старые бэкапы, оставляя только retentionCount последних
func (bm *BackupManager) cleanupOldBackups(vmDir, vmName string, retentionCount int) {
	bm.logToFile(vmName, "CLEANUP", fmt.Sprintf("Ротация: папка=%s, лимит=%d", vmDir, retentionCount))

	entries, err := os.ReadDir(vmDir)
	if err != nil {
		bm.logToFile(vmName, "CLEANUP", fmt.Sprintf("Ошибка чтения папки: %v", err))
		return
	}

	// Собираем файлы бэкапов этой ВМ (.zip и .7z)
	var backupFiles []os.DirEntry
	prefix := vmName + "_backup_"
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) && (strings.HasSuffix(e.Name(), ".zip") || strings.HasSuffix(e.Name(), ".7z") || strings.HasSuffix(e.Name(), ".tar.zst")) {
			backupFiles = append(backupFiles, e)
		}
	}

	bm.logToFile(vmName, "CLEANUP", fmt.Sprintf("Найдено бэкапов: %d, лимит: %d", len(backupFiles), retentionCount))

	if len(backupFiles) <= retentionCount {
		bm.logToFile(vmName, "CLEANUP", "Удаление не требуется")
		return
	}

	// Сортируем по имени (содержит timestamp) — старые первые
	for i := 0; i < len(backupFiles)-1; i++ {
		for j := i + 1; j < len(backupFiles); j++ {
			if backupFiles[i].Name() > backupFiles[j].Name() {
				backupFiles[i], backupFiles[j] = backupFiles[j], backupFiles[i]
			}
		}
	}

	// Удаляем лишние (самые старые)
	toDelete := len(backupFiles) - retentionCount
	for i := 0; i < toDelete; i++ {
		oldPath := filepath.Join(vmDir, backupFiles[i].Name())
		if err := os.Remove(oldPath); err != nil {
			if bm.logger != nil {
				bm.logger.LogError("Backup", vmName, fmt.Errorf("Ошибка удаления старого бэкапа %s: %v", backupFiles[i].Name(), err))
			}
		} else {
			if bm.logger != nil {
				bm.logger.LogInfo("Backup", vmName, fmt.Sprintf("Удалён старый бэкап: %s (ротация, лимит=%d)", backupFiles[i].Name(), retentionCount))
			}
			bm.logToFile(vmName, "CLEANUP", fmt.Sprintf("Удалён: %s", backupFiles[i].Name()))
		}
	}
}

// exportVM выполняет PowerShell Export-VM
func (bm *BackupManager) exportVM(vmName, destination string) error {
	psPath := "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe"

	// Создаем папку назначения
	err := os.MkdirAll(destination, 0755)
	if err != nil {
		return fmt.Errorf("failed to create destination: %w", err)
	}

	// Force UTF-8 for output capture
	command := fmt.Sprintf(`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; Export-VM -Name '%s' -Path '%s'`, psQuote(vmName), psQuote(destination))

	cmd := exec.Command(psPath,
		"-NoLogo",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-Command", command)

	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("export-vm failed: %s", strings.TrimSpace(string(output)))
	}

	return nil
}

// zipDirectory архивирует папку в ZIP
func (bm *BackupManager) zipDirectory(source, target string) error {
	// Создаем папку для архива если её нет
	err := os.MkdirAll(filepath.Dir(target), 0755)
	if err != nil {
		return fmt.Errorf("failed to create target dir: %w", err)
	}

	zipFile, err := os.Create(target)
	if err != nil {
		return fmt.Errorf("failed to create zip: %w", err)
	}
	defer zipFile.Close()

	archive := zip.NewWriter(zipFile)
	defer archive.Close()

	err = filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Получаем относительный путь
		relPath, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}

		// Пропускаем корневую папку
		if relPath == "." {
			return nil
		}

		// Создаем заголовок для файла в архиве
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = relPath

		if info.IsDir() {
			header.Name += "/"
		} else {
			header.Method = zip.Deflate
		}

		writer, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}

		if !info.IsDir() {
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			defer file.Close()
			_, err = io.Copy(writer, file)
			if err != nil {
				return err
			}
		}

		return nil
	})

	return err
}

// BackupVMAsync запускает бэкап в фоне
func (bm *BackupManager) BackupVMAsync(vmName, destination string) {
	go func() {
		err := bm.BackupVM(vmName, destination)
		if err != nil {
			fmt.Printf("Background backup failed for %s: %v\n", vmName, err)
		}
	}()
}

// ============================================================
//  Restore VM from backup
// ============================================================

// BackupFileInfo описывает один файл бэкапа
type BackupFileInfo struct {
	VMName   string `json:"vmName"`
	FileName string `json:"fileName"`
	FilePath string `json:"filePath"`
	Size     int64  `json:"size"`
	Date     string `json:"date"`
}

// ListBackups сканирует папку бэкапов и возвращает список архивов
func (bm *BackupManager) ListBackups(backupDir string) ([]BackupFileInfo, error) {
	var result []BackupFileInfo

	if _, err := os.Stat(backupDir); os.IsNotExist(err) {
		return result, nil
	}

	// Сканируем подпапки (каждая = имя ВМ)
	vmDirs, err := os.ReadDir(backupDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read backup dir: %w", err)
	}

	for _, vmDir := range vmDirs {
		if !vmDir.IsDir() {
			continue
		}
		vmName := vmDir.Name()
		vmPath := filepath.Join(backupDir, vmName)

		files, err := os.ReadDir(vmPath)
		if err != nil {
			continue
		}

		for _, f := range files {
			if f.IsDir() {
				continue
			}
			name := f.Name()
			if !strings.HasSuffix(name, ".zip") && !strings.HasSuffix(name, ".7z") && !strings.HasSuffix(name, ".tar.zst") {
				continue
			}
			info, err := f.Info()
			if err != nil {
				continue
			}
			result = append(result, BackupFileInfo{
				VMName:   vmName,
				FileName: name,
				FilePath: filepath.Join(vmPath, name),
				Size:     info.Size(),
				Date:     info.ModTime().Format("2006-01-02 15:04:05"),
			})
		}
	}

	return result, nil
}

// CheckVMExists проверяет существует ли ВМ с таким именем в Hyper-V
func (bm *BackupManager) CheckVMExists(vmName string) (bool, error) {
	if vmName == "" {
		return false, nil
	}
	psPath := "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe"
	cmd := exec.Command(psPath,
		"-NoLogo", "-NoProfile", "-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-Command", fmt.Sprintf(`if (Get-VM -Name '%s' -ErrorAction SilentlyContinue) { Write-Output 'EXISTS' } else { Write-Output 'NOT_FOUND' }`, psQuote(vmName)))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("check vm failed: %v", err)
	}
	return strings.TrimSpace(string(output)) == "EXISTS", nil
}

// RestoreVM восстанавливает ВМ из архива бэкапа
// archivePath — путь к .zip/.7z файлу
// newVMName — имя для восстановленной ВМ (пустое = оригинальное)
// restorePath — куда распаковать файлы ВМ (пустое = дефолтный путь Hyper-V)
func (bm *BackupManager) RestoreVM(archivePath, newVMName, restorePath string) error {
	startTime := time.Now()

	if _, err := os.Stat(archivePath); os.IsNotExist(err) {
		return fmt.Errorf("archive not found: %s", archivePath)
	}

	// Проверяем что ВМ с таким именем не существует
	if newVMName != "" {
		exists, err := bm.CheckVMExists(newVMName)
		if err != nil {
			return fmt.Errorf("failed to check VM existence: %w", err)
		}
		if exists {
			return fmt.Errorf("ВМ с именем '%s' уже существует. Укажите другое имя.", newVMName)
		}
	}

	bm.logToFile(newVMName, "RESTORE", fmt.Sprintf("Начато восстановление из: %s", archivePath))

	// 1. Создаём временную папку для распаковки
	tempDir := filepath.Join(os.TempDir(), fmt.Sprintf("nodax_restore_%d", time.Now().Unix()))
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		return fmt.Errorf("failed to create temp dir: %w", err)
	}
	defer os.RemoveAll(tempDir)

	// 2. Распаковываем архив
	bm.logToFile(newVMName, "RESTORE", "Распаковка архива...")
	if strings.HasSuffix(archivePath, ".tar.zst") {
		if err := bm.extractZstd(archivePath, tempDir); err != nil {
			return fmt.Errorf("extract zstd failed: %w", err)
		}
	} else if strings.HasSuffix(archivePath, ".7z") {
		if err := bm.extract7z(archivePath, tempDir); err != nil {
			return fmt.Errorf("extract 7z failed: %w", err)
		}
	} else {
		if err := bm.extractZip(archivePath, tempDir); err != nil {
			return fmt.Errorf("extract zip failed: %w", err)
		}
	}

	// 3. Ищем .vmcx файл конфигурации ВМ
	vmcxPath, err := bm.findVMCX(tempDir)
	if err != nil {
		return fmt.Errorf("vmcx not found: %w", err)
	}
	bm.logToFile(newVMName, "RESTORE", fmt.Sprintf("Найден VMCX: %s", vmcxPath))

	// 4. Import-VM через PowerShell
	if err := bm.importVM(vmcxPath, newVMName, restorePath); err != nil {
		return fmt.Errorf("import-vm failed: %w", err)
	}

	duration := time.Since(startTime)
	msg := fmt.Sprintf("Восстановление завершено за %v", duration)
	bm.logToFile(newVMName, "RESTORE_OK", msg)
	if bm.logger != nil {
		bm.logger.LogInfo("Restore", newVMName, msg)
	}
	if bm.notifier != nil {
		bm.notifier.NotifyRestoreSuccess(newVMName, archivePath, duration.String())
	}

	return nil
}

// RestoreVMAsync проверяет имя ВМ и запускает восстановление в фоне
// Возвращает ошибку если имя уже занято (синхронная проверка)
func (bm *BackupManager) RestoreVMAsync(archivePath, newVMName, restorePath string) error {
	// Проверяем имя ДО запуска фоновой задачи
	if newVMName != "" {
		exists, err := bm.CheckVMExists(newVMName)
		if err != nil {
			return fmt.Errorf("Ошибка проверки: %v", err)
		}
		if exists {
			return fmt.Errorf("ВМ с именем '%s' уже существует. Укажите другое имя.", newVMName)
		}
	}

	go func() {
		err := bm.RestoreVM(archivePath, newVMName, restorePath)
		if err != nil {
			fmt.Printf("Restore failed: %v\n", err)
			bm.logToFile(newVMName, "RESTORE_ERR", fmt.Sprintf("Ошибка: %v", err))
			if bm.logger != nil {
				bm.logger.LogError("Restore", newVMName, err)
			}
		}
	}()
	return nil
}

// extractZip распаковывает ZIP-архив
func (bm *BackupManager) extractZip(archivePath, destDir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		targetPath := filepath.Join(destDir, f.Name)

		// Защита от zip slip
		if !strings.HasPrefix(filepath.Clean(targetPath), filepath.Clean(destDir)+string(os.PathSeparator)) {
			continue
		}

		if f.FileInfo().IsDir() {
			os.MkdirAll(targetPath, 0755)
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return err
		}

		outFile, err := os.Create(targetPath)
		if err != nil {
			return err
		}

		rc, err := f.Open()
		if err != nil {
			outFile.Close()
			return err
		}

		_, err = io.Copy(outFile, rc)
		rc.Close()
		outFile.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// extract7z распаковывает 7z-архив через 7-Zip
func (bm *BackupManager) extract7z(archivePath, destDir string) error {
	sevenZip := find7zPath()
	if sevenZip == "" {
		return fmt.Errorf("7-Zip не найден")
	}

	cmd := exec.Command(sevenZip, "x", archivePath, "-o"+destDir, "-y")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("7z extract error: %v, output: %s", err, string(output))
	}
	return nil
}

// findVMCX рекурсивно ищет .vmcx файл в распакованной папке
func (bm *BackupManager) findVMCX(dir string) (string, error) {
	var vmcxPath string
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() && strings.HasSuffix(strings.ToLower(info.Name()), ".vmcx") {
			// Предпочитаем файл из папки "Virtual Machines"
			if strings.Contains(path, "Virtual Machines") {
				vmcxPath = path
				return filepath.SkipAll
			}
			if vmcxPath == "" {
				vmcxPath = path
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if vmcxPath == "" {
		return "", fmt.Errorf("no .vmcx file found in backup")
	}
	return vmcxPath, nil
}

// importVM выполняет Import-VM через PowerShell
func (bm *BackupManager) importVM(vmcxPath, newVMName, restorePath string) error {
	psPath := "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe"

	// Определяем имя для уникальной подпапки
	vmLabel := newVMName
	if vmLabel == "" {
		vmLabel = "restored"
	}
	timestamp := time.Now().Format("20060102-150405")
	uniqueDir := fmt.Sprintf("%s_%s", vmLabel, timestamp)

	// Строим команду Import-VM
	// -Copy — создаёт копию, не привязывается к оригинальным файлам
	// -GenerateNewId — новый ID для ВМ, чтобы не конфликтовать
	// Всегда указываем уникальные VhdDestinationPath и VirtualMachinePath чтобы избежать конфликтов
	var command string
	if restorePath != "" {
		vmPath := filepath.Join(restorePath, uniqueDir)
		vhdPath := filepath.Join(vmPath, "Virtual Hard Disks")
		command = fmt.Sprintf(
			`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; `+
				`$vm = Import-VM -Path '%s' -Copy -GenerateNewId -VhdDestinationPath '%s' -VirtualMachinePath '%s'; `,
			psQuote(vmcxPath), psQuote(vhdPath), psQuote(vmPath))
	} else {
		// Дефолтный путь Hyper-V + уникальная подпапка для VHD
		command = fmt.Sprintf(
			`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; `+
				`$defaultPath = (Get-VMHost).VirtualMachinePath; `+
				`$vhdPath = Join-Path $defaultPath '%s\Virtual Hard Disks'; `+
				`$vmPath = Join-Path $defaultPath '%s'; `+
				`$vm = Import-VM -Path '%s' -Copy -GenerateNewId -VhdDestinationPath $vhdPath -VirtualMachinePath $vmPath; `,
			psQuote(uniqueDir), psQuote(uniqueDir), psQuote(vmcxPath))
	}

	// Переименовываем ВМ если указано новое имя
	if newVMName != "" {
		command += fmt.Sprintf(`if ($vm) { Rename-VM -VM $vm -NewName '%s' }; `, psQuote(newVMName))
	}

	command += `if ($vm) { Write-Output "OK: $($vm.Name)" } else { Write-Error "Import failed" }`

	cmd := exec.Command(psPath,
		"-NoLogo",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-Command", command)

	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("import-vm failed: %s", strings.TrimSpace(string(output)))
	}

	bm.logToFile(newVMName, "RESTORE", fmt.Sprintf("Import-VM output: %s", strings.TrimSpace(string(output))))
	return nil
}
