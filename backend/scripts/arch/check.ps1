# One-click gate: static guards G1..G6 + G8 + guard self-tests + G7 isolated
# build/race-test per package. There is no baseline and no exemption flag.
#
#   pwsh -File scripts/arch/check.ps1                 # full gate
#   pwsh -File scripts/arch/check.ps1 -Scope capability/audit
#   pwsh -File scripts/arch/check.ps1 -SkipIsolated
param(
    [string]$Scope = "",
    [switch]$SkipIsolated
)

$ErrorActionPreference = "Stop"
$backend = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Push-Location $backend
try {
    Write-Host "== arch guards ==" -ForegroundColor Cyan
    $guardArgs = @("run", "./scripts/arch")
    if ($Scope) { $guardArgs += @("--scope", $Scope) }
    & go @guardArgs
    if ($LASTEXITCODE -ne 0) { throw "arch guards failed" }

    Write-Host "== guard self-tests ==" -ForegroundColor Cyan
    & go test -count=1 ./scripts/arch
    if ($LASTEXITCODE -ne 0) { throw "guard self-tests failed" }

    if (-not $SkipIsolated) {
        Write-Host "== isolated build + race tests (G7) ==" -ForegroundColor Cyan
        $isolatedArgs = @("run", "./scripts/arch", "--isolated")
        if ($Scope) { $isolatedArgs += @("--scope", $Scope) }
        & go @isolatedArgs
        if ($LASTEXITCODE -ne 0) { throw "isolated build failed" }
    }

    Write-Host "== OK ==" -ForegroundColor Green
}
finally {
    Pop-Location
}
