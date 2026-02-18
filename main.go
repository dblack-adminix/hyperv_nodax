package main

import (
	"context"
	"embed"
	"fmt"
	"log"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"golang.org/x/sys/windows/svc"
)

//go:embed all:frontend/dist
var assets embed.FS

// Service handlers
type nodaxService struct {
	app *App
}

func (m *nodaxService) Execute(args []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown
	s <- svc.Status{State: svc.StartPending}

	// Initialize app logic
	if err := m.app.Initialize(); err != nil {
		// Log error to file since we have no console
		f, _ := os.OpenFile("nodax_service_error.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if f != nil {
			fmt.Fprintf(f, "Service Init Error: %v\n", err)
			f.Close()
		}
		return false, 1 // Failed to start
	}

	m.app.StartAPIServer()
	m.app.StartScheduler()

	s <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}

loop:
	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			s <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			m.app.logger.LogInfo("SYSTEM", "", "Остановка службы NODAX")
			break loop
		}
	}

	s <- svc.Status{State: svc.StopPending}
	return false, 0
}

func runService(name string) {
	app := NewApp()
	err := svc.Run(name, &nodaxService{app: app})
	if err != nil {
		f, _ := os.OpenFile("nodax_service_error.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if f != nil {
			fmt.Fprintf(f, "Service Run Error: %v\n", err)
			f.Close()
		}
	}
}

func main() {
	// 1. Check if running as Windows Service
	isService, err := svc.IsWindowsService()
	if err != nil {
		log.Fatalf("failed to check if running as service: %v", err)
	}

	if isService {
		runService("NODAXHyperVBorg")
		return
	}

	// 2. Check flags for console/server mode
	serverMode := false
	for _, arg := range os.Args {
		if arg == "-server" {
			serverMode = true
			break
		}
	}

	// Создаем экземпляр структуры приложения
	app := NewApp()

	if serverMode {
		fmt.Println("Запуск в режиме API сервера (без GUI)...")
		if err := app.Initialize(); err != nil {
			log.Fatalf("Fatal error: %v", err)
		}
		app.StartAPIServer()
		app.StartScheduler()
		fmt.Println("API сервер и Планировщик работают. Нажмите Ctrl+C для выхода.")
		select {}
	}

	// 3. Normal GUI Mode
	err = wails.Run(&options.App{
		Title:  "NODAX Hyper-V Borg",
		Width:  1800,
		Height: 1200,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 248, G: 250, B: 252, A: 1}, // Match light theme bg
		OnStartup:        app.startup,
		Bind: []interface{}{
			app,
		},
		// Добавляем обработчик закрытия окна
		OnDomReady: func(ctx context.Context) {
			// Можно добавить логику
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
		},
	})

	if err != nil {
		println("Ошибка:", err.Error())
	}
}
