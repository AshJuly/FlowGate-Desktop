$ErrorActionPreference = "Stop"

$desktopRoot = Split-Path -Parent $PSScriptRoot
$verFile = Join-Path $desktopRoot "VERSION"
$appVer = (Get-Content $verFile -Raw).Trim()
if (-not $appVer) { $appVer = "0.3.0" }
$asmVer = "$appVer.0"

Write-Output "Building FlowGate Desktop v$appVer (Windows x64)..."

Set-Location $desktopRoot
$wailsExe = Join-Path $env:USERPROFILE "go\bin\wails.exe"
& $wailsExe build -ldflags "-X FlowGateDesktop/internal/version.Version=$appVer"
if ($LASTEXITCODE -ne 0) {
    throw "wails build failed with exit code $LASTEXITCODE"
}

$builtExe = Join-Path $desktopRoot "build\bin\FlowGate.exe"
$iconIco = Join-Path $desktopRoot "build\windows\icon.ico"
$distDir = Join-Path $desktopRoot "dist"

if (-not (Test-Path $builtExe)) {
    throw "FlowGate.exe not found at $builtExe"
}

New-Item -ItemType Directory -Force -Path $distDir | Out-Null

# 1. Update Portable directory IN-PLACE without ever deleting existing user data\ (config/subs)
#    and build a clean ZIP from a staging copy containing ONLY distributable files (never user data\).
$portableDir = Join-Path $distDir "FlowGate-Portable-win64"
New-Item -ItemType Directory -Force -Path $portableDir | Out-Null

$portableFlagText = "FlowGate Portable Mode v$appVer"
$readmeTxt = @"
FlowGate v$appVer 绿色便携版 (仅支持 Windows 10/11 x64)
======================================================

1. 双击运行 FlowGate.exe 即可启动，内置 Mihomo v1.19.36 核心，无需依赖其他代理客户端。
2. 首次启动进入「订阅与节点」页，导入订阅链接后打开右上角分流总开关即可。
3. 关闭主窗口时程序会最小化到系统托盘继续运行；如需退出请右键托盘图标选择「退出 FlowGate」（或在设置页点击「退出程序并恢复代理」）。
4. 本目录含 portable.flag，所有配置、订阅与运行缓存均保存在当前目录的 data 文件夹内。
"@

Copy-Item -Path $builtExe -Destination (Join-Path $portableDir "FlowGate.exe") -Force
Set-Content -Path (Join-Path $portableDir "portable.flag") -Value $portableFlagText -Encoding UTF8
Set-Content -Path (Join-Path $portableDir "使用说明.txt") -Value $readmeTxt -Encoding UTF8

$stageDir = Join-Path $env:TEMP ("FlowGate-Portable-Stage-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $stageDir | Out-Null
try {
    Copy-Item -Path $builtExe -Destination (Join-Path $stageDir "FlowGate.exe") -Force
    Set-Content -Path (Join-Path $stageDir "portable.flag") -Value $portableFlagText -Encoding UTF8
    Set-Content -Path (Join-Path $stageDir "使用说明.txt") -Value $readmeTxt -Encoding UTF8

    $portableZip = Join-Path $distDir "FlowGate-Portable-win64.zip"
    if (Test-Path $portableZip) { Remove-Item -Force $portableZip }
    Compress-Archive -Path "$stageDir\*" -DestinationPath $portableZip -CompressionLevel Optimal
} finally {
    Remove-Item -Recurse -Force $stageDir -ErrorAction SilentlyContinue
}

# 2. Compress FlowGate.exe payload and compile FlowGate-Setup-win64.exe with injected version and icon
$payloadGz = Join-Path $env:TEMP "FlowGatePayload-$appVer.exe.gz"
$inStream = [System.IO.File]::OpenRead($builtExe)
$outStream = [System.IO.File]::Create($payloadGz)
$gzip = New-Object System.IO.Compression.GZipStream($outStream, [System.IO.Compression.CompressionLevel]::Optimal)
$inStream.CopyTo($gzip)
$gzip.Close()
$outStream.Close()
$inStream.Close()

$csTemplate = Get-Content (Join-Path $PSScriptRoot "InstallerProgram.cs") -Raw -Encoding UTF8
$csFilled = $csTemplate.Replace("__FLOWGATE_VER__", $appVer).Replace("__FLOWGATE_ASM_VER__", $asmVer)
$tempCs = Join-Path $env:TEMP "FlowGateInstaller-$appVer.cs"
Set-Content -Path $tempCs -Value $csFilled -Encoding UTF8

$csc = "C:\Windows\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
$setupExe = Join-Path $distDir "FlowGate-Setup-win64.exe"
if (Test-Path $setupExe) { Remove-Item -Force $setupExe }

& $csc /nologo /target:winexe /optimize+ "/win32icon:$iconIco" /out:$setupExe `
    /r:System.dll /r:System.Drawing.dll /r:System.Windows.Forms.dll /r:Microsoft.CSharp.dll `
    "/resource:$payloadGz,FlowGate.exe.gz" `
    $tempCs

if ($LASTEXITCODE -ne 0) {
    throw "csc.exe installer build failed"
}

Remove-Item -Force $payloadGz, $tempCs -ErrorAction SilentlyContinue

Get-ChildItem $distDir | Select-Object Name, @{Name="Version";Expression={$appVer}}, @{Name="SizeMB";Expression={if ($_.PSIsContainer) {"<DIR>"} else {[math]::Round($_.Length / 1MB, 2)}}}
