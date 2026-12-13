<#
.SYNOPSIS
    Menginstal daemon FJ-Desktop + GUI FJ-GUI (shortcut Start Menu & Startup) dan mengarahkan DNS adapter aktif ke 127.0.0.1.
#>
[CmdletBinding()]
param(
    [string]$BinaryPath = (Join-Path $PSScriptRoot "fj-desktop.exe"),
    [string]$GuiBinaryPath = (Join-Path $PSScriptRoot "fj-gui.exe"),
    [string]$InstallDir = "$env:ProgramData\FJ-Desktop",
    [switch]$SkipTask
)

$ErrorActionPreference = "Stop"

# Pastikan script dijalankan sebagai Administrator.
$principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw "Script ini harus dijalankan sebagai Administrator (Run as Administrator)."
}

if (-not (Test-Path $InstallDir)) {
    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
}

$dataFile = Join-Path $InstallDir "blacklist.json"
if (-not (Test-Path $dataFile)) {
    Set-Content -Path $dataFile -Value "[]" -Encoding UTF8
}

# Fallback ke nama binary artefak release jika dijalankan langsung dari folder download mentah.
if (-not (Test-Path $BinaryPath)) {
    $altBin = Join-Path $PSScriptRoot "fj-desktop-windows-amd64.exe"
    if (Test-Path $altBin) { $BinaryPath = $altBin }
}
if (-not (Test-Path $GuiBinaryPath)) {
    $altGui = Join-Path $PSScriptRoot "fj-gui-windows-amd64.exe"
    if (Test-Path $altGui) { $GuiBinaryPath = $altGui }
}

# Gunakan Scheduled Task (SYSTEM) karena binary Go berjalan sebagai console daemon, bukan Windows SCM service.
if ((Test-Path $BinaryPath) -and (-not $SkipTask)) {
    $targetExe = Join-Path $InstallDir "fj-desktop.exe"
    Copy-Item -Path $BinaryPath -Destination $targetExe -Force

    $taskName = "FJ-Desktop"
    $args = "-dns-addr 127.0.0.1:53 -api-addr 127.0.0.1:8787 -data `"$dataFile`""
    $action = New-ScheduledTaskAction -Execute $targetExe -Argument $args
    $trigger = New-ScheduledTaskTrigger -AtStartup
    $settings = New-ScheduledTaskSettingsSet `
        -AllowStartIfOnBatteries `
        -DontStopIfGoingOnBatteries `
        -RestartCount 3 `
        -RestartInterval (New-TimeSpan -Minutes 1)
    $taskPrincipal = New-ScheduledTaskPrincipal -UserId "NT AUTHORITY\SYSTEM" -LogonType ServiceAccount -RunLevel Highest

    Register-ScheduledTask -TaskName $taskName -Action $action -Trigger $trigger -Settings $settings -Principal $taskPrincipal -Force | Out-Null
    Start-ScheduledTask -TaskName $taskName
    Write-Host "Task '$taskName' berhasil didaftarkan dan dijalankan."
}

# Catatan: fj-gui.exe di-build dengan flag -ldflags="-H=windowsgui" agar berjalan mulus di tray tanpa jendela cmd hitam.
if (Test-Path $GuiBinaryPath) {
    $targetGuiExe = Join-Path $InstallDir "fj-gui.exe"
    Copy-Item -Path $GuiBinaryPath -Destination $targetGuiExe -Force

    $wsh = New-Object -ComObject WScript.Shell
    $shortcutPaths = @(
        "$env:ProgramData\Microsoft\Windows\Start Menu\Programs\FJ-Desktop.lnk",
        "$env:ProgramData\Microsoft\Windows\Start Menu\Programs\StartUp\FJ-Desktop.lnk"
    )
    foreach ($lnkPath in $shortcutPaths) {
        $lnkDir = Split-Path -Parent $lnkPath
        if (-not (Test-Path $lnkDir)) {
            New-Item -ItemType Directory -Path $lnkDir -Force | Out-Null
        }
        $sc = $wsh.CreateShortcut($lnkPath)
        $sc.TargetPath = $targetGuiExe
        $sc.WorkingDirectory = $InstallDir
        $sc.Description = "FJ-Desktop Anti-Judol Monitor & Dashboard"
        $sc.Save()
    }
    Write-Host "Shortcut Start Menu & Startup untuk fj-gui.exe berhasil dibuat."

    if (-not (Get-Process -Name "fj-gui" -ErrorAction SilentlyContinue)) {
        Start-Process -FilePath $targetGuiExe
    }
}

$adapters = Get-NetAdapter | Where-Object { $_.Status -eq 'Up' }
if (-not $adapters) {
    Write-Warning "Tidak ada network adapter aktif yang ditemukan."
    exit 0
}

foreach ($adapter in $adapters) {
    Set-DnsClientServerAddress -InterfaceIndex $adapter.ifIndex -ServerAddresses @("127.0.0.1")
    Write-Host "DNS pada adapter '$($adapter.Name)' diarahkan ke 127.0.0.1"
}

Clear-DnsClientCache
Write-Host "Cache DNS Windows telah dibersihkan. FJ-Desktop DNS Sinkhole & GUI aktif."
