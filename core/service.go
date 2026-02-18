package core

import (
	"encoding/json"
	"fmt"
	"nodax/storage"
	"os/exec"
	"strings"
	"syscall"
)

func psSingleQuoted(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

// VM представляет виртуальную машину Hyper-V
type VM struct {
	Name           string  `json:"name"`           // Имя ВМ
	State          string  `json:"state"`          // Состояние (Running, Off и т.д.)
	Status         string  `json:"status"`         // Статус
	CPUUsage       float64 `json:"cpuUsage"`       // Использование CPU в %
	MemoryAssigned int64   `json:"memoryAssigned"` // Выделенная память в байтах
}

// Service - сервис для работы с Hyper-V
type Service struct {
	logger *storage.LoggerService
}

func NewService(logger *storage.LoggerService) *Service {
	return &Service{
		logger: logger,
	}
}

func (s *Service) executePowerShell(command string) (string, error) {
	psPath := "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe"

	cmd := exec.Command(psPath,
		"-NoLogo",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; "+command)

	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	output, err := cmd.CombinedOutput()
	result := strings.TrimSpace(string(output))

	if err != nil {
		return "", fmt.Errorf("%s", result)
	}

	return result, nil
}

func (s *Service) GetVMs() ([]VM, error) {
	command := `Get-VM | Select-Object @{N='name';E={$_.Name}}, @{N='state';E={$_.State.ToString()}}, @{N='status';E={$_.Status}}, @{N='cpuUsage';E={$_.CPUUsage}}, @{N='memoryAssigned';E={$_.MemoryAssigned}} | ConvertTo-Json -Compress`

	output, err := s.executePowerShell(command)
	if err != nil {
		return nil, err
	}

	if output == "" || output == "null" {
		return []VM{}, nil
	}

	var vms []VM
	err = json.Unmarshal([]byte(output), &vms)
	if err != nil {
		var vm VM
		err = json.Unmarshal([]byte(output), &vm)
		if err != nil {
			return nil, fmt.Errorf("JSON: %v", err)
		}
		vms = []VM{vm}
	}

	return vms, nil
}

func (s *Service) StartVM(vmName string) error {
	command := fmt.Sprintf(`Start-VM -Name '%s'`, psSingleQuoted(vmName))
	_, err := s.executePowerShell(command)

	if s.logger != nil {
		if err != nil {
			s.logger.LogError("Start", vmName, err)
		} else {
			s.logger.LogInfo("Start", vmName, "VM started successfully")
		}
	}

	return err
}

func (s *Service) StopVM(vmName string) error {
	command := fmt.Sprintf(`Stop-VM -Name '%s' -Force`, psSingleQuoted(vmName))
	_, err := s.executePowerShell(command)

	if s.logger != nil {
		if err != nil {
			s.logger.LogError("Stop", vmName, err)
		} else {
			s.logger.LogInfo("Stop", vmName, "VM stopped successfully")
		}
	}

	return err
}

func (s *Service) RestartVM(vmName string) error {
	command := fmt.Sprintf(`Restart-VM -Name '%s' -Force`, psSingleQuoted(vmName))
	_, err := s.executePowerShell(command)

	if s.logger != nil {
		if err != nil {
			s.logger.LogError("Restart", vmName, err)
		} else {
			s.logger.LogInfo("Restart", vmName, "VM restarted successfully")
		}
	}

	return err
}

func (s *Service) RenameVM(oldName, newName string) error {
	command := fmt.Sprintf(`Rename-VM -Name '%s' -NewName '%s'`, psSingleQuoted(oldName), psSingleQuoted(newName))
	_, err := s.executePowerShell(command)

	if s.logger != nil {
		if err != nil {
			s.logger.LogError("Rename", oldName, err)
		} else {
			s.logger.LogInfo("Rename", oldName, fmt.Sprintf("VM renamed to %s", newName))
		}
	}

	return err
}

func (s *Service) CreateSnapshot(vmName, snapshotName string) error {
	command := fmt.Sprintf(`Checkpoint-VM -Name '%s' -SnapshotName '%s'`, psSingleQuoted(vmName), psSingleQuoted(snapshotName))
	_, err := s.executePowerShell(command)

	if s.logger != nil {
		if err != nil {
			s.logger.LogError("Snapshot", vmName, err)
		} else {
			s.logger.LogInfo("Snapshot", vmName, fmt.Sprintf("Snapshot '%s' created", snapshotName))
		}
	}

	return err
}

func (s *Service) DeleteVM(vmName string) error {
	name := psSingleQuoted(vmName)
	command := fmt.Sprintf(`$vm = Get-VM -Name '%s' -ErrorAction Stop; if ($vm.State -ne 'Off') { Stop-VM -Name '%s' -TurnOff -Force; while ((Get-VM -Name '%s').State -ne 'Off') { Start-Sleep -Milliseconds 500 } }; Remove-VM -Name '%s' -Force`, name, name, name, name)
	_, err := s.executePowerShell(command)

	if s.logger != nil {
		if err != nil {
			s.logger.LogError("Delete", vmName, err)
		} else {
			s.logger.LogInfo("Delete", vmName, "VM deleted successfully")
		}
	}

	return err
}

func (s *Service) DeployVM(name string, cpuCount int, ramGB int, storagePath string, switchName string, diskSizes []int, osType string) error {
	// Создаём ВМ со стандартной структурой папок Hyper-V:
	// storagePath\VMName\Virtual Hard Disks\VMName.vhdx, VMName_1.vhdx, ...
	// storagePath\VMName\Virtual Machines\
	// storagePath\VMName\Snapshots\

	// Формируем PowerShell для создания дисков
	diskCommands := ""
	for i, sizeGB := range diskSizes {
		diskName := name + ".vhdx"
		if i > 0 {
			diskName = fmt.Sprintf("%s_%d.vhdx", name, i)
		}
		diskName = psSingleQuoted(diskName)
		diskCommands += fmt.Sprintf(`
$disk%d = Join-Path $vhdPath '%s'
New-VHD -Path $disk%d -SizeBytes %dGB -Dynamic | Out-Null
Add-VMHardDiskDrive -VMName $vmName -Path $disk%d
`, i, diskName, i, sizeGB, i)
	}

	// Secure Boot: Windows — включён (MicrosoftWindows), Linux — отключён
	secureBootCmd := `Set-VMFirmware -VMName $vmName -EnableSecureBoot On -SecureBootTemplate 'MicrosoftWindows'`
	if osType == "linux" {
		secureBootCmd = `Set-VMFirmware -VMName $vmName -EnableSecureBoot Off`
	}

	command := fmt.Sprintf(`
$vmName = '%s'
$basePath = '%s'
$switch = '%s'
$memory = %dGB
$cpu = %d

$vmPath = Join-Path $basePath $vmName
$vhdPath = Join-Path $vmPath 'Virtual Hard Disks'
$snapPath = Join-Path $vmPath 'Snapshots'

# Создаём структуру папок
New-Item -ItemType Directory -Path $vhdPath -Force | Out-Null
New-Item -ItemType Directory -Path $snapPath -Force | Out-Null

# Создаём ВМ
New-VM -Name $vmName -MemoryStartupBytes $memory -Generation 2 -SwitchName $switch -Path $basePath -NoVHD
Set-VM -Name $vmName -ProcessorCount $cpu -SnapshotFileLocation $snapPath -CheckpointType Production

# Настройка Secure Boot в зависимости от ОС
%s

# Создаём диски и подключаем
%s
 `, psSingleQuoted(name), psSingleQuoted(storagePath), psSingleQuoted(switchName), ramGB, cpuCount, secureBootCmd, diskCommands)

	_, err := s.executePowerShell(command)

	if s.logger != nil {
		if err != nil {
			s.logger.LogError("Deploy", name, err)
		} else {
			s.logger.LogInfo("Deploy", name, fmt.Sprintf("ВМ создана в %s\\%s, дисков: %d", storagePath, name, len(diskSizes)))
		}
	}

	return err
}

// VMDetail - расширенная информация о ВМ
type VMDetail struct {
	Name            string   `json:"name"`
	State           string   `json:"state"`
	Status          string   `json:"status"`
	CPUUsage        float64  `json:"cpuUsage"`
	MemoryAssigned  int64    `json:"memoryAssigned"`
	Uptime          string   `json:"uptime"`
	Generation      int      `json:"generation"`
	Version         string   `json:"version"`
	Path            string   `json:"path"`
	Snapshots       []string `json:"snapshots"`
	NetworkAdapters []string `json:"networkAdapters"`
	HardDrives      []string `json:"hardDrives"`
}

func (s *Service) GetVMDetail(vmName string) (VMDetail, error) {
	name := psSingleQuoted(vmName)
	command := fmt.Sprintf(`
$vm = Get-VM -Name '%s'
$snaps = (Get-VMSnapshot -VMName '%s' -ErrorAction SilentlyContinue) | ForEach-Object { $_.Name }
$nics = (Get-VMNetworkAdapter -VMName '%s') | ForEach-Object { $_.SwitchName + ' (' + $_.MacAddress + ')' }
$disks = (Get-VMHardDiskDrive -VMName '%s') | ForEach-Object { $_.Path }
$detail = @{
  name = $vm.Name
  state = $vm.State.ToString()
  status = $vm.Status
  cpuUsage = $vm.CPUUsage
  memoryAssigned = $vm.MemoryAssigned
  uptime = $vm.Uptime.ToString()
  generation = $vm.Generation
  version = $vm.Version
  path = $vm.Path
  snapshots = @($snaps)
  networkAdapters = @($nics)
  hardDrives = @($disks)
}
$detail | ConvertTo-Json -Compress
`, name, name, name, name)

	output, err := s.executePowerShell(command)
	if err != nil {
		return VMDetail{}, err
	}

	var detail VMDetail
	err = json.Unmarshal([]byte(output), &detail)
	if err != nil {
		return VMDetail{}, fmt.Errorf("JSON parse error: %v", err)
	}

	return detail, nil
}

// DiskInfo - информация о логическом диске
type DiskInfo struct {
	Drive   string `json:"drive"`
	Label   string `json:"label"`
	TotalGB int64  `json:"totalGB"`
	FreeGB  int64  `json:"freeGB"`
	UsedGB  int64  `json:"usedGB"`
	UsePct  int    `json:"usePct"`
}

// NetAdapter - информация о сетевом адаптере
type NetAdapter struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Speed      string `json:"speed"`
	MacAddress string `json:"macAddress"`
	IPAddress  string `json:"ipAddress"`
}

// HostInfo - информация о хост-системе
type HostInfo struct {
	ComputerName  string       `json:"computerName"`
	OSName        string       `json:"osName"`
	OSVersion     string       `json:"osVersion"`
	CPUModel      string       `json:"cpuModel"`
	CPUCores      int          `json:"cpuCores"`
	CPUThreads    int          `json:"cpuThreads"`
	CPUUsage      float64      `json:"cpuUsage"`
	TotalRAM      int64        `json:"totalRAM"`
	FreeRAM       int64        `json:"freeRAM"`
	UsedRAM       int64        `json:"usedRAM"`
	RAMUsePct     int          `json:"ramUsePct"`
	Uptime        string       `json:"uptime"`
	UptimeSeconds int64        `json:"uptimeSeconds"`
	Disks         []DiskInfo   `json:"disks"`
	NetAdapters   []NetAdapter `json:"netAdapters"`
	VMCount       int          `json:"vmCount"`
	VMRunning     int          `json:"vmRunning"`
}

func (s *Service) GetHostInfo() (HostInfo, error) {
	command := `
$os = Get-CimInstance Win32_OperatingSystem
$cpu = Get-CimInstance Win32_Processor | Select-Object -First 1
$cs = Get-CimInstance Win32_ComputerSystem
$cpuLoad = (Get-CimInstance Win32_Processor | Measure-Object -Property LoadPercentage -Average).Average
$upSpan = New-TimeSpan -Start $os.LastBootUpTime
$totalRAM = [long]$cs.TotalPhysicalMemory
$freeRAM = [long]($os.FreePhysicalMemory * 1024)
$usedRAM = $totalRAM - $freeRAM
$ramPct = [math]::Round(($usedRAM / $totalRAM) * 100)

$disks = @(Get-CimInstance Win32_LogicalDisk -Filter "DriveType=3" | ForEach-Object {
  $totalGB = [math]::Round($_.Size / 1GB)
  $freeGB = [math]::Round($_.FreeSpace / 1GB)
  $usedGB = $totalGB - $freeGB
  $pct = if($totalGB -gt 0){[math]::Round(($usedGB/$totalGB)*100)}else{0}
  @{ drive=$_.DeviceID; label=$_.VolumeName; totalGB=$totalGB; freeGB=$freeGB; usedGB=$usedGB; usePct=$pct }
})

$nets = @(Get-NetAdapter -ErrorAction SilentlyContinue | ForEach-Object {
  $ip = (Get-NetIPAddress -InterfaceIndex $_.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue | Select-Object -First 1).IPAddress
  $spd = if($_.LinkSpeed){$_.LinkSpeed}else{"N/A"}
  @{ name=$_.Name; status=$_.Status; speed=$spd; macAddress=$_.MacAddress; ipAddress=$ip }
})

$allVMs = @(Get-VM)
$runVMs = @($allVMs | Where-Object { $_.State -eq 'Running' })

$info = @{
  computerName = $cs.Name
  osName = $os.Caption
  osVersion = $os.Version
  cpuModel = $cpu.Name
  cpuCores = [int]$cpu.NumberOfCores
  cpuThreads = [int]$cpu.NumberOfLogicalProcessors
  cpuUsage = [math]::Round($cpuLoad, 1)
  totalRAM = $totalRAM
  freeRAM = $freeRAM
  usedRAM = $usedRAM
  ramUsePct = $ramPct
  uptime = $upSpan.ToString("d\.hh\:mm\:ss")
  uptimeSeconds = [long]$upSpan.TotalSeconds
  disks = $disks
  netAdapters = $nets
  vmCount = $allVMs.Count
  vmRunning = $runVMs.Count
}
$info | ConvertTo-Json -Compress -Depth 3
`
	output, err := s.executePowerShell(command)
	if err != nil {
		return HostInfo{}, err
	}

	var info HostInfo
	err = json.Unmarshal([]byte(output), &info)
	if err != nil {
		return HostInfo{}, fmt.Errorf("JSON parse error: %v", err)
	}

	return info, nil
}

// GetVMSwitches returns list of Hyper-V virtual switch names
func (s *Service) GetVMSwitches() ([]string, error) {
	command := `@(Get-VMSwitch | ForEach-Object { $_.Name }) | ConvertTo-Json -Compress`
	output, err := s.executePowerShell(command)
	if err != nil {
		return nil, err
	}
	if output == "" || output == "null" {
		return []string{}, nil
	}
	var switches []string
	err = json.Unmarshal([]byte(output), &switches)
	if err != nil {
		// single switch returns as string, not array
		var single string
		if err2 := json.Unmarshal([]byte(output), &single); err2 == nil {
			return []string{single}, nil
		}
		return nil, fmt.Errorf("JSON parse error: %v", err)
	}
	return switches, nil
}

// GetHostInfoAPI удовлетворяет интерфейс api.VMController
func (s *Service) GetHostInfoAPI() (any, error) {
	return s.GetHostInfo()
}

// GetVMDetailAPI удовлетворяет интерфейс api.VMController
func (s *Service) GetVMDetailAPI(vmName string) (any, error) {
	return s.GetVMDetail(vmName)
}

// GetVMsAPI удовлетворяет интерфейс api.VMController (если использовать напрямую)
func (s *Service) GetVMsAPI() (any, error) {
	return s.GetVMs()
}
