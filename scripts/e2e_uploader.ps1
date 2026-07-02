param(
    [ValidateSet("all", "edf", "fif")]
    [string]$Mode = "all"
)

$ErrorActionPreference = "Stop"

$Root = Resolve-Path (Join-Path $PSScriptRoot "..")
Set-Location $Root

$DataDir = Join-Path ([System.IO.Path]::GetTempPath()) ("eegdb-e2e-" + [System.Guid]::NewGuid().ToString("N"))
$PyRoot = Join-Path $Root "python_client"
$Python = if (Get-Command python -ErrorAction SilentlyContinue) { "python" } elseif (Get-Command python3 -ErrorAction SilentlyContinue) { "python3" } else { throw "python not found" }
$env:PYTHONPATH = $PyRoot
$ServerProcess = $null

function Get-FreePort {
    $listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Parse("127.0.0.1"), 0)
    $listener.Start()
    try {
        return $listener.LocalEndpoint.Port
    } finally {
        $listener.Stop()
    }
}

function Test-TcpPort([int]$Port) {
    $client = [System.Net.Sockets.TcpClient]::new()
    try {
        $async = $client.BeginConnect("127.0.0.1", $Port, $null, $null)
        if (-not $async.AsyncWaitHandle.WaitOne(1000)) {
            return $false
        }
        $client.EndConnect($async)
        return $true
    } catch {
        return $false
    } finally {
        $client.Close()
    }
}

function Test-PythonImport([string]$ModuleList) {
    $oldErrorActionPreference = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        & $Python -c "import $ModuleList" *> $null
        return $LASTEXITCODE -eq 0
    } finally {
        $ErrorActionPreference = $oldErrorActionPreference
    }
}

function Cleanup {
    if ($ServerProcess -and -not $ServerProcess.HasExited) {
        Stop-Process -Id $ServerProcess.Id -Force -ErrorAction SilentlyContinue
    }
    if (Test-Path $DataDir) {
        Remove-Item -Recurse -Force $DataDir
    }
}

try {
    New-Item -ItemType Directory -Force -Path $DataDir | Out-Null

    if (-not (Test-PythonImport "numpy, pyedflib, mne")) {
        Write-Host "Installing Python dependencies..."
        & $Python -m pip install -q -r (Join-Path $PyRoot "eegdb_uploader/requirements.txt")
    }

    $env:CGO_ENABLED = "1"
    if (-not (Test-Path (Join-Path $Root "testdata/sample.edf"))) {
        Write-Host "Generating EDF fixtures..."
        & go run ./cmd/gentestfixtures ./testdata
    }
    if (-not (Test-Path (Join-Path $Root "testdata/sample_eeg.fif"))) {
        Write-Host "Generating FIF fixture..."
        & $Python (Join-Path $PyRoot "eegdb_uploader/scripts/gen_fif_fixture.py") -o (Join-Path $Root "testdata/sample_eeg.fif")
    }

    $HttpPort = Get-FreePort
    $TcpPort = Get-FreePort
    $ConfigYaml = Join-Path $DataDir "eegdb.yaml"
    @"
server:
  http_port: $HttpPort
  tcp_port: $TcpPort
  read_timeout: 30s
  write_timeout: 30s
storage:
  data_dir: $($DataDir -replace '\\','/')/db
  flush_interval: 0
  compaction_interval: 0
gc:
  interval: 0
  grace_period: 24h
cluster:
  snowflake_node_id: 1
logging:
  level: info
  format: text
"@ | Set-Content -Encoding ASCII $ConfigYaml

    Write-Host "Starting EEGDB server (HTTP $HttpPort, TCP $TcpPort)..."
    $serverLog = Join-Path $DataDir "server.log"
    $serverErr = Join-Path $DataDir "server.err.log"
    $startArgs = @{
        FilePath = "go"
        ArgumentList = @("run", "./cmd/eegdb", "-config", $ConfigYaml, "-server", "-server-tcp")
        RedirectStandardOutput = $serverLog
        RedirectStandardError = $serverErr
        PassThru = $true
    }
    if ($IsWindows -or $env:OS -eq "Windows_NT") {
        $startArgs.WindowStyle = "Hidden"
    }
    $ServerProcess = Start-Process @startArgs

    $ready = $false
    for ($i = 0; $i -lt 60; $i++) {
        try {
            Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:$HttpPort/health" -TimeoutSec 1 | Out-Null
            if (Test-TcpPort $TcpPort) {
                $ready = $true
                break
            }
        } catch {
            Start-Sleep -Milliseconds 500
        }
    }
    if (-not $ready) {
        Write-Error "Server failed to start. Log:"
        if (Test-Path $serverLog) { Get-Content $serverLog -Tail 50 | Write-Error }
        if (Test-Path $serverErr) { Get-Content $serverErr -Tail 50 | Write-Error }
        exit 1
    }

    function Invoke-EdfE2E {
        $src = Join-Path $Root "testdata/sample.edf"
        $out = Join-Path $DataDir "roundtrip.edf"
        Write-Host "=== EDF round-trip ==="
        $studyId = (& $Python -m eegdb_uploader --host 127.0.0.1 --tcp-port $TcpPort upload --lab e2e --paradigm edf-roundtrip --device test-edf $src).Trim()
        Write-Host "Study ID: $studyId"
        & $Python -m eegdb_uploader --host 127.0.0.1 --tcp-port $TcpPort download $studyId -o $out -f edf
        $code = @"
import pyedflib
src = pyedflib.EdfReader(r"$src")
dst = pyedflib.EdfReader(r"$out")
try:
    assert src.signals_in_file == dst.signals_in_file
    for i in range(src.signals_in_file):
        a = src.readSignal(i)
        b = dst.readSignal(i)
        assert len(a) == len(b), (i, len(a), len(b))
    print("OK: EDF channel count and sample lengths match")
finally:
    src.close()
    dst.close()
"@
        & $Python -c $code
    }

    function Invoke-FifE2E {
        $src = Join-Path $Root "testdata/sample_eeg.fif"
        $out = Join-Path $DataDir "roundtrip.fif"
        Write-Host "=== FIF round-trip ==="
        $studyId = (& $Python -m eegdb_uploader --host 127.0.0.1 --tcp-port $TcpPort upload --lab e2e --paradigm fif-roundtrip --device test-fif $src).Trim()
        Write-Host "Study ID: $studyId"
        & $Python -m eegdb_uploader --host 127.0.0.1 --tcp-port $TcpPort download $studyId -o $out -f fif
        $code = @"
import mne
import numpy as np
src = mne.io.read_raw_fif(r"$src", preload=True, verbose=False)
dst = mne.io.read_raw_fif(r"$out", preload=True, verbose=False)
assert src.ch_names == dst.ch_names
assert src.n_times == dst.n_times
for name in src.ch_names:
    a = src.get_data(picks=[name])[0]
    b = dst.get_data(picks=[name])[0]
    assert a.shape == b.shape
    corr = np.corrcoef(a, b)[0, 1]
    assert corr > 0.99, (name, corr)
assert len(src.annotations) == len(dst.annotations)
print("OK: FIF channels, samples, and annotations match")
"@
        & $Python -c $code
    }

    if ($Mode -in @("all", "edf")) {
        Invoke-EdfE2E
    }
    if ($Mode -in @("all", "fif")) {
        Invoke-FifE2E
    }

    Write-Host "E2E uploader test passed ($Mode)."
} finally {
    Cleanup
}
