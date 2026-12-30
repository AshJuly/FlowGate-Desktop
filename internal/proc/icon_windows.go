//go:build windows

package proc

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modShell32              = windows.NewLazySystemDLL("shell32.dll")
	procSHGetFileInfoW      = modShell32.NewProc("SHGetFileInfoW")

	modUser32Icon           = windows.NewLazySystemDLL("user32.dll")
	procPrivateExtractIcons = modUser32Icon.NewProc("PrivateExtractIconsW")
	procGetIconInfo         = modUser32Icon.NewProc("GetIconInfo")
	procDestroyIcon         = modUser32Icon.NewProc("DestroyIcon")
	procGetDC               = modUser32Icon.NewProc("GetDC")
	procReleaseDC           = modUser32Icon.NewProc("ReleaseDC")

	modGdi32                = windows.NewLazySystemDLL("gdi32.dll")
	procGetObjectW          = modGdi32.NewProc("GetObjectW")
	procGetDIBits           = modGdi32.NewProc("GetDIBits")
	procDeleteObject        = modGdi32.NewProc("DeleteObject")
)

const (
	shgfiIcon      = 0x000000100
	shgfiLargeIcon = 0x000000000
	dibRGBColors   = 0
	biRGB          = 0
)

type shFileInfoW struct {
	hIcon         windows.Handle
	iIcon         int32
	dwAttributes  uint32
	szDisplayName [260]uint16
	szTypeName    [80]uint16
}

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  windows.Handle
	hbmColor windows.Handle
}

type gdiBitmap struct {
	bmType       int32
	bmWidth      int32
	bmHeight     int32
	bmWidthBytes int32
	bmPlanes     uint16
	bmBitsPixel  uint16
	bmBits       uintptr
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

// IconCache caches extracted PNG data URLs by normalized exePath + mtime on disk and in memory.
type IconCache struct {
	mu       sync.RWMutex
	diskPath string
	entries  map[string]string
	dirty    bool
}

// NewIconCache loads or initializes an icon cache stored at <cacheDir>/exe-icons.json.
func NewIconCache(cacheDir string) *IconCache {
	ic := &IconCache{
		entries: make(map[string]string, 128),
	}
	if cacheDir != "" {
		_ = os.MkdirAll(cacheDir, 0o755)
		ic.diskPath = filepath.Join(cacheDir, "exe-icons.json")
		if raw, err := os.ReadFile(ic.diskPath); err == nil {
			_ = json.Unmarshal(raw, &ic.entries)
		}
	}
	return ic
}

// Flush writes any newly extracted icons to disk atomically.
func (ic *IconCache) Flush() {
	if ic == nil || ic.diskPath == "" {
		return
	}
	ic.mu.Lock()
	if !ic.dirty {
		ic.mu.Unlock()
		return
	}
	ic.dirty = false
	snap := make(map[string]string, len(ic.entries))
	for k, v := range ic.entries {
		if v != "" {
			snap[k] = v
		}
	}
	ic.mu.Unlock()

	if data, err := json.Marshal(snap); err == nil {
		tmp := ic.diskPath + ".tmp"
		if os.WriteFile(tmp, data, 0o600) == nil {
			_ = os.Rename(tmp, ic.diskPath)
		}
	}
}

// GetOrExtract returns a 32/48px PNG data URL for exePath, using cached results whenever (path, mtime) matches.
func (ic *IconCache) GetOrExtract(exePath string) string {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return ""
	}
	var mtime int64
	if st, err := os.Stat(exePath); err == nil {
		mtime = st.ModTime().Unix()
	}
	key := fmt.Sprintf("%s|%d", strings.ToLower(exePath), mtime)

	if ic != nil {
		ic.mu.RLock()
		val, ok := ic.entries[key]
		ic.mu.RUnlock()
		if ok {
			return val
		}
	}

	extracted := extractExeIconDataURL(exePath)
	if ic != nil {
		ic.mu.Lock()
		ic.entries[key] = extracted
		if extracted != "" {
			ic.dirty = true
		}
		ic.mu.Unlock()
	}
	return extracted
}

func extractExeIconDataURL(exePath string) string {
	// 1. For WindowsApps / MSIX packages, prefer AppxManifest Square44x44Logo PNG directly
	if strings.Contains(strings.ToLower(exePath), `\windowsapps\`) {
		if dataURL := extractFromAppxManifest(exePath); dataURL != "" {
			return dataURL
		}
	}

	// 2. Try PrivateExtractIconsW at 48x48 for sharp embedded Win32 PE icons
	if hIcon := extractViaPrivateIcons(exePath, 48); hIcon != 0 {
		defer procDestroyIcon.Call(uintptr(hIcon))
		if dataURL := hiconToPNGDataURL(hIcon); dataURL != "" {
			return dataURL
		}
	}

	// 3. Try AppxManifest if present in parent directories before falling back to generic shell icon
	if dataURL := extractFromAppxManifest(exePath); dataURL != "" {
		return dataURL
	}

	// 4. Fallback to SHGetFileInfoW
	if hIcon := extractViaSHGetFileInfo(exePath); hIcon != 0 {
		defer procDestroyIcon.Call(uintptr(hIcon))
		if dataURL := hiconToPNGDataURL(hIcon); dataURL != "" {
			return dataURL
		}
	}

	return ""
}

func extractViaPrivateIcons(exePath string, size int) windows.Handle {
	p16, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return 0
	}
	var hIcon windows.Handle
	var iconID uint32
	ret, _, _ := procPrivateExtractIcons.Call(
		uintptr(unsafe.Pointer(p16)),
		0,
		uintptr(size),
		uintptr(size),
		uintptr(unsafe.Pointer(&hIcon)),
		uintptr(unsafe.Pointer(&iconID)),
		1,
		0,
	)
	if ret == 0 || ret == 0xFFFFFFFF || hIcon == 0 {
		return 0
	}
	return hIcon
}

func extractViaSHGetFileInfo(exePath string) windows.Handle {
	p16, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return 0
	}
	var sfi shFileInfoW
	ret, _, _ := procSHGetFileInfoW.Call(
		uintptr(unsafe.Pointer(p16)),
		0,
		uintptr(unsafe.Pointer(&sfi)),
		unsafe.Sizeof(sfi),
		shgfiIcon|shgfiLargeIcon,
	)
	if ret == 0 || sfi.hIcon == 0 {
		return 0
	}
	return sfi.hIcon
}

func hiconToPNGDataURL(hIcon windows.Handle) string {
	var ii iconInfo
	ret, _, _ := procGetIconInfo.Call(uintptr(hIcon), uintptr(unsafe.Pointer(&ii)))
	if ret == 0 {
		return ""
	}
	if ii.hbmMask != 0 {
		defer procDeleteObject.Call(uintptr(ii.hbmMask))
	}
	if ii.hbmColor != 0 {
		defer procDeleteObject.Call(uintptr(ii.hbmColor))
	}
	if ii.hbmColor == 0 {
		return ""
	}

	var bm gdiBitmap
	ret, _, _ = procGetObjectW.Call(uintptr(ii.hbmColor), unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	if ret == 0 || bm.bmWidth <= 0 || bm.bmHeight <= 0 || bm.bmWidth > 512 || bm.bmHeight > 512 {
		return ""
	}
	w := int(bm.bmWidth)
	h := int(bm.bmHeight)

	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return ""
	}
	defer procReleaseDC.Call(0, hdc)

	bih := bitmapInfoHeader{
		biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		biWidth:       int32(w),
		biHeight:      -int32(h), // negative height requests top-down rows
		biPlanes:      1,
		biBitCount:    32,
		biCompression: biRGB,
	}

	pixels := make([]byte, w*h*4)
	scanLines, _, _ := procGetDIBits.Call(
		hdc,
		uintptr(ii.hbmColor),
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&bih)),
		dibRGBColors,
	)
	if scanLines == 0 {
		return ""
	}

	hasAlpha := false
	for i := 3; i < len(pixels); i += 4 {
		if pixels[i] != 0 {
			hasAlpha = true
			break
		}
	}

	var maskPixels []byte
	if !hasAlpha && ii.hbmMask != 0 {
		maskPixels = make([]byte, w*h*4)
		maskBih := bih
		r2, _, _ := procGetDIBits.Call(
			hdc,
			uintptr(ii.hbmMask),
			0,
			uintptr(h),
			uintptr(unsafe.Pointer(&maskPixels[0])),
			uintptr(unsafe.Pointer(&maskBih)),
			dibRGBColors,
		)
		if r2 == 0 {
			maskPixels = nil
		}
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	visibleCount := 0
	for i := 0; i < w*h; i++ {
		b := pixels[i*4+0]
		g := pixels[i*4+1]
		r := pixels[i*4+2]
		a := pixels[i*4+3]
		if !hasAlpha {
			if maskPixels != nil && maskPixels[i*4] != 0 {
				a = 0
			} else {
				a = 255
			}
		}
		if a > 0 {
			visibleCount++
		}
		img.Pix[i*4+0] = r
		img.Pix[i*4+1] = g
		img.Pix[i*4+2] = b
		img.Pix[i*4+3] = a
	}
	if visibleCount == 0 {
		return ""
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out.Bytes())
}

func extractFromAppxManifest(exePath string) string {
	dir := filepath.Dir(exePath)
	for hop := 0; hop < 3 && dir != "" && dir != filepath.Dir(dir); hop++ {
		manifestPath := filepath.Join(dir, "AppxManifest.xml")
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			dir = filepath.Dir(dir)
			continue
		}
		logoRel := parseManifestLogoPath(raw)
		if logoRel == "" {
			return ""
		}
		fullBase := filepath.Join(dir, filepath.FromSlash(logoRel))
		candidates := resolveAppxScaledCandidates(fullBase)
		for _, c := range candidates {
			if pngBytes, rerr := os.ReadFile(c); rerr == nil && len(pngBytes) > 64 && len(pngBytes) < 512*1024 {
				return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
			}
		}
		return ""
	}
	return ""
}

func parseManifestLogoPath(xmlBytes []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var fallbackLogo string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "VisualElements":
			for _, attr := range se.Attr {
				if attr.Name.Local == "Square44x44Logo" && attr.Value != "" {
					return attr.Value
				}
			}
		case "Logo":
			var inner string
			if dec.DecodeElement(&inner, &se) == nil && strings.TrimSpace(inner) != "" && fallbackLogo == "" {
				fallbackLogo = strings.TrimSpace(inner)
			}
		}
	}
	return fallbackLogo
}

func resolveAppxScaledCandidates(basePath string) []string {
	ext := filepath.Ext(basePath)
	stem := strings.TrimSuffix(basePath, ext)
	out := []string{
		basePath,
		stem + ".scale-200" + ext,
		stem + ".scale-150" + ext,
		stem + ".scale-125" + ext,
		stem + ".scale-100" + ext,
		stem + ".targetsize-48" + ext,
		stem + ".targetsize-48_altform-unplated" + ext,
		stem + ".targetsize-32" + ext,
	}
	if matches, err := filepath.Glob(stem + "*" + ext); err == nil {
		out = append(out, matches...)
	}
	return out
}
