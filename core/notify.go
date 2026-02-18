package core

import (
	"fmt"
	"net/http"
	"net/url"
	"nodax/storage"
	"os"
	"time"
)

// Notifier — сервис уведомлений (Telegram)
type Notifier struct {
	logger *storage.LoggerService
}

func NewNotifier(logger *storage.LoggerService) *Notifier {
	return &Notifier{logger: logger}
}

// SendTelegramDirect отправляет сообщение напрямую (для теста)
func (n *Notifier) SendTelegramDirect(botToken, chatID, message string) error {
	if botToken == "" || chatID == "" {
		return fmt.Errorf("bot token и chat ID обязательны")
	}
	apiURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", botToken)
	resp, err := http.PostForm(apiURL, url.Values{
		"chat_id":    {chatID},
		"text":       {message},
		"parse_mode": {"HTML"},
	})
	if err != nil {
		return fmt.Errorf("telegram send error: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("telegram API returned %d", resp.StatusCode)
	}
	return nil
}

// SendTelegram отправляет сообщение в Telegram
func (n *Notifier) SendTelegram(message string) error {
	if n.logger == nil {
		return nil
	}
	settings, err := n.logger.GetSettings()
	if err != nil || !settings.TelegramEnabled {
		return nil
	}
	if settings.TelegramBotToken == "" || settings.TelegramChatID == "" {
		return nil
	}

	apiURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", settings.TelegramBotToken)

	resp, err := http.PostForm(apiURL, url.Values{
		"chat_id":    {settings.TelegramChatID},
		"text":       {message},
		"parse_mode": {"HTML"},
	})
	if err != nil {
		return fmt.Errorf("telegram send error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return fmt.Errorf("telegram API returned %d", resp.StatusCode)
	}
	return nil
}

// formatDuration formats duration in human-readable Russian
func formatDuration(d time.Duration) string {
	if d == 0 {
		return "—"
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1f сек", d.Seconds())
	}
	m := int(d.Minutes())
	s := int(d.Seconds()) % 60
	if m >= 60 {
		h := m / 60
		m = m % 60
		return fmt.Sprintf("%dч %dм %dс", h, m, s)
	}
	return fmt.Sprintf("%dм %dс", m, s)
}

// formatSize formats bytes in human-readable form
func formatSize(bytes int64) string {
	if bytes <= 0 {
		return "—"
	}
	const (
		kb = 1024
		mb = kb * 1024
		gb = mb * 1024
	)
	switch {
	case bytes >= gb:
		return fmt.Sprintf("%.2f ГБ", float64(bytes)/float64(gb))
	case bytes >= mb:
		return fmt.Sprintf("%.1f МБ", float64(bytes)/float64(mb))
	case bytes >= kb:
		return fmt.Sprintf("%.0f КБ", float64(bytes)/float64(kb))
	default:
		return fmt.Sprintf("%d Б", bytes)
	}
}

// NotifyBackupSuccessDetailed — подробное уведомление с таймингами
func (n *Notifier) NotifyBackupSuccessDetailed(vmName, fileName string, detail BackupTimingDetail) {
	if n.logger != nil {
		if settings, err := n.logger.GetSettings(); err == nil && settings.TelegramOnlyErrors {
			return
		}
	}
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}

	msg := fmt.Sprintf("✅ <b>Бэкап завершён</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"📦 Файл: <code>%s</code>\n"+
		"💾 Размер: <b>%s</b>\n\n"+
		"<b>⏱ Хронометраж:</b>\n"+
		"  📤 Экспорт: <b>%s</b>\n"+
		"  🗜 Архивирование: <b>%s</b>\n",
		hostname, vmName, fileName,
		formatSize(detail.ArchiveSize),
		formatDuration(detail.ExportDur),
		formatDuration(detail.ArchiveDur))

	if detail.S3Dur > 0 {
		msg += fmt.Sprintf("  ☁️ S3: <b>%s</b>\n", formatDuration(detail.S3Dur))
	}
	if detail.SMBDur > 0 {
		msg += fmt.Sprintf("  📁 SMB: <b>%s</b>\n", formatDuration(detail.SMBDur))
	}
	if detail.WebDAVDur > 0 {
		msg += fmt.Sprintf("  🌐 WebDAV: <b>%s</b>\n", formatDuration(detail.WebDAVDur))
	}

	msg += fmt.Sprintf("\n⏱ <b>Итого: %s</b>", formatDuration(detail.TotalDur))

	_ = n.SendTelegram(msg)
}

// NotifyBackupSuccess — уведомление об успешном бэкапе
func (n *Notifier) NotifyBackupSuccess(vmName, fileName string, durationStr string) {
	if n.logger != nil {
		if settings, err := n.logger.GetSettings(); err == nil && settings.TelegramOnlyErrors {
			return
		}
	}
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}
	msg := fmt.Sprintf("✅ <b>Бэкап завершён</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"📦 Файл: <code>%s</code>\n"+
		"⏱ Время: %s", hostname, vmName, fileName, durationStr)
	_ = n.SendTelegram(msg)
}

// NotifyBackupError — уведомление об ошибке бэкапа
func (n *Notifier) NotifyBackupError(vmName string, backupErr error) {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}
	msg := fmt.Sprintf("❌ <b>Ошибка бэкапа</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"⚠ Ошибка: <code>%v</code>", hostname, vmName, backupErr)
	_ = n.SendTelegram(msg)
}

// NotifyS3Upload — уведомление об успешной загрузке на S3
func (n *Notifier) NotifyS3Upload(vmName, s3Path string) {
	if n.logger != nil {
		if settings, err := n.logger.GetSettings(); err == nil && settings.TelegramOnlyErrors {
			return
		}
	}
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}
	msg := fmt.Sprintf("☁️ <b>Загружено на S3</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"📦 S3: <code>%s</code>", hostname, vmName, s3Path)
	_ = n.SendTelegram(msg)
}

// NotifyS3Error — уведомление об ошибке S3
func (n *Notifier) NotifyS3Error(vmName string, s3Err error) {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}
	msg := fmt.Sprintf("❌ <b>Ошибка S3</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"⚠ Ошибка: <code>%v</code>", hostname, vmName, s3Err)
	_ = n.SendTelegram(msg)
}

// NotifyS3Cleanup — уведомление о ротации архивов на S3
func (n *Notifier) NotifyS3Cleanup(vmName string, deleted, kept int) {
	if n.logger != nil {
		if settings, err := n.logger.GetSettings(); err == nil && settings.TelegramOnlyErrors {
			return
		}
	}
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}
	msg := fmt.Sprintf("🗑 <b>S3 ротация</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"🧹 Удалено: %d, оставлено: %d", hostname, vmName, deleted, kept)
	_ = n.SendTelegram(msg)
}

// NotifySMBUpload — уведомление об успешном копировании на шару
func (n *Notifier) NotifySMBUpload(vmName, destPath string) {
	if n.logger != nil {
		if settings, err := n.logger.GetSettings(); err == nil && settings.TelegramOnlyErrors {
			return
		}
	}
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}
	msg := fmt.Sprintf("📁 <b>Скопировано на шару</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"📦 Путь: <code>%s</code>", hostname, vmName, destPath)
	_ = n.SendTelegram(msg)
}

// NotifySMBError — уведомление об ошибке SMB
func (n *Notifier) NotifySMBError(vmName string, smbErr error) {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}
	msg := fmt.Sprintf("❌ <b>Ошибка SMB</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"⚠ Ошибка: <code>%v</code>", hostname, vmName, smbErr)
	_ = n.SendTelegram(msg)
}

// NotifyWebDAVUpload — уведомление об успешной загрузке на WebDAV
func (n *Notifier) NotifyWebDAVUpload(vmName, fileURL string) {
	if n.logger != nil {
		if settings, err := n.logger.GetSettings(); err == nil && settings.TelegramOnlyErrors {
			return
		}
	}
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}
	msg := fmt.Sprintf("☁️ <b>Загружено на WebDAV</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"📦 URL: <code>%s</code>", hostname, vmName, fileURL)
	_ = n.SendTelegram(msg)
}

// NotifyWebDAVError — уведомление об ошибке WebDAV
func (n *Notifier) NotifyWebDAVError(vmName string, davErr error) {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}
	msg := fmt.Sprintf("❌ <b>Ошибка WebDAV</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"⚠ Ошибка: <code>%v</code>", hostname, vmName, davErr)
	_ = n.SendTelegram(msg)
}

// NotifyRestoreSuccess — уведомление об успешном восстановлении ВМ
func (n *Notifier) NotifyRestoreSuccess(vmName, archivePath, durationStr string) {
	if n.logger != nil {
		if settings, err := n.logger.GetSettings(); err == nil && settings.TelegramOnlyErrors {
			return
		}
	}
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Unknown"
	}
	msg := fmt.Sprintf("♻️ <b>ВМ восстановлена</b>\n\n"+
		"🌐 Хост: <code>%s</code>\n"+
		"🖥 ВМ: <code>%s</code>\n"+
		"📦 Из: <code>%s</code>\n"+
		"⏱ Время: %s", hostname, vmName, archivePath, durationStr)
	_ = n.SendTelegram(msg)
}

// NotifyVMAction — уведомление о действии с ВМ
func (n *Notifier) NotifyVMAction(action, vmName string) {
	emoji := "ℹ️"
	switch action {
	case "Start":
		emoji = "▶️"
	case "Stop":
		emoji = "⏹"
	case "Restart":
		emoji = "🔄"
	}
	msg := fmt.Sprintf("%s <b>%s</b>: <code>%s</code>", emoji, action, vmName)
	_ = n.SendTelegram(msg)
}
