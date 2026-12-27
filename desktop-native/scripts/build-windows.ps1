$ErrorActionPreference = 'Stop'

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$NativeDir = Split-Path -Parent $ScriptDir
$TempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("dfs-flow-native-build-" + [System.Guid]::NewGuid().ToString("N"))
$ReportDir = Join-Path ([System.IO.Path]::GetTempPath()) ("dfs-flow-native-report-" + [System.Guid]::NewGuid().ToString("N"))

New-Item -ItemType Directory -Path $TempRoot -Force | Out-Null
New-Item -ItemType Directory -Path $ReportDir -Force | Out-Null
$OutFile = Join-Path $ReportDir "selftest.json"
$ErrFile = Join-Path $ReportDir "selftest.err"

$PrevCGO = $env:CGO_ENABLED
$PrevTMP = $env:TMP
$PrevTEMP = $env:TEMP
$PrevTMPDIR = $env:TMPDIR

Push-Location $NativeDir
try {
    $env:CGO_ENABLED = "0"
    $DistDir = Join-Path $NativeDir "dist"
    if (Test-Path $DistDir) {
        Remove-Item -Path $DistDir -Recurse -Force -ErrorAction SilentlyContinue
    }
    Write-Host "[1/3] Building desktop-native (CGO_ENABLED=0 go tool mygo build -skip-installer)..."
    & go tool mygo build -skip-installer
    if ($LASTEXITCODE -ne 0) {
        throw "mygo build failed with exit code $LASTEXITCODE"
    }

    $exe = Get-ChildItem -Path $DistDir -Recurse -Filter "*.exe" | Sort-Object LastWriteTimeUtc -Descending | Select-Object -First 1
    if (-not $exe) {
        throw "built executable not found under desktop-native/dist"
    }
    Write-Host "[2/3] Running --self-test on $($exe.FullName) in isolated temp dir..."

    $env:TMP = $TempRoot
    $env:TEMP = $TempRoot
    $env:TMPDIR = $TempRoot
    $proc = Start-Process -FilePath $exe.FullName -ArgumentList "--self-test" -NoNewWindow -Wait -PassThru -RedirectStandardOutput $OutFile -RedirectStandardError $ErrFile
    $report = if (Test-Path $OutFile) { Get-Content -Path $OutFile -Raw } else { "" }
    $errText = if (Test-Path $ErrFile) { Get-Content -Path $ErrFile -Raw } else { "" }
    if ($proc.ExitCode -ne 0) {
        throw "--self-test failed with exit code $($proc.ExitCode)`nstdout: $report`nstderr: $errText"
    }
    $parsed = $report | ConvertFrom-Json
    $untrackedCount = if ($null -eq $parsed.untracked) { 0 } else { @($parsed.untracked).Count }
    $ownedCount = if ($null -eq $parsed.owned_writes) { 0 } else { @($parsed.owned_writes).Count }
    if (-not $parsed.ok -or $untrackedCount -ne 0 -or $ownedCount -ne 0) {
        throw "--self-test JSON validation failed:`n$report"
    }
    Write-Host $report

    $leaked = @(Get-ChildItem -Path $TempRoot -Force -ErrorAction SilentlyContinue)
    Write-Host "[3/3] LEAKED_COUNT=$($leaked.Count)"
    if ($leaked.Count -ne 0) {
        throw "temp dir leak detected: $($leaked.Name -join ', ')"
    }
} finally {
    $env:CGO_ENABLED = $PrevCGO
    $env:TMP = $PrevTMP
    $env:TEMP = $PrevTEMP
    $env:TMPDIR = $PrevTMPDIR
    Pop-Location
    if (Test-Path $TempRoot) {
        Remove-Item -Path $TempRoot -Recurse -Force -ErrorAction SilentlyContinue
    }
    if (Test-Path $ReportDir) {
        Remove-Item -Path $ReportDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
