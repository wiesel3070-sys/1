//go:build windows

package main

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows/registry"
)

//go:embed all:dist
var embeddedDist embed.FS

const (
	appTitle       = "GTA: Selpo — Kamen na Obi Edition"
	basePort       = 47831
	maxPortAttempts = 10
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	shell32                 = syscall.NewLazyDLL("shell32.dll")
	dwmapi                  = syscall.NewLazyDLL("dwmapi.dll")
	procSetProcessDPIAware  = user32.NewProc("SetProcessDPIAware")
	procGetWindowLongPtrW   = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW   = user32.NewProc("SetWindowLongPtrW")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
	procMessageBoxW         = user32.NewProc("MessageBoxW")
	procShellExecuteW       = shell32.NewProc("ShellExecuteW")
	procDwmSetWindowAttr    = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	gwlStyle            = ^uintptr(15) // -16 (GWL_STYLE)
	wsOverlappedWindow  = uintptr(0x00CF0000)
	hwndTop             = uintptr(0)
	swpNoOwnerZOrder    = uintptr(0x0200)
	swpFrameChanged     = uintptr(0x0020)
	monitorDefaultNear  = uintptr(2)
	dwmwaDarkMode       = uintptr(20)
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type fullscreenState struct {
	mu         sync.Mutex
	active     bool
	savedStyle uintptr
	savedRect  winRect
}

func (fsState *fullscreenState) toggle(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	fsState.mu.Lock()
	defer fsState.mu.Unlock()

	if !fsState.active {
		style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
		fsState.savedStyle = style
		procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&fsState.savedRect)))

		var mi monitorInfo
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultNear)
		ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if ok != 0 {
			procSetWindowLongPtrW.Call(hwnd, gwlStyle, style&^wsOverlappedWindow)
			w := uintptr(mi.RcMonitor.Right - mi.RcMonitor.Left)
			h := uintptr(mi.RcMonitor.Bottom - mi.RcMonitor.Top)
			procSetWindowPos.Call(
				hwnd, hwndTop,
				uintptr(mi.RcMonitor.Left), uintptr(mi.RcMonitor.Top),
				w, h,
				swpNoOwnerZOrder|swpFrameChanged,
			)
			fsState.active = true
		}
	} else {
		procSetWindowLongPtrW.Call(hwnd, gwlStyle, fsState.savedStyle)
		w := uintptr(fsState.savedRect.Right - fsState.savedRect.Left)
		h := uintptr(fsState.savedRect.Bottom - fsState.savedRect.Top)
		procSetWindowPos.Call(
			hwnd, hwndTop,
			uintptr(fsState.savedRect.Left), uintptr(fsState.savedRect.Top),
			w, h,
			swpNoOwnerZOrder|swpFrameChanged,
		)
		fsState.active = false
	}
}

func enableDarkTitleBar(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	var enabled int32 = 1
	procDwmSetWindowAttr.Call(hwnd, dwmwaDarkMode, uintptr(unsafe.Pointer(&enabled)), unsafe.Sizeof(enabled))
}

func detectMimeType(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".wasm":
		return "application/wasm"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	default:
		if mt := mime.TypeByExtension(ext); mt != "" {
			return mt
		}
		return "application/octet-stream"
	}
}

func startLocalServer() (string, func(), error) {
	distFS, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		return "", nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}

		cleanPath := path.Clean("/" + r.URL.Path)
		relPath := strings.TrimPrefix(cleanPath, "/")
		if relPath == "" {
			relPath = "index.html"
		}

		f, err := distFS.Open(relPath)
		if err != nil {
			// Fallback to index.html for SPA routes (ignore missing assets with extensions)
			if strings.Contains(path.Base(relPath), ".") {
				http.NotFound(w, r)
				return
			}
			relPath = "index.html"
			f, err = distFS.Open(relPath)
			if err != nil {
				http.NotFound(w, r)
				return
			}
		} else {
			if info, statErr := f.Stat(); statErr == nil && info.IsDir() {
				f.Close()
				relPath = "index.html"
				f, err = distFS.Open(relPath)
				if err != nil {
					http.NotFound(w, r)
					return
				}
			}
		}
		defer f.Close()

		data, readErr := io.ReadAll(f)
		if readErr != nil {
			http.Error(w, "Read Error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", detectMimeType(relPath))
		if strings.HasPrefix(relPath, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
	})

	var listener net.Listener
	for i := 0; i < maxPortAttempts; i++ {
		addr := "127.0.0.1:" + strconv.Itoa(basePort+i)
		l, lErr := net.Listen("tcp", addr)
		if lErr == nil {
			listener = l
			break
		}
	}
	if listener == nil {
		l, lErr := net.Listen("tcp", "127.0.0.1:0")
		if lErr != nil {
			return "", nil, lErr
		}
		listener = l
	}

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = srv.Serve(listener)
	}()

	url := "http://" + listener.Addr().String() + "/"
	return url, func() {
		_ = srv.Close()
	}, nil
}

func getAppDataDir(sub string) string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		if cfg, err := os.UserConfigDir(); err == nil {
			base = cfg
		} else {
			base = os.TempDir()
		}
	}
	dir := filepath.Join(base, "GTA-Selpo", sub)
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func findChromiumAppBrowser() string {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
	}

	regKeys := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\msedge.exe`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\msedge.exe`},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe`},
	}
	for _, rk := range regKeys {
		k, err := registry.OpenKey(rk.root, rk.path, registry.QUERY_VALUE)
		if err == nil {
			if val, _, valErr := k.GetStringValue(""); valErr == nil && val != "" {
				candidates = append([]string{strings.Trim(val, `"`)}, candidates...)
			}
			_ = k.Close()
		}
	}

	for _, p := range candidates {
		if p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func showMessageBox(title, body string, flags uintptr) {
	tPtr, _ := syscall.UTF16PtrFromString(title)
	bPtr, _ := syscall.UTF16PtrFromString(body)
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(bPtr)), uintptr(unsafe.Pointer(tPtr)), flags)
}

func openDefaultBrowser(url string) {
	verbPtr, _ := syscall.UTF16PtrFromString("open")
	urlPtr, _ := syscall.UTF16PtrFromString(url)
	procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verbPtr)), uintptr(unsafe.Pointer(urlPtr)), 0, 0, 1)
}

func runBrowserFallback(url string) {
	browserExe := findChromiumAppBrowser()
	if browserExe != "" {
		profileDir := getAppDataDir("BrowserProfile")
		cmd := exec.Command(
			browserExe,
			"--app="+url,
			"--user-data-dir="+profileDir,
			"--user-agent=Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36 GTA-SELP-Desktop",
			"--window-size=1366,820",
			"--no-first-run",
			"--no-default-browser-check",
			"--disable-features=msEdgeSidebarV2",
		)
		if err := cmd.Start(); err == nil {
			_ = cmd.Wait()
			return
		}
	}

	openDefaultBrowser(url)
	showMessageBox(
		appTitle,
		fmt.Sprintf("Игра GTA: Selpo запущена в браузере по адресу:\n%s\n\nНе закрывайте это окно, пока играете. Нажмите ОК после выхода из игры.", url),
		0x00000040, // MB_ICONINFORMATION
	)
}

func main() {
	procSetProcessDPIAware.Call()

	url, stopServer, err := startLocalServer()
	if err != nil {
		showMessageBox(appTitle, "Не удалось запустить локальный сервер игры:\n"+err.Error(), 0x00000010)
		os.Exit(1)
	}
	defer stopServer()

	dataPath := getAppDataDir("WebView2")
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		DataPath:  dataPath,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  appTitle,
			Width:  1366,
			Height: 820,
			IconId: 1,
			Center: true,
		},
	})

	if w == nil {
		runBrowserFallback(url)
		return
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	enableDarkTitleBar(hwnd)

	fsState := &fullscreenState{}
	_ = w.Bind("__gtaSelpoToggleFullscreen", func() {
		w.Dispatch(func() {
			fsState.toggle(hwnd)
		})
	})

	w.Init(`
(function() {
  try {
    if (!navigator.userAgent.includes('GTA-SELP-Desktop')) {
      var ua = navigator.userAgent + ' GTA-SELP-Desktop';
      Object.defineProperty(navigator, 'userAgent', {
        get: function() { return ua; },
        configurable: true
      });
    }
  } catch (e) {}
  window.addEventListener('keydown', function(e) {
    if (e.key === 'F11') {
      e.preventDefault();
      if (typeof window.__gtaSelpoToggleFullscreen === 'function') {
        window.__gtaSelpoToggleFullscreen();
      }
    }
  }, true);
})();
`)

	w.SetSize(1366, 820, webview2.HintNone)
	w.Navigate(url)
	w.Run()
}
