# Waits until OpenManage answers on 127.0.0.1:8080 (the first start creates the database), then opens the browser.
for ($i = 0; $i -lt 120; $i++) {
  try {
    Invoke-WebRequest -UseBasicParsing http://127.0.0.1:8080/api/healthz -TimeoutSec 2 | Out-Null
    break
  } catch {
    Start-Sleep -Seconds 1
  }
}
Start-Process http://127.0.0.1:8080
