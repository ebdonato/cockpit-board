package launcher

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// BrowserOpener opens a URL in the host's default browser without blocking.
type BrowserOpener func(url string) error

// OpenDefaultBrowser opens url in the OS default browser on Windows, macOS, and Linux.
// In headless Linux environments (no DISPLAY / WAYLAND_DISPLAY), it returns an informative error
// without crashing so the caller can continue serving cleanly.
func OpenDefaultBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		if strings.TrimSpace(os.Getenv("DISPLAY")) == "" && strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
			return fmt.Errorf("ambiente sem interface gráfica (DISPLAY/WAYLAND_DISPLAY ausente)")
		}
		return exec.Command("xdg-open", url).Start()
	}
}
