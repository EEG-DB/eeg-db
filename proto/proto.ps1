param(
    [ValidateSet("lint", "generate")]
    [string]$Command = "lint"
)

$ErrorActionPreference = "Stop"
$Root = Resolve-Path (Join-Path $PSScriptRoot "..")
Set-Location $PSScriptRoot
$BufPackage = "github.com/bufbuild/buf/cmd/buf@v1.72.0"

switch ($Command) {
    "lint" {
        & go run $BufPackage lint
    }
    "generate" {
        & go run $BufPackage lint
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        & go run $BufPackage generate
    }
}

exit $LASTEXITCODE
