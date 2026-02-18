package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/energye/systray"
)

func main() {
	systray.Run(onReady, onExit)
}

func onReady() {
	iconData := loadIcon()
	systray.SetIcon(iconData)
	systray.SetTitle("NODAX")
	systray.SetTooltip("NODAX Hyper-V Borg")

	mStatus := systray.AddMenuItem("Checking...", "Service status")
	mStatus.Disable()
	systray.AddSeparator()

	mStart := systray.AddMenuItem("Start Service", "Start NODAX service")
	mStop := systray.AddMenuItem("Stop Service", "Stop NODAX service")
	mRestart := systray.AddMenuItem("Restart Service", "Restart NODAX service")
	systray.AddSeparator()

	mOpenGUI := systray.AddMenuItem("Open NODAX", "Open management GUI")
	systray.AddSeparator()

	mQuit := systray.AddMenuItem("Exit", "Close tray")

	go func() {
		for {
			status := getServiceStatus()
			switch status {
			case "Running":
				mStatus.SetTitle("Service: Running")
				mStart.Disable()
				mStop.Enable()
				mRestart.Enable()
				systray.SetTooltip("NODAX - Running")
			case "Stopped":
				mStatus.SetTitle("Service: Stopped")
				mStart.Enable()
				mStop.Disable()
				mRestart.Disable()
				systray.SetTooltip("NODAX - Stopped")
			default:
				mStatus.SetTitle("Service: " + status)
				mStart.Enable()
				mStop.Disable()
				mRestart.Disable()
				systray.SetTooltip("NODAX - " + status)
			}
			time.Sleep(5 * time.Second)
		}
	}()

	mStart.Click(func() {
		runHidden("powershell", "-NoProfile", "-Command", "Start-Service -Name NODAXHyperVBorg")
	})
	mStop.Click(func() {
		runHidden("powershell", "-NoProfile", "-Command", "Stop-Service -Name NODAXHyperVBorg -Force")
	})
	mRestart.Click(func() {
		runHidden("powershell", "-NoProfile", "-Command", "Restart-Service -Name NODAXHyperVBorg -Force")
	})
	mOpenGUI.Click(func() {
		openGUI()
	})
	mQuit.Click(func() {
		systray.Quit()
	})
}

func onExit() {}

func getServiceStatus() string {
	cmd := exec.Command("powershell", "-NoProfile", "-Command",
		"(Get-Service -Name NODAXHyperVBorg -ErrorAction SilentlyContinue).Status")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		return "Not Installed"
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return "Not Installed"
	}
	return s
}

func runHidden(name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	_ = cmd.Run()
}

func openGUI() {
	cmd := exec.Command("cmd", "/c", "start", "", `C:\Program Files\Nodax\nodax.exe`)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	_ = cmd.Start()
}

func loadIcon() []byte {
	exePath, err := os.Executable()
	if err == nil {
		dir := exePath[:strings.LastIndex(exePath, string(os.PathSeparator))]
		data, err2 := os.ReadFile(dir + string(os.PathSeparator) + "logonx.ico")
		if err2 == nil {
			return data
		}
	}
	data, err := os.ReadFile(`D:\project\hyperv_nodax\build\windows\icon.ico`)
	if err == nil {
		return data
	}
	return nil
}
