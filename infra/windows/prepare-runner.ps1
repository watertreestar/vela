param(
  [string]$RunnerDir = "C:\packaging-runner",
  [string]$ApiUrl = "http://127.0.0.1:8080",
  [Alias("MinioPublicUrl")]
  [string]$S3PublicUrl = "",
  [string]$WindowsPackagerCmd = "",
  [string]$RunnerTokenFile = "vela-runner-auth"
)

$ErrorActionPreference = "Stop"

$SourceRunnerDir = Resolve-Path "$PSScriptRoot\..\..\runner"
$RequiredFiles = @(
  "package-runner.ts",
  "repackage.ts",
  "archive-extract.ts",
  "windows-installer.ts",
  "package.json",
  "bun-env.d.ts",
  "tsconfig.json",
  "dagger\linux-package.ts",
  "fixtures\linux_package_packager.py"
)

New-Item -ItemType Directory -Force -Path $RunnerDir | Out-Null
foreach ($relPath in $RequiredFiles) {
  $srcPath = Join-Path $SourceRunnerDir $relPath
  if (-not (Test-Path -LiteralPath $srcPath -PathType Leaf)) {
    throw "Required runner runtime file not found: $srcPath"
  }
  $dstPath = Join-Path $RunnerDir $relPath
  $dstDir = Split-Path -Parent $dstPath
  New-Item -ItemType Directory -Force -Path $dstDir | Out-Null
  Copy-Item -Force -LiteralPath $srcPath -Destination $dstPath
}

foreach ($relPath in $RequiredFiles) {
  $dstPath = Join-Path $RunnerDir $relPath
  if (-not (Test-Path -LiteralPath $dstPath -PathType Leaf)) {
    throw "Prepared runner directory is missing required file: $relPath"
  }
}

@"
PACKAGING_API_URL=$ApiUrl
RUNNER_ID=windows-$env:COMPUTERNAME
TARGET=windows
S3_PUBLIC_URL=$S3PublicUrl
WINDOWS_PACKAGER_CMD=$WindowsPackagerCmd
PACKAGING_API_TOKEN_FILE=$RunnerTokenFile
# AUTH_RUNNER_TOKEN is deliberately never written to runner.env. Nomad writes it
# to NOMAD_SECRETS_DIR\\$RunnerTokenFile for dispatched allocations.
"@ | Set-Content -Encoding ASCII -Path "$RunnerDir\runner.env"

@"
`$envFile = "$RunnerDir\runner.env"
Get-Content `$envFile | ForEach-Object {
  if (`$_ -notmatch "^\s*#" -and `$_ -match "=") {
    `$name, `$value = `$_.Split("=", 2)
    [Environment]::SetEnvironmentVariable(`$name, `$value, "Process")
  }
}
bun "$RunnerDir\package-runner.ts"
"@ | Set-Content -Encoding ASCII -Path "$RunnerDir\run-once.ps1"

Write-Host "Windows runner prepared at $RunnerDir ($($RequiredFiles.Count) runtime files verified)"
Write-Host "Install Bun, Nomad, Inno Setup/NSIS, then run:"
Write-Host "  powershell -ExecutionPolicy Bypass -File $RunnerDir\run-once.ps1"
