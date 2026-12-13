<#
.SYNOPSIS
    Menginstal daemon FJ-Desktop (opsional) dan mengarahkan DNS adapter aktif ke 127.0.0.1.
#>
[CmdletBinding()]
param(
    [string]$BinaryPath = (Join-Path $PSScriptRoot "fj-desktop.exe"),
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
Write-Host "Cache DNS Windows telah dibersihkan. FJ-Desktop DNS Sinkhole aktif."
