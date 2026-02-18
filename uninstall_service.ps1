# ============================================================
#  NODAX Hyper-V Borg — Full Uninstaller
# ============================================================

$ErrorActionPreference = "SilentlyContinue"

$serviceName = "NODAXHyperVBorg"
$installDir  = "C:\Program Files\Nodax"

Write-Host ""
Write-Host "  ╔══════════════════════════════════════╗" -ForegroundColor Cyan
Write-Host "  ║    NODAX Hyper-V Borg Uninstaller    ║" -ForegroundColor Cyan
Write-Host "  ╚══════════════════════════════════════╝" -ForegroundColor Cyan
Write-Host ""

# Admin check
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Host "  [ERROR] This script requires administrator privileges" -ForegroundColor Red
    pause
    exit 1
}

# Confirm
$confirm = Read-Host "  Remove NODAX completely? (y/N)"
if ($confirm -ne 'y' -and $confirm -ne 'Y') {
    Write-Host "  Cancelled." -ForegroundColor Gray
    pause
    exit 0
}

# 1. Stop service
Write-Host "[1/6] Stopping service..." -ForegroundColor Yellow
$svc = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
if ($svc) {
    Stop-Service -Name $serviceName -Force -ErrorAction SilentlyContinue
    Start-Sleep -Seconds 2
}

# 2. Stop processes
Write-Host "[2/6] Stopping processes..." -ForegroundColor Yellow
foreach ($proc in @("nodax-tray", "nodax", "nodax-server")) {
    Stop-Process -Name $proc -Force -ErrorAction SilentlyContinue
}
Start-Sleep -Seconds 1

# 3. Remove service
Write-Host "[3/6] Removing Windows service..." -ForegroundColor Yellow
if ($svc) {
    sc.exe delete $serviceName | Out-Null
    Write-Host "  [OK] Service removed" -ForegroundColor Green
} else {
    Write-Host "  [SKIP] Service not found" -ForegroundColor Gray
}

# 4. Remove tray autostart
Write-Host "[4/6] Removing tray from autostart..." -ForegroundColor Yellow
$regPath = "HKLM:\Software\Microsoft\Windows\CurrentVersion\Run"
Remove-ItemProperty -Path $regPath -Name "NODAX Tray" -ErrorAction SilentlyContinue
Write-Host "  [OK] Tray autostart removed" -ForegroundColor Green

# 5. Remove firewall rule
Write-Host "[5/6] Removing firewall rule..." -ForegroundColor Yellow
Remove-NetFirewallRule -DisplayName "NODAX API" -ErrorAction SilentlyContinue
Write-Host "  [OK] Firewall rule removed" -ForegroundColor Green

# 6. Remove desktop shortcut
Write-Host "[6/6] Removing desktop shortcut..." -ForegroundColor Yellow
$publicDesktop = [Environment]::GetFolderPath("CommonDesktopDirectory")
if (-not $publicDesktop) { $publicDesktop = "C:\Users\Public\Desktop" }
$shortcutPath = "$publicDesktop\NODAX Manager.lnk"
if (Test-Path $shortcutPath) {
    Remove-Item $shortcutPath -Force
    Write-Host "  [OK] Shortcut removed" -ForegroundColor Green
} else {
    Write-Host "  [SKIP] Shortcut not found" -ForegroundColor Gray
}

# Optional: remove install directory
Write-Host ""
$removeFiles = Read-Host "  Also delete install directory $installDir ? (y/N)"
if ($removeFiles -eq 'y' -or $removeFiles -eq 'Y') {
    Remove-Item -Recurse -Force $installDir -ErrorAction SilentlyContinue
    Write-Host "  [OK] $installDir removed" -ForegroundColor Green
} else {
    Write-Host "  [SKIP] Files kept at $installDir" -ForegroundColor Gray
}

Write-Host ""
Write-Host "  ╔══════════════════════════════════════╗" -ForegroundColor Green
Write-Host "  ║       Uninstall Complete!             ║" -ForegroundColor Green
Write-Host "  ╚══════════════════════════════════════╝" -ForegroundColor Green
Write-Host ""
pause
