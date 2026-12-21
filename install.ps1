param([string]$Version = 'latest', [string]$BinDir = '')
$ErrorActionPreference = 'Stop'
$package = '@hongmengchen/kube-token'
if ($Version.StartsWith('v')) { $Version = $Version.Substring(1) }
if (-not (Get-Command npm -ErrorAction SilentlyContinue)) { throw '请先安装 Node.js 和 npm: https://nodejs.org/' }
if (-not $BinDir -and $env:INSTALL_DIR) { $BinDir = $env:INSTALL_DIR }
$npmArgs = @('install', '--global', '--ignore-scripts', '--registry=https://registry.npmjs.org/')
if ($BinDir) {
    if ($IsWindows -or $env:OS -eq 'Windows_NT') { $prefix = $BinDir }
    elseif ((Split-Path -Leaf $BinDir) -eq 'bin') { $prefix = Split-Path -Parent $BinDir }
    else { throw '自定义命令目录必须以 /bin 结尾' }
    $npmArgs += @('--prefix', $prefix)
}
$npmArgs += "$package@$Version"
& npm @npmArgs
if ($LASTEXITCODE -ne 0) { throw 'npm 安装失败，请检查网络与 npm 配置。' }
Write-Host "已通过 npm 安装 kube-token；后续可运行 npm update -g $package。"
