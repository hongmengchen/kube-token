param([Parameter(Mandatory)][string]$Bin)
$ErrorActionPreference = 'Stop'
$package = if ($Bin -eq 'hmck') { '@hongmengchen/harness-terminal' } else { '@hongmengchen/' + $Bin }
$global:npmInstallerTestArgs = @()
function npm { $global:npmInstallerTestArgs = @($args); $global:LASTEXITCODE = 0 }
$path = if ($IsWindows -or $env:OS -eq 'Windows_NT') { 'C:\test-prefix' } else { '/tmp/test-prefix/bin' }
& (Join-Path $PSScriptRoot '../install.ps1') -Version v1.2.3 -BinDir $path
if ('--global' -notin $global:npmInstallerTestArgs -or '--ignore-scripts' -notin $global:npmInstallerTestArgs -or "$package@1.2.3" -notin $global:npmInstallerTestArgs) { throw 'Unexpected npm installer arguments' }
if ('--prefix' -notin $global:npmInstallerTestArgs) { throw 'Missing npm prefix' }
Write-Output "npm installer arguments verified for $Bin"
