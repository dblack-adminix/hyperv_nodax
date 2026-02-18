# ============================================================
#  NODAX Hyper-V Borg - Full Installer
#  Builds, deploys, registers service, tray autostart, shortcut
# ============================================================

# --- Config ---
$serviceName  = "NODAXHyperVBorg"
$displayName  = "NODAX Hyper-V Borg Server"
$description  = "Automated VM backup and management service for Hyper-V"
$installDir   = "C:\Program Files\Nodax"
$projectDir   = $PSScriptRoot
$buildDir     = "$projectDir\build\bin"

$srcServer = "$buildDir\nodax-server.exe"
$srcGui    = "$buildDir\nodax.exe"
$srcTray   = "$buildDir\nodax-tray.exe"
$srcIcon   = "$projectDir\deploy\logonx.ico"

$dstServer = "$installDir\nodax-server.exe"
$dstGui    = "$installDir\nodax.exe"
$dstTray   = "$installDir\nodax-tray.exe"
$dstIcon   = "$installDir\logonx.ico"

# ============================================================
Write-Host ""
Write-Host "  ======================================" -ForegroundColor Cyan
Write-Host "       NODAX Hyper-V Borg Installer      " -ForegroundColor Cyan
Write-Host "  ======================================" -ForegroundColor Cyan
Write-Host ""

# --- 0. Admin check ---
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Host "  [ERROR] This script requires administrator privileges" -ForegroundColor Red
    Write-Host "  Right-click PowerShell -> Run as Administrator" -ForegroundColor Gray
    pause
    exit 1
}

# --- 1. Build ---
Write-Host "[1/9] Building binaries..." -ForegroundColor Yellow

Push-Location $projectDir
try {
    if (-not (Test-Path $srcServer)) {
        Write-Host "  Building nodax-server.exe..." -ForegroundColor Gray
        & go build -o $srcServer ./cmd/server
        if ($LASTEXITCODE -ne 0) { throw "Failed to build nodax-server.exe" }
    }
    Write-Host "  [OK] nodax-server.exe" -ForegroundColor Green

    if (-not (Test-Path $srcGui)) {
        Write-Host "  Building nodax.exe via wails..." -ForegroundColor Gray
        & wails build
        if ($LASTEXITCODE -ne 0) { throw "Failed to build nodax.exe" }
    }
    Write-Host "  [OK] nodax.exe" -ForegroundColor Green

    if (-not (Test-Path $srcTray)) {
        Write-Host "  Building nodax-tray.exe..." -ForegroundColor Gray
        & go build -ldflags "-H windowsgui" -o $srcTray ./cmd/tray
        if ($LASTEXITCODE -ne 0) { throw "Failed to build nodax-tray.exe" }
    }
    Write-Host "  [OK] nodax-tray.exe" -ForegroundColor Green
} finally {
    Pop-Location
}

# --- 2. Stop everything ---
Write-Host "[2/9] Stopping running processes and service..." -ForegroundColor Yellow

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
Write-Host "[3/9] Preparing install directory..." -ForegroundColor Yellow

if (-not (Test-Path $installDir)) {
    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
}
Write-Host "  [OK] $installDir" -ForegroundColor Green

# --- 4. Copy files ---
Write-Host "[4/9] Copying files..." -ForegroundColor Yellow

Copy-Item $srcServer $dstServer -Force
Write-Host "  [OK] nodax-server.exe" -ForegroundColor Green
Copy-Item $srcGui $dstGui -Force
Write-Host "  [OK] nodax.exe" -ForegroundColor Green
Copy-Item $srcTray $dstTray -Force
Write-Host "  [OK] nodax-tray.exe" -ForegroundColor Green
if (Test-Path $srcIcon) {
    Copy-Item $srcIcon $dstIcon -Force
    Write-Host "  [OK] logonx.ico" -ForegroundColor Green
}

# --- 5. Register service ---
Write-Host "[5/9] Registering Windows service..." -ForegroundColor Yellow

$existingSvc = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
if ($existingSvc) {
    sc.exe delete $serviceName 2>&1 | Out-Null
    Start-Sleep -Seconds 3
}

sc.exe create $serviceName binPath= "`"$dstServer`"" start= auto DisplayName= "`"$displayName`"" 2>&1 | Out-Null
sc.exe description $serviceName "`"$description`"" 2>&1 | Out-Null
sc.exe config $serviceName obj= LocalSystem 2>&1 | Out-Null
sc.exe failure $serviceName reset= 86400 actions= restart/60000/restart/60000/restart/60000 2>&1 | Out-Null
Write-Host "  [OK] Service registered - auto start, LocalSystem" -ForegroundColor Green

# --- 6. Tray autostart ---
Write-Host "[6/9] Configuring tray autostart..." -ForegroundColor Yellow

$regKey = "HKLM:\Software\Microsoft\Windows\CurrentVersion\Run"
$regVal = "`"$dstTray`""
New-ItemProperty -Path $regKey -Name "NODAX Tray" -Value $regVal -PropertyType String -Force | Out-Null
Write-Host "  [OK] Tray added to autostart" -ForegroundColor Green

# --- 7. Firewall rule ---
Write-Host "[7/9] Configuring firewall..." -ForegroundColor Yellow

Remove-NetFirewallRule -DisplayName "NODAX API" -ErrorAction SilentlyContinue
New-NetFirewallRule -DisplayName "NODAX API" -Direction Inbound -LocalPort 9000 -Protocol TCP -Action Allow | Out-Null
Write-Host "  [OK] Port 9000 TCP allowed" -ForegroundColor Green

# --- 8. Desktop shortcut ---
Write-Host "[8/9] Creating desktop shortcut..." -ForegroundColor Yellow

try {
    $lnkPath = "C:\Users\Public\Desktop\NODAX Manager.lnk"
    $WshShell = New-Object -ComObject WScript.Shell
    $shortcut = $WshShell.CreateShortcut($lnkPath)
    $shortcut.TargetPath = $dstGui
    $shortcut.WorkingDirectory = $installDir
    if (Test-Path $dstIcon) {
        $shortcut.IconLocation = "$dstIcon,0"
    }
    $shortcut.Save()
    Write-Host "  [OK] NODAX Manager.lnk on Desktop" -ForegroundColor Green
} catch {
    Write-Host "  [WARN] Could not create shortcut: $_" -ForegroundColor DarkYellow
}

# --- 9. Start service + tray ---
Write-Host "[9/9] Starting service and tray..." -ForegroundColor Yellow

Start-Service -Name $serviceName -ErrorAction SilentlyContinue
Start-Sleep -Seconds 2
Start-Process -FilePath $dstTray -ErrorAction SilentlyContinue

$svc = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
$svcStatus = "Unknown"
if ($svc) { $svcStatus = $svc.Status.ToString() }

$statusColor = "Red"
if ($svcStatus -eq "Running") { $statusColor = "Green" }

Write-Host "  [OK] Service: $svcStatus" -ForegroundColor $statusColor
Write-Host "  [OK] Tray started" -ForegroundColor Green

# --- Summary ---
Write-Host ""
Write-Host "  ======================================" -ForegroundColor Green
Write-Host "       Installation Complete!             " -ForegroundColor Green
Write-Host "  ======================================" -ForegroundColor Green
Write-Host ""
Write-Host "  Install Dir:    $installDir"
Write-Host "  Service:        $serviceName [$svcStatus]"
Write-Host "  Server:         $dstServer"
Write-Host "  GUI:            $dstGui"
Write-Host "  Tray:           $dstTray"
Write-Host "  Tray Autostart: Yes"
Write-Host "  Firewall:       Port 9000 TCP"
Write-Host "  Shortcut:       Public Desktop"
Write-Host ""
Write-Host "  Commands:" -ForegroundColor Yellow
Write-Host "    Start-Service $serviceName"
Write-Host "    Stop-Service $serviceName"
Write-Host "    Restart-Service $serviceName"
Write-Host ""
pause
