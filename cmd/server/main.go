package main

import (
	"encoding/json"
	"fmt"
	"log"
	"nodax/api"
	"nodax/core"
	"nodax/storage"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/robfig/cron/v3"
	"golang.org/x/sys/windows/svc"
)

var (
	globalServer *api.Server
	globalLogger *storage.LoggerService
)

type nodaxService struct{}

func (m *nodaxService) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (ssec bool, errno uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	// Initialize in background
	initDone := make(chan bool)
	go func() {
		logger, err := storage.InitDB()
		if err != nil {
			log.Printf("DB init failed: %v", err)
			close(initDone)
			return
		}

		service := core.NewService(logger)
		backupMgr := core.NewBackupManager(logger)
		notifier := core.NewNotifier(logger)
		healthChecker := core.NewHealthChecker(logger, notifier)
		scheduler := cron.New(cron.WithSeconds())
		server := api.NewServer(service, backupMgr, logger, scheduler, healthChecker)

		globalServer = server
		globalLogger = logger

		settings, _ := logger.GetSettings()
		port := "9000"
		if settings.ServerPort != "" {
			port = settings.ServerPort
		}

		// Load schedules and start cron
		loadSchedules(scheduler, backupMgr, logger)
		scheduler.Start()
		logger.LogInfo("SCHEDULER", "", "Планировщик запущен (service mode)")

		go func() {
			server.Start(port)
		}()

		close(initDone)
	}()

	// Wait for init or timeout
	select {
	case <-initDone:
		// Success
	case <-time.After(10 * time.Second):
		log.Println("Init timeout")
		return true, 1
	}

	// Signal we're running
	changes <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}

	// Wait for stop signal
loop:
	for {
		select {
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				changes <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				break loop
			}
		}
	}

	changes <- svc.Status{State: svc.StopPending}
	// Cleanup here if needed
	changes <- svc.Status{State: svc.Stopped}
	return
}

func runService() {
	err := svc.Run("NODAXHyperVBorg", &nodaxService{})
	if err != nil {
		log.Fatalf("Service failed: %v", err)
	}
}

func runConsole() {
	fmt.Println("=== NODAX Hyper-V Borg Server ===")

	logger, err := storage.InitDB()
	if err != nil {
		log.Fatalf("Ошибка инициализации БД: %v", err)
	}
	fmt.Println("[OK] База данных подключена")

	service := core.NewService(logger)
	fmt.Println("[OK] Сервис Hyper-V инициализирован")

	backupMgr := core.NewBackupManager(logger)
	notifier2 := core.NewNotifier(logger)
	healthChecker2 := core.NewHealthChecker(logger, notifier2)
	scheduler := cron.New(cron.WithSeconds())
	server := api.NewServer(service, backupMgr, logger, scheduler, healthChecker2)

	settings, _ := logger.GetSettings()
	port := "9000"
	if settings.ServerPort != "" {
		port = settings.ServerPort
	}

	// Load schedules and start cron
	loadSchedules(scheduler, backupMgr, logger)
	scheduler.Start()
	fmt.Println("[OK] Планировщик запущен")

	go func() {
		server.Start(port)
	}()

	fmt.Printf("[INFO] Сервер запущен на порту %s\n", port)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	fmt.Println("Server shutting down...")
}

func loadSchedules(scheduler *cron.Cron, backupMgr *core.BackupManager, logger *storage.LoggerService) {
	schedules, err := logger.GetSchedules()
	if err != nil {
		logger.LogError("SCHEDULER", "", fmt.Errorf("Ошибка загрузки расписаний: %v", err))
		return
	}

	if len(schedules) == 0 {
		logger.LogInfo("SCHEDULER", "", "Нет активных расписаний бэкапов")
		return
	}

	for _, schedule := range schedules {
		var vmList []string
		if err := json.Unmarshal([]byte(schedule.VMList), &vmList); err != nil {
			logger.LogError("SCHEDULER", "", fmt.Errorf("Ошибка парсинга VM списка: %v", err))
			continue
		}

		dest := schedule.Destination
		vms := make([]string, len(vmList))
		copy(vms, vmList)

		_, err := scheduler.AddFunc(schedule.CronString, func() {
			logger.LogInfo("SCHEDULER", "", fmt.Sprintf("Запущена задача: %v → %s", vms, dest))
			for _, vm := range vms {
				logger.LogInfo("SCHEDULER", vm, fmt.Sprintf("Начало бэкапа в %s", dest))
				backupMgr.BackupVMAsync(vm, dest)
			}
		})
		if err != nil {
			logger.LogError("SCHEDULER", "", fmt.Errorf("Ошибка добавления cron '%s': %v", schedule.CronString, err))
		} else {
			logger.LogInfo("SCHEDULER", "", fmt.Sprintf("Расписание загружено: cron='%s', VMs=%v", schedule.CronString, vms))
		}
	}

	logger.LogInfo("SCHEDULER", "", fmt.Sprintf("Загружено расписаний: %d", len(schedules)))
}

func main() {
	isService, err := svc.IsWindowsService()
	if err != nil {
		log.Fatalf("Failed to determine if running as service: %v", err)
	}

	if isService {
		runService()
	} else {
		runConsole()
	}
}
