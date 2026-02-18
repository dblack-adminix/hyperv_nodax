# ============================================================
#  NODAX Hyper-V Borg - Deploy Installer
#  Installs pre-built binaries, registers service, tray, shortcut
# ============================================================

$serviceName  = "NODAXHyperVBorg"
$displayName  = "NODAX Hyper-V Borg Server"
$description  = "Automated VM backup and management service for Hyper-V"
$installDir   = "C:\Program Files\Nodax"
$deployDir    = $PSScriptRoot

$files = @("nodax-server.exe", "nodax.exe", "nodax-tray.exe", "logonx.ico")

# ============================================================
Write-Host ""
Write-Host "  ======================================" -ForegroundColor Cyan
Write-Host "       NODAX Hyper-V Borg Installer      " -ForegroundColor Cyan
Write-Host "  ======================================" -ForegroundColor Cyan
Write-Host ""

# --- 0. Admin check ---
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Host "  [ERROR] Requires administrator privileges!" -ForegroundColor Red
    Write-Host "  Right-click PowerShell -> Run as Administrator" -ForegroundColor Gray
    pause
    exit 1
}

# --- 1. Verify files ---
Write-Host "[1/8] Checking binaries..." -ForegroundColor Yellow
$missing = @()
foreach ($f in $files) {
    if (-not (Test-Path "$deployDir\$f")) { $missing += $f }
}
if ($missing.Count -gt 0) {
    Write-Host "  [ERROR] Missing files: $($missing -join ', ')" -ForegroundColor Red
    pause
    exit 1
}
Write-Host "  [OK] All binaries found" -ForegroundColor Green

# --- 2. Stop everything ---
Write-Host "[2/8] Stopping running processes and service..." -ForegroundColor Yellow
$svc = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
if ($svc -and $svc.Status -eq 'Running') {
    Stop-Service -Name $serviceName -Force -ErrorAction SilentlyContinue
    Start-Sleep -Seconds 2
}
Stop-Process -Name "nodax-tray" -Force -ErrorAction SilentlyContinue
Stop-Process -Name "nodax" -Force -ErrorAction SilentlyContinue
Stop-Process -Name "nodax-server" -Force -ErrorAction SilentlyContinue
Start-Sleep -Seconds 1
Write-Host "  [OK] All processes stopped" -ForegroundColor Green

# --- 3. Create install directory ---
Write-Host "[3/8] Preparing install directory..." -ForegroundColor Yellow
if (-not (Test-Path $installDir)) {
    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
}
Write-Host "  [OK] $installDir" -ForegroundColor Green

# --- 4. Copy files ---
Write-Host "[4/8] Copying files..." -ForegroundColor Yellow
foreach ($f in $files) {
    $src = "$deployDir\$f"
    if (Test-Path $src) {
        Copy-Item $src "$installDir\$f" -Force
        Write-Host "  [OK] $f" -ForegroundColor Green
    }
}

# --- 5. Register service ---
Write-Host "[5/8] Registering Windows service..." -ForegroundColor Yellow
$existingSvc = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
if ($existingSvc) {
    sc.exe delete $serviceName 2>&1 | Out-Null
    Start-Sleep -Seconds 3
}
$srvPath = "$installDir\nodax-server.exe"
sc.exe create $serviceName binPath= "`"$srvPath`"" start= auto DisplayName= "`"$displayName`"" 2>&1 | Out-Null
sc.exe description $serviceName "`"$description`"" 2>&1 | Out-Null
sc.exe config $serviceName obj= LocalSystem 2>&1 | Out-Null
sc.exe failure $serviceName reset= 86400 actions= restart/60000/restart/60000/restart/60000 2>&1 | Out-Null
Write-Host "  [OK] Service registered - auto start, LocalSystem" -ForegroundColor Green

# --- 6. Tray autostart ---
Write-Host "[6/8] Configuring tray autostart..." -ForegroundColor Yellow
$regKey = "HKLM:\Software\Microsoft\Windows\CurrentVersion\Run"
$regVal = "`"$installDir\nodax-tray.exe`""
New-ItemProperty -Path $regKey -Name "NODAX Tray" -Value $regVal -PropertyType String -Force | Out-Null
Write-Host "  [OK] Tray added to autostart" -ForegroundColor Green

# --- 7. Firewall rule ---
Write-Host "[7/8] Configuring firewall..." -ForegroundColor Yellow
Remove-NetFirewallRule -DisplayName "NODAX API" -ErrorAction SilentlyContinue
New-NetFirewallRule -DisplayName "NODAX API" -Direction Inbound -LocalPort 9000 -Protocol TCP -Action Allow | Out-Null
Write-Host "  [OK] Port 9000 TCP allowed" -ForegroundColor Green

# --- 8. Start service ---
Write-Host "[8/8] Starting service..." -ForegroundColor Yellow
Start-Service -Name $serviceName -ErrorAction SilentlyContinue
Start-Sleep -Seconds 2

$svc = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
$svcStatus = "Unknown"
if ($svc) { $svcStatus = $svc.Status.ToString() }

$statusColor = "Red"
if ($svcStatus -eq "Running") { $statusColor = "Green" }

Write-Host "  [OK] Service: $svcStatus" -ForegroundColor $statusColor

# --- 9. Start tray ---
Write-Host "[9/9] Starting tray..." -ForegroundColor Yellow
Start-Process -FilePath "$installDir\nodax-tray.exe" -WindowStyle Hidden
Write-Host "  [OK] Tray started" -ForegroundColor Green

# --- Summary ---
Write-Host ""
Write-Host "  ======================================" -ForegroundColor Green
Write-Host "       Installation Complete!             " -ForegroundColor Green
Write-Host "  ======================================" -ForegroundColor Green
Write-Host ""
Write-Host "  Install Dir:    $installDir"
Write-Host "  Service:        $serviceName [$svcStatus]"
Write-Host "  API:            http://localhost:9000"
Write-Host "  Firewall:       Port 9000 TCP"
Write-Host ""
Write-Host "  Commands:" -ForegroundColor Yellow
Write-Host "    Start-Service $serviceName"
Write-Host "    Stop-Service $serviceName"
Write-Host "    Restart-Service $serviceName"
Write-Host ""
pause
