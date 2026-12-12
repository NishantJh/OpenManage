# OpenManage CI runner watchdog (Windows host). Run by Scheduled Task OMRunnerWatchdog.
# Order: WSL distro up -> Docker answers in WSL -> runner services active.
# Restarts only what is broken. Cooldown stops restart loops. Log: %USERPROFILE%\runner-watchdog.log
param(
  [string]$Distro   = "Ubuntu-24.04",
  [string[]]$Services = @("actions.runner.NishantJh-OpenManage.WSL2-1","actions.runner.NishantJh-OpenManage.wsl2-4"),
  [int]$DockerWaitSec = 240,
  [int]$CooldownMin = 15
)
$ErrorActionPreference = "Continue"
$log = Join-Path $env:USERPROFILE "runner-watchdog.log"
$stamp = Join-Path $env:USERPROFILE "runner-watchdog.dockerrestart"
function Log($m) {
  if ((Test-Path $log) -and (Get-Item $log).Length -gt 1MB) { Move-Item $log "$log.old" -Force }
  "$(Get-Date -Format s) $m" | Add-Content $log
}
# One instance at a time.
$mutex = New-Object System.Threading.Mutex($false, "Global\OMRunnerWatchdog")
if (-not $mutex.WaitOne(0)) { exit 0 }
try {
  function WslRoot { param([string]$cmd) (& wsl.exe -d $Distro -u root -- sh -c $cmd) 2>&1 }
  function DockerOk { & wsl.exe -d $Distro -u root -- docker info *> $null; return ($LASTEXITCODE -eq 0) }

  # 1. Distro must start (a wsl call boots it; systemd then starts the runner services).
  $out = (WslRoot "true") -join " "
  if ($LASTEXITCODE -ne 0) {
    # Disk locked/missing (e.g. distro VHD on a drive being cloned) or WSL broken. Do NOT shutdown or restart Docker: it cannot help.
    $clean = ($out -replace "`0","").Trim()
    $last = if (Test-Path "$log.wsl") { (Get-Item "$log.wsl").LastWriteTime } else { [datetime]::MinValue }
    if (((Get-Date) - $last).TotalMinutes -ge $CooldownMin) { Log "WSL distro $Distro unavailable (disk locked or missing?): $clean. Backing off, will retry next run."; New-Item "$log.wsl" -ItemType File -Force | Out-Null }
    exit 3
  }
  # systemd must be PID 1 for the services.
  $init = (WslRoot "ps -p 1 -o comm=") -join ""
  if ($init -notmatch "systemd") { Log "systemd is not PID 1 in $Distro (init=$init). Add [boot] systemd=true to /etc/wsl.conf. Stopping."; exit 2 }

  # 2. Docker Desktop must answer.
  $restarted = $false
  if (-not (DockerOk)) {
    $last = if (Test-Path $stamp) { (Get-Item $stamp).LastWriteTime } else { [datetime]::MinValue }
    if (((Get-Date) - $last).TotalMinutes -lt $CooldownMin) { Log "docker down, in cooldown"; exit 1 }
    New-Item $stamp -ItemType File -Force | Out-Null
    Log "docker down: restarting Docker Desktop"
    $dd = Join-Path $env:ProgramFiles "Docker\Docker\Docker Desktop.exe"
    # Docker Desktop 4.37+: `docker desktop restart`. Fall back to kill + start.
    & docker.exe desktop restart 2>&1 | Out-Null
    if ($LASTEXITCODE -ne 0) {
      Get-Process "Docker Desktop","com.docker.backend","com.docker.proxy" -ErrorAction SilentlyContinue | Stop-Process -Force
      Start-Sleep 5
      Start-Process $dd
    }
    for ($t = 0; $t -lt $DockerWaitSec; $t += 10) { Start-Sleep 10; if (DockerOk) { break } }
    if (-not (DockerOk)) { Log "docker still down after ${DockerWaitSec}s"; exit 1 }
    Log "docker back"
    $restarted = $true
  }

  # 3. Runner services (restart all if Docker was restarted, since jobs lost their socket).
  foreach ($s in $Services) {
    $st = ((WslRoot "systemctl is-active $s") -join "").Trim()
    if ($st -ne "active" -or $restarted) {
      Log "restart $s (was $st)"
      $null = WslRoot "systemctl restart $s"
      Start-Sleep 5
      $st2 = ((WslRoot "systemctl is-active $s") -join "").Trim()
      if ($st2 -ne "active") { Log "FAILED $s is $st2 : $((WslRoot "journalctl -u $s -n 5 --no-pager") -join ' | ')" }
    }
  }
} finally { $mutex.ReleaseMutex() }
