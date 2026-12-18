$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$files = @('routes.json', 'stops.json')
if (Test-Path -LiteralPath (Join-Path $root 'almaty.walk.bin') -PathType Leaf) {
    $files += 'almaty.walk.bin'
}
foreach ($file in $files) {
    if (-not (Test-Path -LiteralPath (Join-Path $root $file) -PathType Leaf)) {
        throw "Missing source dataset file: $file"
    }
}
$wails = (Get-Command wails -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
$version = & $wails version
if ($LASTEXITCODE -ne 0 -or ($version -join ' ') -notmatch '\bv?2\.17\.3\b') {
    throw 'This project requires Wails CLI 2.17.3'
}
$buildArgs = @('build', '-platform', 'windows/amd64', '-webview2', 'error', '-trimpath')
$previousCgo = $env:CGO_ENABLED
$env:CGO_ENABLED = '0'
Push-Location -LiteralPath $root
try {
    & $wails @buildArgs
    if ($LASTEXITCODE -ne 0) {
        throw "Wails build failed with exit code $LASTEXITCODE"
    }
    $out = Join-Path $root 'build/bin'
    foreach ($file in $files) {
        Copy-Item -LiteralPath (Join-Path $root $file) -Destination (Join-Path $out $file)
    }
    Write-Output (Join-Path $out 'almaty-transit-scope.exe')
}
finally {
    $env:CGO_ENABLED = $previousCgo
    Pop-Location
}
