$ErrorActionPreference = "Stop"
Add-Type -AssemblyName System.Drawing

$desktopRoot = Split-Path -Parent $PSScriptRoot
$conceptsDir = Join-Path $desktopRoot "icon-concepts"
$buildDir = Join-Path $desktopRoot "build"
$buildWinDir = Join-Path $buildDir "windows"
$trayAssetDir = Join-Path $desktopRoot "internal\tray\assets"

New-Item -ItemType Directory -Force -Path $conceptsDir, $buildDir, $buildWinDir, $trayAssetDir | Out-Null

function New-RoundedRectPath([float]$x, [float]$y, [float]$w, [float]$h, [float]$r) {
    $path = New-Object System.Drawing.Drawing2D.GraphicsPath
    $d = $r * 2
    $path.AddArc($x, $y, $d, $d, 180, 90)
    $path.AddArc($x + $w - $d, $y, $d, $d, 270, 90)
    $path.AddArc($x + $w - $d, $y + $h - $d, $d, $d, 0, 90)
    $path.AddArc($x, $y + $h - $d, $d, $d, 90, 90)
    $path.CloseFigure()
    return $path
}

function Render-RefinedC([int]$size, [string]$trayState = "default") {
    # Render at 1024x1024 master vector coordinates, then high-quality downsample
    # $trayState: "default" | "off" (monochrome grey) | "on" (color + green dot) | "error" (color + yellow badge)
    $master = New-Object System.Drawing.Bitmap(1024, 1024, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $g = [System.Drawing.Graphics]::FromImage($master)
    $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
    $g.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
    $g.Clear([System.Drawing.Color]::Transparent)

    $isOff = ($trayState -eq "off")
    $bgColor = if ($isOff) { [System.Drawing.Color]::FromArgb(255, 43, 49, 59) } else { [System.Drawing.Color]::FromArgb(255, 30, 34, 43) }
    $borderColor = if ($isOff) { [System.Drawing.Color]::FromArgb(255, 75, 85, 99) } else { [System.Drawing.Color]::FromArgb(255, 56, 66, 84) }
    $upperColor = if ($isOff) { [System.Drawing.Color]::FromArgb(255, 148, 163, 184) } else { [System.Drawing.Color]::FromArgb(255, 34, 211, 238) }
    $lowerColor = if ($isOff) { [System.Drawing.Color]::FromArgb(255, 100, 116, 139) } else { [System.Drawing.Color]::FromArgb(255, 251, 146, 60) }
    $spineColor = if ($isOff) { [System.Drawing.Color]::FromArgb(255, 203, 213, 225) } else { [System.Drawing.Color]::FromArgb(255, 248, 250, 252) }

    $bgPath = New-RoundedRectPath 16 16 992 992 220
    $bgBrush = New-Object System.Drawing.SolidBrush($bgColor)
    $borderPen = New-Object System.Drawing.Pen($borderColor, 16)
    $g.FillPath($bgBrush, $bgPath)
    $g.DrawPath($borderPen, $bgPath)

    # Upper cyan branch (#22D3EE) or grey in off state
    $cyanBrush = New-Object System.Drawing.SolidBrush($upperColor)
    $g.FillRectangle($cyanBrush, 332, 244, 384, 104)
    $g.FillEllipse($cyanBrush, (716 - 88), (296 - 88), 176, 176)

    # Lower orange branch (#FB923C) or grey in off state
    $orangeBrush = New-Object System.Drawing.SolidBrush($lowerColor)
    $g.FillRectangle($orangeBrush, 332, 508, 316, 104)
    $g.FillEllipse($orangeBrush, (648 - 88), (560 - 88), 176, 176)

    # Left vertical spine (#F8FAFC) with rounded outer corners
    $spinePath = New-Object System.Drawing.Drawing2D.GraphicsPath
    $spinePath.AddArc(244, 244, 48, 48, 180, 90)
    $spinePath.AddLine(268, 244, 348, 244)
    $spinePath.AddLine(348, 244, 348, 796)
    $spinePath.AddArc(300, 772, 48, 48, 0, 90)
    $spinePath.AddArc(244, 772, 48, 48, 90, 90)
    $spinePath.CloseFigure()
    $whiteBrush = New-Object System.Drawing.SolidBrush($spineColor)
    $g.FillPath($whiteBrush, $spinePath)

    if ($trayState -eq "on") {
        # Bottom-right green active indicator dot with dark contrast halo
        $haloBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 17, 24, 39))
        $greenBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 34, 197, 94))
        $g.FillEllipse($haloBrush, (804 - 204), (804 - 204), 408, 408)
        $g.FillEllipse($greenBrush, (804 - 152), (804 - 152), 304, 304)
        $haloBrush.Dispose(); $greenBrush.Dispose()
    } elseif ($trayState -eq "error") {
        # Bottom-right yellow warning badge with dark exclamation mark
        $haloBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 17, 24, 39))
        $yellowBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 250, 204, 21))
        $g.FillEllipse($haloBrush, (796 - 212), (796 - 212), 424, 424)
        $g.FillEllipse($yellowBrush, (796 - 166), (796 - 166), 332, 332)
        $barPath = New-RoundedRectPath (796 - 26) (796 - 104) 52 124 22
        $g.FillPath($haloBrush, $barPath)
        $g.FillEllipse($haloBrush, (796 - 28), (796 + 50), 56, 56)
        $barPath.Dispose(); $haloBrush.Dispose(); $yellowBrush.Dispose()
    }

    $spinePath.Dispose(); $whiteBrush.Dispose(); $orangeBrush.Dispose(); $cyanBrush.Dispose()
    $borderPen.Dispose(); $bgBrush.Dispose(); $bgPath.Dispose(); $g.Dispose()

    if ($size -eq 1024) { return $master }
    $out = Resize-BitmapHighQuality $master $size $size
    $master.Dispose()
    return $out
}

function Render-RefinedA([int]$size) {
    $master = New-Object System.Drawing.Bitmap(1024, 1024, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $g = [System.Drawing.Graphics]::FromImage($master)
    $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
    $g.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
    $g.Clear([System.Drawing.Color]::Transparent)

    $bgPath = New-RoundedRectPath 16 16 992 992 220
    $bgBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 19, 23, 74))
    $borderPen = New-Object System.Drawing.Pen([System.Drawing.Color]::FromArgb(255, 46, 55, 132), 16)
    $g.FillPath($bgBrush, $bgPath)
    $g.DrawPath($borderPen, $bgPath)

    # Left Cobalt Branch (#3B82F6) clipped cleanly at centerline x=512
    $stateL = $g.Save()
    $g.SetClip((New-Object System.Drawing.Rectangle(0, 0, 512, 600)))
    $blueColor = [System.Drawing.Color]::FromArgb(255, 59, 130, 246)
    $bluePen = New-Object System.Drawing.Pen($blueColor, 96)
    $bluePen.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
    $bluePen.EndCap = [System.Drawing.Drawing2D.LineCap]::Round
    $g.DrawBezier($bluePen, 512, 564, 512, 480, 404, 396, 292, 304)
    $g.Restore($stateL)
    $blueBrush = New-Object System.Drawing.SolidBrush($blueColor)
    $g.FillEllipse($blueBrush, (292 - 90), (304 - 90), 180, 180)

    # Right Teal Branch (#14B8A6) clipped cleanly at centerline x=512
    $stateR = $g.Save()
    $g.SetClip((New-Object System.Drawing.Rectangle(512, 0, 512, 600)))
    $tealColor = [System.Drawing.Color]::FromArgb(255, 20, 184, 166)
    $tealPen = New-Object System.Drawing.Pen($tealColor, 96)
    $tealPen.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
    $tealPen.EndCap = [System.Drawing.Drawing2D.LineCap]::Round
    $g.DrawBezier($tealPen, 512, 564, 512, 480, 620, 396, 732, 304)
    $g.Restore($stateR)
    $tealBrush = New-Object System.Drawing.SolidBrush($tealColor)
    $g.FillEllipse($tealBrush, (732 - 90), (304 - 90), 180, 180)

    # Clean mitered White Trunk (#F8FAFC) with zero bone bulge
    $whiteColor = [System.Drawing.Color]::FromArgb(255, 248, 250, 252)
    $trunkPath = New-Object System.Drawing.Drawing2D.GraphicsPath
    $trunkPath.AddLine(464, 548, 512, 504)
    $trunkPath.AddLine(512, 504, 560, 548)
    $trunkPath.AddLine(560, 548, 560, 772)
    $trunkPath.AddArc(464, 724, 96, 96, 0, 180)
    $trunkPath.CloseFigure()
    $whiteBrush = New-Object System.Drawing.SolidBrush($whiteColor)
    $g.FillPath($whiteBrush, $trunkPath)
    $trunkPath.Dispose()
    $whitePen = New-Object System.Drawing.Pen($whiteColor, 1)

    $whiteBrush.Dispose(); $whitePen.Dispose(); $tealBrush.Dispose(); $tealPen.Dispose()
    $blueBrush.Dispose(); $bluePen.Dispose(); $borderPen.Dispose(); $bgBrush.Dispose(); $bgPath.Dispose(); $g.Dispose()

    if ($size -eq 1024) { return $master }
    $out = Resize-BitmapHighQuality $master $size $size
    $master.Dispose()
    return $out
}

function Resize-BitmapHighQuality([System.Drawing.Bitmap]$src, [int]$w, [int]$h) {
    $dst = New-Object System.Drawing.Bitmap($w, $h, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $g = [System.Drawing.Graphics]::FromImage($dst)
    $g.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
    $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::HighQuality
    $g.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
    $g.CompositingQuality = [System.Drawing.Drawing2D.CompositingQuality]::HighQuality
    $g.DrawImage($src, 0, 0, $w, $h)
    $g.Dispose()
    return $dst
}

function Write-MultiSizeIco([string]$icoPath, [int[]]$sizes, [string]$variant, [string]$trayState = "default") {
    $pngBlobs = New-Object System.Collections.Generic.List[byte[]]
    foreach ($sz in $sizes) {
        $bmp = if ($variant -eq "A") { Render-RefinedA $sz } else { Render-RefinedC $sz $trayState }
        $ms = New-Object System.IO.MemoryStream
        $bmp.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png)
        $pngBlobs.Add($ms.ToArray())
        $ms.Dispose()
        $bmp.Dispose()
    }

    $fs = [System.IO.File]::Create($icoPath)
    $bw = New-Object System.IO.BinaryWriter($fs)
    # ICONDIR header: Reserved=0 (2B), Type=1 (2B), Count (2B)
    $bw.Write([uint16]0)
    $bw.Write([uint16]1)
    $bw.Write([uint16]$sizes.Count)

    $offset = 6 + (16 * $sizes.Count)
    for ($i = 0; $i -lt $sizes.Count; $i++) {
        $sz = $sizes[$i]
        $blob = $pngBlobs[$i]
        $dimByte = if ($sz -ge 256) { [byte]0 } else { [byte]$sz }
        $bw.Write($dimByte)        # bWidth
        $bw.Write($dimByte)        # bHeight
        $bw.Write([byte]0)         # bColorCount
        $bw.Write([byte]0)         # bReserved
        $bw.Write([uint16]1)       # wPlanes
        $bw.Write([uint16]32)      # wBitCount
        $bw.Write([uint32]$blob.Length) # dwBytesInRes
        $bw.Write([uint32]$offset)      # dwImageOffset
        $offset += $blob.Length
    }
    for ($i = 0; $i -lt $sizes.Count; $i++) {
        $bw.Write($pngBlobs[$i])
    }
    $bw.Flush()
    $bw.Close()
    $fs.Close()
}

# 1. Export Refined C & Refined A PNGs + Multi-size ICOs
$c1024 = Render-RefinedC 1024
$c1024.Save((Join-Path $conceptsDir "refined-C-f-circuit.png"), [System.Drawing.Imaging.ImageFormat]::Png)
$c1024.Save((Join-Path $buildDir "appicon.png"), [System.Drawing.Imaging.ImageFormat]::Png)
$c1024.Dispose()

$a1024 = Render-RefinedA 1024
$a1024.Save((Join-Path $conceptsDir "refined-A-split-node.png"), [System.Drawing.Imaging.ImageFormat]::Png)
$a1024.Dispose()

$icoSizes = @(16, 24, 32, 48, 64, 128, 256)
Write-MultiSizeIco (Join-Path $buildWinDir "icon.ico") $icoSizes "C"
Write-MultiSizeIco (Join-Path $trayAssetDir "icon.ico") $icoSizes "C"
Write-MultiSizeIco (Join-Path $trayAssetDir "tray-off.ico") $icoSizes "C" "off"
Write-MultiSizeIco (Join-Path $trayAssetDir "tray-on.ico") $icoSizes "C" "on"
Write-MultiSizeIco (Join-Path $trayAssetDir "tray-error.ico") $icoSizes "C" "error"
Write-MultiSizeIco (Join-Path $conceptsDir "refined-C-f-circuit.ico") $icoSizes "C"
Write-MultiSizeIco (Join-Path $conceptsDir "refined-A-split-node.ico") $icoSizes "A"

# 2. Generate Side-by-Side Comparison Contact Sheet (Large + 64/48/32/16px on Light & Dark Taskbar strips)
$sheet = New-Object System.Drawing.Bitmap(1120, 620, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
$sg = [System.Drawing.Graphics]::FromImage($sheet)
$sg.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::HighQuality
$sg.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
$sg.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::ClearTypeGridFit
$sg.Clear([System.Drawing.Color]::FromArgb(255, 244, 246, 250))

$titleFont = New-Object System.Drawing.Font("Microsoft YaHei UI", 15, [System.Drawing.FontStyle]::Bold)
$subFont = New-Object System.Drawing.Font("Microsoft YaHei UI", 10, [System.Drawing.FontStyle]::Regular)
$lblFont = New-Object System.Drawing.Font("Segoe UI", 9.5, [System.Drawing.FontStyle]::Bold)
$inkBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 15, 23, 42))
$mutedBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 71, 85, 105))
$whiteText = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 226, 232, 240))
$cardBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::White)
$cardBorder = New-Object System.Drawing.Pen([System.Drawing.Color]::FromArgb(255, 215, 224, 236), 1)
$lightBarBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 238, 242, 246))
$darkBarBrush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 24, 24, 27))

function Draw-VariantPanel([int]$ox, [string]$heading, [string]$note, [string]$variant) {
    $sg.FillRectangle($cardBrush, $ox, 24, 516, 572)
    $sg.DrawRectangle($cardBorder, $ox, 24, 516, 572)
    $sg.DrawString($heading, $titleFont, $inkBrush, ($ox + 24), 42)
    $sg.DrawString($note, $subFont, $mutedBrush, ($ox + 24), 74)

    $big = if ($variant -eq "A") { Render-RefinedA 220 } else { Render-RefinedC 220 }
    $sg.DrawImage($big, ($ox + 148), 114, 220, 220)
    $big.Dispose()

    # Light Taskbar Preview Strip
    $sg.FillRectangle($lightBarBrush, ($ox + 24), 354, 468, 106)
    $sg.DrawString("浅色任务栏预览", $subFont, $mutedBrush, ($ox + 36), 364)

    # Dark Taskbar Preview Strip
    $sg.FillRectangle($darkBarBrush, ($ox + 24), 474, 468, 106)
    $sg.DrawString("深色任务栏预览", $subFont, $whiteText, ($ox + 36), 484)

    $pxList = @(64, 48, 32, 24, 16)
    $cx = $ox + 170
    foreach ($px in $pxList) {
        $iconBmp = if ($variant -eq "A") { Render-RefinedA $px } else { Render-RefinedC $px }
        $ly = 354 + [int]((84 - $px) / 2) + 4
        $dy = 474 + [int]((84 - $px) / 2) + 4
        $sg.DrawImage($iconBmp, $cx, $ly, $px, $px)
        $sg.DrawImage($iconBmp, $cx, $dy, $px, $px)
        $sg.DrawString("${px}", $lblFont, $mutedBrush, $cx, 440)
        $sg.DrawString("${px}", $lblFont, $whiteText, $cx, 560)
        $iconBmp.Dispose()
        $cx += ($px + 28)
    }
}

Draw-VariantPanel 32 "精修方案 C · F 线路（主方向，已应用）" "统一干支线宽与圆点直径 · 去噪点纯矢量 · 细描边兼容深色任务栏" "C"
Draw-VariantPanel 572 "精修方案 A · 对称分流节点（备选）" "消除原图分叉骨状不对称 · 提亮左支蓝度增强 16px 辨识度" "A"

$sheetPath = Join-Path $conceptsDir "refined-comparison-sheet.png"
$sheet.Save($sheetPath, [System.Drawing.Imaging.ImageFormat]::Png)

$sg.Dispose(); $sheet.Dispose()
Write-Output "Generated icons and comparison sheet at $sheetPath"
