# Installs Clearlook's command line, `platform`, on Windows. No server, no administrator rights.
#
#   irm https://github.com/clearlookhq/clearlook/releases/latest/download/install-cli.ps1 | iex
#
# Settings (environment): CLEARLOOK_VERSION (default: latest), CLEARLOOK_BIN
# (default: %LOCALAPPDATA%\Clearlook\bin), CLEARLOOK_FROM (a folder with the release files, for testing).
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
  $repo = 'clearlookhq/clearlook'
  $version = $env:CLEARLOOK_VERSION
  if (-not $version) { $version = (Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest").tag_name }
  $version = $version -replace '^v', ''
  $bin = $env:CLEARLOOK_BIN
  if (-not $bin) { $bin = Join-Path $env:LOCALAPPDATA 'Clearlook\bin' }
  $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') { 'arm64' } else { 'amd64' }
  $name = "clearlook-cli_${version}_windows_$arch.zip"
  $tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid())
  New-Item -ItemType Directory $tmp | Out-Null
  try {
    foreach ($f in $name, 'SHA256SUMS') {
      $to = Join-Path $tmp $f
      if ($env:CLEARLOOK_FROM) { Copy-Item (Join-Path $env:CLEARLOOK_FROM $f) $to }
      else { Invoke-WebRequest -UseBasicParsing "https://github.com/$repo/releases/download/v$version/$f" -OutFile $to }
    }
    $line = Get-Content (Join-Path $tmp 'SHA256SUMS') | Where-Object { $_.EndsWith(" $name") }
    if (-not $line) { throw "SHA256SUMS does not list $name." }
    if ((Get-FileHash (Join-Path $tmp $name) -Algorithm SHA256).Hash -ne ($line -split '\s+')[0]) { throw 'The download does not match its checksum.' }
    Expand-Archive (Join-Path $tmp $name) (Join-Path $tmp 'x')
    New-Item -ItemType Directory -Force $bin | Out-Null
    Copy-Item -Force (Join-Path $tmp 'x\platform.exe') (Join-Path $bin 'platform.exe')
  } finally { Remove-Item -Recurse -Force $tmp }
  & (Join-Path $bin 'platform.exe') version | Out-Null
  if ($LASTEXITCODE -ne 0) { throw "platform.exe does not start on this computer." }
  Write-Host "Installed platform $version in $bin"
  $path = [Environment]::GetEnvironmentVariable('Path', 'User')
  if (($path -split ';') -notcontains $bin) {
    [Environment]::SetEnvironmentVariable('Path', "$bin;$path", 'User')
    $env:Path = "$bin;$env:Path"
    Write-Host 'Added it to your Path. Terminals already open need reopening.'
  }
  Write-Host 'Next: platform login'
}
