param(
    [string]$Command = "help",
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$Rest
)

$ErrorActionPreference = "Stop"

$Root = Resolve-Path (Join-Path $PSScriptRoot "..")
Set-Location $Root

$BinaryName = "eegdb"
$BuildDir = if ($env:BUILD_DIR) { $env:BUILD_DIR } else { Join-Path $Root "bin" }
$DistDir = if ($env:DIST_DIR) { $env:DIST_DIR } else { Join-Path $Root "dist" }
$ConfigFile = if ($env:EEGDB_CONFIG) { $env:EEGDB_CONFIG } else { Join-Path $Root "eegdb.yaml" }
$MainPkg = "./cmd/eegdb"
$ExeExt = if ($IsWindows -or $env:OS -eq "Windows_NT") { ".exe" } else { "" }
$Binary = Join-Path $BuildDir ($BinaryName + $ExeExt)
$SwagPkg = "github.com/swaggo/swag/cmd/swag@v1.16.6"
$SwagDirs = "cmd/eegdb,internal/transport/httpapi,internal/application"
$PythonClientDir = if ($env:PYTHON_CLIENT_DIR) { $env:PYTHON_CLIENT_DIR } else { Join-Path $Root "..\eegdb-studio" }

function Require-Go {
    if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
        throw "go not found. Install Go 1.25+ and make sure it is on PATH."
    }
}

function Get-VersionString {
    $desc = & git -C $Root describe --tags --always --dirty 2>$null
    if ($LASTEXITCODE -eq 0 -and $desc) {
        return $desc.Trim()
    }
    return "dev"
}

function Invoke-Swagger {
    Require-Go
    Write-Host ">> swag init (docs/)"
    & go run $SwagPkg init -g main.go -d $SwagDirs -o docs --parseInternal --parseDependency
    if ($LASTEXITCODE -ne 0) {
        throw "Swagger generation failed"
    }
}

function Invoke-ProtocolFixtures {
    Require-Go
    Write-Host ">> generate Protobuf v1 TCP fixtures"
    & go run ./tests/gentcpfixtures
    if ($LASTEXITCODE -ne 0) {
        throw "TCP protocol fixture generation failed"
    }
}

function Invoke-ProtocolGenerate {
    & (Join-Path $PSScriptRoot "../proto/proto.ps1") generate
    if ($LASTEXITCODE -ne 0) {
        throw "Protobuf generation failed"
    }
}

function Invoke-Generate {
    Invoke-Swagger
    Invoke-ProtocolGenerate
    Invoke-ProtocolFixtures
}

function Invoke-SyncPythonProtocol {
    Invoke-ProtocolGenerate
    Invoke-ProtocolFixtures
    & python proto/sync_python_protocol.py --client-dir $PythonClientDir
    if ($LASTEXITCODE -ne 0) {
        throw "Python protocol artifact synchronization failed"
    }
}

function Invoke-CheckPythonProtocol {
    & python proto/sync_python_protocol.py --client-dir $PythonClientDir --check
    if ($LASTEXITCODE -ne 0) {
        throw "Python protocol artifacts are stale"
    }
}

function Invoke-VerifyGenerated {
    Invoke-Generate
    & git diff --exit-code -- docs/docs.go docs/swagger.json docs/swagger.yaml tests/testdata/tcp_protobuf_v1/frames.json
    if ($LASTEXITCODE -ne 0) {
        throw "generated files are stale; review and commit the diff"
    }
    Write-Host ">> generated files are current"
}

function Invoke-ProtocolTest {
    Require-Go
    Write-Host ">> TCP protocol tests"
    & go test ./internal/transport/httpapi ./internal/transport/tcpapi
    if ($LASTEXITCODE -ne 0) {
        throw "TCP protocol tests failed"
    }
}

function Invoke-Build {
    Invoke-Swagger
    Require-Go
    New-Item -ItemType Directory -Force -Path $BuildDir | Out-Null
    Write-Host ">> building $Binary ($MainPkg)"
    $env:CGO_ENABLED = "1"
    & go build -trimpath -ldflags "-s -w" -o $Binary $MainPkg
    Write-Host ">> ok: $Binary"
}

function Invoke-Package {
    Invoke-Build
    $ver = Get-VersionString
    $goos = (& go env GOOS).Trim()
    $goarch = (& go env GOARCH).Trim()
    $name = "eegdb-$ver-$goos-$goarch"
    $pkgDir = Join-Path $DistDir $name
    New-Item -ItemType Directory -Force -Path $pkgDir | Out-Null
    $thirdPartyDir = Join-Path $pkgDir "THIRD_PARTY_LICENSES"
    New-Item -ItemType Directory -Force -Path $thirdPartyDir | Out-Null

    Copy-Item -Force $Binary $pkgDir
    Copy-Item -Force README.md,README.en.md,config.example.yaml,LICENSE,NOTICE,COMMERCIAL_LICENSE.md $pkgDir -ErrorAction Stop
    # Rebase the standalone API guide from docs/zh-CN/reference to the package root.
    $api = Get-Content -Raw -Encoding UTF8 "docs/zh-CN/reference/http-api.md"
    $api = $api.Replace("](README.md)", "](docs/zh-CN/reference/README.md)")
    $api = $api.Replace("](../../../", "](").Replace("](../../", "](docs/").Replace("](../", "](docs/zh-CN/")
    Set-Content -Encoding UTF8 -Path (Join-Path $pkgDir "API.md") -Value $api
    Copy-Item -Recurse -Force "docs" (Join-Path $pkgDir "docs")
    Copy-Item -Force "THIRD_PARTY_LICENSES/*-LICENSE" $thirdPartyDir -ErrorAction Stop

    $runPs1 = Join-Path $pkgDir "run-server.ps1"
    $exeName = Split-Path -Leaf $Binary
    @"
`$Dir = Split-Path -Parent `$MyInvocation.MyCommand.Path
`$Config = if (`$env:EEGDB_CONFIG) { `$env:EEGDB_CONFIG } else { Join-Path `$Dir "eegdb.yaml" }
if (-not (Test-Path `$Config)) {
    `$Config = Join-Path `$Dir "config.example.yaml"
}
& (Join-Path `$Dir "$exeName") serve --config `$Config
"@ | Set-Content -Encoding ASCII $runPs1

    $archive = Join-Path $DistDir "$name.zip"
    if (Test-Path $archive) {
        Remove-Item -Force $archive
    }
    Compress-Archive -Path $pkgDir -DestinationPath $archive
    Write-Host ">> package: $archive"
}

function Require-Config {
    if (-not (Test-Path $ConfigFile)) {
        throw "config file not found: $ConfigFile. Copy config.example.yaml to eegdb.yaml or set EEGDB_CONFIG."
    }
}

function Invoke-Run([string[]]$Args) {
    $mode = if ($Args.Count -gt 0) { $Args[0] } else { "server" }
    $tail = if ($Args.Count -gt 1) { $Args[1..($Args.Count - 1)] } else { @() }
    if (-not (Test-Path $Binary)) {
        Invoke-Build
    }
    Require-Config

    switch ($mode) {
        "server" {
            Write-Host ">> configured servers config=$ConfigFile"
            & $Binary serve --config $ConfigFile @tail
        }
        { $_ -in @("both", "http", "tcp") } {
            throw "server protocols are selected by server.http_enabled and server.tcp_enabled in $ConfigFile"
        }
        "import" {
            $edfIndex = [Array]::IndexOf($tail, "--edf")
            if ($edfIndex -lt 0 -or $edfIndex + 1 -ge $tail.Count) {
                throw "usage: scripts/eegdb.ps1 run import --edf FILE.edf"
            }
            & $Binary import $tail[$edfIndex + 1] --config $ConfigFile
        }
        "query" {
            $studyIndex = [Array]::IndexOf($tail, "--study")
            $channelIndex = [Array]::IndexOf($tail, "--channel")
            if ($studyIndex -lt 0 -or $channelIndex -lt 0 -or $studyIndex + 1 -ge $tail.Count -or $channelIndex + 1 -ge $tail.Count) {
                throw "usage: scripts/eegdb.ps1 run query --study STUDY_ID --channel CHANNEL_LABEL"
            }
            & $Binary query --study $tail[$studyIndex + 1] --channel $tail[$channelIndex + 1] --config $ConfigFile
        }
        "check" {
            & $Binary check --config $ConfigFile @tail
        }
        { $_ -in @("backup", "restore", "token") } {
            & $Binary $mode @tail --config $ConfigFile
        }
        default {
            throw "unknown run mode: $mode (server|import|query|check|backup|restore|token)"
        }
    }
}

function Invoke-Test([string[]]$Args) {
    Require-Go
    $env:CGO_ENABLED = "1"
    Write-Host ">> generate test fixtures (tests/testdata/)"
    & go run ./tests/gentestfixtures
    if ($LASTEXITCODE -ne 0) {
        throw "test fixture generation failed"
    }
    Invoke-ProtocolTest
    Write-Host ">> go test ./..."
    & go test ./... -count=1 @Args
    if ($LASTEXITCODE -ne 0) {
        throw "Go tests failed"
    }
}

function Invoke-Clean {
    foreach ($path in @($BuildDir, $DistDir)) {
        if (Test-Path $path) {
            Remove-Item -Recurse -Force $path
        }
    }
    Write-Host ">> removed $BuildDir and $DistDir"
}

function Show-Usage {
    @"
EEGDB build / package / run script

Usage:
  scripts/eegdb.ps1 swagger
  scripts/eegdb.ps1 generate
  scripts/eegdb.ps1 verify-generated
  scripts/eegdb.ps1 sync-python-protocol
  scripts/eegdb.ps1 check-python-protocol
  scripts/eegdb.ps1 build
  scripts/eegdb.ps1 package
  scripts/eegdb.ps1 run server
  scripts/eegdb.ps1 run import --edf FILE.edf
  scripts/eegdb.ps1 run query --study ID --channel LABEL
  scripts/eegdb.ps1 run check
  scripts/eegdb.ps1 run backup DEST
  scripts/eegdb.ps1 run restore SOURCE
  scripts/eegdb.ps1 run user create ADMIN_NAME --password-stdin
  scripts/eegdb.ps1 test [go test args...]
  scripts/eegdb.ps1 test-protocol
  scripts/eegdb.ps1 clean

Repo: $Root
"@ | Write-Host
}

switch ($Command) {
    "swagger" { Invoke-Swagger }
    "generate" { Invoke-Generate }
    "verify-generated" { Invoke-VerifyGenerated }
    "sync-python-protocol" { Invoke-SyncPythonProtocol }
    "check-python-protocol" { Invoke-CheckPythonProtocol }
    "build" { Invoke-Build }
    { $_ -in @("package", "pack") } { Invoke-Package }
    "run" { Invoke-Run $Rest }
    "test" { Invoke-Test $Rest }
    "test-protocol" { Invoke-ProtocolTest }
    "clean" { Invoke-Clean }
    { $_ -in @("help", "-h", "--help") } { Show-Usage }
    default {
        Write-Error "unknown command: $Command"
        Show-Usage
        exit 1
    }
}
