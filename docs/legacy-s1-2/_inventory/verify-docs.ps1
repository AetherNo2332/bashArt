# Verify coverage of S1-S2 legacy dissection docs (read-only).
# Usage: pwsh -File F:\bashart\docs\legacy-s1-2\_inventory\verify-docs.ps1
param([string]$Docs = 'F:\bashart\docs\legacy-s1-2')
$ErrorActionPreference = 'Stop'
$inv = Import-Csv (Join-Path $Docs '_inventory\source-files.tsv') -Delimiter "`t"
$problems = New-Object System.Collections.Generic.List[string]
$totalBytes = 0
foreach ($row in $inv) {
    $p = Join-Path $Docs ('L2\' + $row.domain + '\' + ($row.relpath -replace '/', '\') + '.md')
    if (-not (Test-Path -LiteralPath $p)) { $problems.Add("MISSING L2 $p"); continue }
    $len = (Get-Item -LiteralPath $p).Length
    $totalBytes += $len
    if ($len -lt 300) { $problems.Add("TOO SHORT ($len B) $p") }
    $text = Get-Content -Raw -LiteralPath $p -Encoding UTF8
    foreach ($k in @('角色', '业务', '连接', '反思', '落点', '证据')) {
        if ($text -notmatch $k) { $problems.Add("NO KEYWORD '$k' in $p") }
    }
}
$domains = $inv.domain | Sort-Object -Unique
foreach ($d in $domains) {
    $l1slug = if ($d -eq 'modelaccess') { 'logicalmodel' } else { $d }
    $l1 = Join-Path $Docs ("L1\$l1slug.md")
    if (-not (Test-Path -LiteralPath $l1)) { $problems.Add("MISSING L1 $l1"); continue }
    $len = (Get-Item -LiteralPath $l1).Length
    if ($len -lt 2000) { $problems.Add("L1 TOO SHORT ($len B) $l1") }
    $text = Get-Content -Raw -LiteralPath $l1 -Encoding UTF8
    foreach ($k in @('业务', '连接', '反思|病灶|反例', '绿地', '证据')) {
        if ($text -notmatch $k) { $problems.Add("L1 NO KEYWORD '$k' in $l1") }
    }
    $tsv = Join-Path $Docs ("_inventory\$d-files.tsv")
    if (-not (Test-Path -LiteralPath $tsv)) { $problems.Add("MISSING TSV $tsv"); continue }
    try { $rows = Import-Csv -LiteralPath $tsv -Delimiter "`t" } catch { $problems.Add("BAD TSV $tsv : $_"); continue }
    $expected = @($inv | Where-Object domain -eq $d | ForEach-Object relpath | Sort-Object)
    $got = @($rows | ForEach-Object relpath | Sort-Object)
    $missing = @($expected | Where-Object { $_ -notin $got })
    $extra = @($got | Where-Object { $_ -notin $expected })
    if ($missing.Count) { $problems.Add("TSV $d missing rows: $($missing -join ', ')") }
    if ($extra.Count) { $problems.Add("TSV $d extra rows: $($extra -join ', ')") }
}
Write-Output ("files in scope: {0}; L2 total bytes: {1}" -f $inv.Count, $totalBytes)
foreach ($d in $domains) {
    $n = @(Get-ChildItem -LiteralPath (Join-Path $Docs "L2\$d") -Recurse -Filter '*.md' -File -ErrorAction SilentlyContinue).Count
    Write-Output ("  {0}: {1} L2 docs (expected {2})" -f $d, $n, @($inv | Where-Object domain -eq $d).Count)
}
if ($problems.Count -eq 0) { Write-Output 'OK: all L1/L2/TSV coverage checks passed.'; exit 0 }
Write-Output ("PROBLEMS: {0}" -f $problems.Count)
$problems | Select-Object -First 80 | ForEach-Object { Write-Output "  $_" }
exit 1
