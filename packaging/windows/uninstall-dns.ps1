<#
.SYNOPSIS
    Mengembalikan konfigurasi DNS ke DHCP dan menghapus task FJ-Desktop.
#>
[CmdletBinding()]
param()

$ErrorActionPreference = "Stop"

# Pastikan script dijalankan sebagai Administrator.
$principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw "Script ini harus dijalankan sebagai Administrator (Run as Administrator)."
}

$adapters = Get-NetAdapter | Where-Object { $_.Status -eq 'Up' }
foreach ($adapter in $adapters) {
    Set-DnsClientServerAddress -InterfaceIndex $adapter.ifIndex -ResetServerAddresses
    Write-Host "DNS pada adapter '$($adapter.Name)' dikembalikan ke DHCP."
}

Clear-DnsClientCache

$taskName = "FJ-Desktop"
$existingTask = Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue
if ($existingTask) {
    if ($existingTask.State -eq 'Running') {
        Stop-ScheduledTask -TaskName $taskName
    }
    Unregister-ScheduledTask -TaskName $taskName -Confirm:$false
    Write-Host "Scheduled Task '$taskName' telah dihapus."
}

Get-Process -Name "fj-desktop" -ErrorAction SilentlyContinue | Stop-Process -Force
Write-Host "Pengaturan DNS Windows telah dipulihkan ke normal."
