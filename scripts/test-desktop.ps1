$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$out = Join-Path $root 'build/bin'
$exe = Join-Path $out 'almaty-transit-scope-smoke.exe'
foreach ($file in @('routes.json', 'stops.json')) {
    if (-not (Test-Path -LiteralPath (Join-Path $root $file) -PathType Leaf)) {
        throw "Missing source dataset file: $file"
    }
}
$wails = (Get-Command wails -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
$logDir = Join-Path ([IO.Path]::GetTempPath()) ('almaty-native-smoke-' + [guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $logDir
$stdout = Join-Path $logDir 'stdout.log'
$stderr = Join-Path $logDir 'stderr.log'

function Build-Frontend([string]$command) {
    Push-Location -LiteralPath (Join-Path $root 'frontend')
    try {
        npm.cmd run $command
        if ($LASTEXITCODE -ne 0) { throw "Frontend command failed: $command" }
    }
    finally {
        Pop-Location
    }
}

Push-Location -LiteralPath $root
try {
    & $wails generate module
    if ($LASTEXITCODE -ne 0) { throw 'Binding generation failed' }
    try {
        Build-Frontend 'build:smoke'
        & $wails build -s -skipbindings -debug -windowsconsole -platform windows/amd64 -webview2 error -o 'almaty-transit-scope-smoke.exe'
        if ($LASTEXITCODE -ne 0) { throw 'Desktop smoke build failed' }
    }
    finally {
        Build-Frontend 'build'
    }
    foreach ($file in @('routes.json', 'stops.json')) {
        Copy-Item -LiteralPath (Join-Path $root $file) -Destination (Join-Path $out $file)
    }
    $start = New-Object System.Diagnostics.ProcessStartInfo
    $start.FileName = $exe
    $start.WorkingDirectory = $logDir
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.WindowStyle = [System.Diagnostics.ProcessWindowStyle]::Hidden
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.EnvironmentVariables['ALMATY_DATA_DIR'] = ''
    $start.EnvironmentVariables['WEBVIEW2_USER_DATA_FOLDER'] = Join-Path $logDir 'profile'
    $app = [System.Diagnostics.Process]::Start($start)
    try {
        $output = $app.StandardOutput.ReadToEndAsync()
        $errors = $app.StandardError.ReadToEndAsync()
        $finished = $app.WaitForExit(35000)
        if (-not $finished) {
            $app.Kill()
            $app.WaitForExit()
        }
        [IO.File]::WriteAllText($stdout, $output.GetAwaiter().GetResult())
        [IO.File]::WriteAllText($stderr, $errors.GetAwaiter().GetResult())
        $log = (Get-Content -Raw -LiteralPath $stdout,$stderr) -join [Environment]::NewLine
        Write-Output $log.TrimEnd()
        if (-not $finished -or $app.ExitCode -ne 0 -or $log -notmatch 'DESKTOP_SMOKE_PASS' -or $log -match 'DESKTOP_SMOKE_FAIL') {
            throw "Desktop smoke failed (finished=$finished, exit=$($app.ExitCode)). Logs are in $logDir"
        }
    }
    finally {
        $app.Dispose()
    }
}
finally {
    Pop-Location
}
