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
    & go run $SwagPkg init -g cmd/eegdb/main.go -o docs --parseDependency --parseInternal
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

    Copy-Item -Force $Binary $pkgDir
    foreach ($file in @("README.md", "API.md", "config.example.yaml")) {
        if (Test-Path $file) {
            Copy-Item -Force $file $pkgDir
        }
    }

    $runPs1 = Join-Path $pkgDir "run-server.ps1"
    $exeName = Split-Path -Leaf $Binary
    @"
`$Dir = Split-Path -Parent `$MyInvocation.MyCommand.Path
`$Config = if (`$env:EEGDB_CONFIG) { `$env:EEGDB_CONFIG } else { Join-Path `$Dir "eegdb.yaml" }
if (-not (Test-Path `$Config)) {
    `$Config = Join-Path `$Dir "config.example.yaml"
}
& (Join-Path `$Dir "$exeName") -config `$Config -server -server-tcp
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
        { $_ -in @("server", "both") } {
            Write-Host ">> HTTP+TCP server config=$ConfigFile"
            & $Binary -config $ConfigFile -server -server-tcp @tail
        }
        "http" {
            Write-Host ">> HTTP server config=$ConfigFile"
            & $Binary -config $ConfigFile -server @tail
        }
        "tcp" {
            Write-Host ">> TCP server config=$ConfigFile"
            & $Binary -config $ConfigFile -server-tcp @tail
        }
        "import" {
            $edfIndex = [Array]::IndexOf($tail, "--edf")
            if ($edfIndex -lt 0 -or $edfIndex + 1 -ge $tail.Count) {
                throw "usage: scripts/eegdb.ps1 run import --edf FILE.edf"
            }
            & $Binary -config $ConfigFile -import-edf $tail[$edfIndex + 1]
        }
        "query" {
            $studyIndex = [Array]::IndexOf($tail, "--study")
            $channelIndex = [Array]::IndexOf($tail, "--channel")
            if ($studyIndex -lt 0 -or $channelIndex -lt 0 -or $studyIndex + 1 -ge $tail.Count -or $channelIndex + 1 -ge $tail.Count) {
                throw "usage: scripts/eegdb.ps1 run query --study STUDY_ID --channel CHANNEL_LABEL"
            }
            & $Binary -config $ConfigFile -query -study $tail[$studyIndex + 1] -channel $tail[$channelIndex + 1]
        }
        default {
            throw "unknown run mode: $mode (server|both|http|tcp|import|query)"
        }
    }
}

function Invoke-Test([string[]]$Args) {
    Require-Go
    $env:CGO_ENABLED = "1"
    Write-Host ">> generate test fixtures (testdata/)"
    & go run ./cmd/gentestfixtures
    Write-Host ">> go test ./..."
    & go test ./... -count=1 @Args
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
  scripts/eegdb.ps1 build
  scripts/eegdb.ps1 package
  scripts/eegdb.ps1 run server
  scripts/eegdb.ps1 run http
  scripts/eegdb.ps1 run tcp
  scripts/eegdb.ps1 run import --edf FILE.edf
  scripts/eegdb.ps1 run query --study ID --channel LABEL
  scripts/eegdb.ps1 test [go test args...]
  scripts/eegdb.ps1 clean

Repo: $Root
"@ | Write-Host
}

switch ($Command) {
    "swagger" { Invoke-Swagger }
    "build" { Invoke-Build }
    { $_ -in @("package", "pack") } { Invoke-Package }
    "run" { Invoke-Run $Rest }
    "test" { Invoke-Test $Rest }
    "clean" { Invoke-Clean }
    { $_ -in @("help", "-h", "--help") } { Show-Usage }
    default {
        Write-Error "unknown command: $Command"
        Show-Usage
        exit 1
    }
}
