# One-time install, run in PowerShell AS ADMIN from the repo root.
# Task runs as YOU (needs your logon session for Docker Desktop), at logon + every 5 min.
$src = Join-Path $PSScriptRoot "runner-watchdog.ps1"
$dst = Join-Path $env:USERPROFILE "runner-watchdog.ps1"
Copy-Item $src $dst -Force
$act = New-ScheduledTaskAction -Execute "powershell.exe" -Argument "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$dst`""
$trg = @(
  (New-ScheduledTaskTrigger -AtLogOn -User "$env:USERDOMAIN\$env:USERNAME"),
  (New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 5))
)
$set = New-ScheduledTaskSettingsSet -StartWhenAvailable -MultipleInstances IgnoreNew -ExecutionTimeLimit (New-TimeSpan -Minutes 10) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
$pri = New-ScheduledTaskPrincipal -UserId "$env:USERDOMAIN\$env:USERNAME" -LogonType Interactive -RunLevel Highest
Register-ScheduledTask -TaskName OMRunnerWatchdog -Action $act -Trigger $trg -Settings $set -Principal $pri -Force | Out-Null
Start-ScheduledTask -TaskName OMRunnerWatchdog
"Installed. Log: $env:USERPROFILE\runner-watchdog.log"
