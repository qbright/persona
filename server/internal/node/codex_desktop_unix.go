//go:build !windows

package node

import (
	"context"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// The Codex App's bus on macOS: a socket in its Codex home unless explicitly overridden (codex_desktop.go).

func codexDesktopSocket(home string) string {
	if socket := os.Getenv("PERSONA_CODEX_DESKTOP_SOCKET"); socket != "" {
		if strings.HasPrefix(socket, "~") {
			if userHome, err := os.UserHomeDir(); err == nil {
				return userHome + socket[1:]
			}
		}
		return socket
	}
	return filepath.Join(home, "ipc", "ipc.sock")
}

// codexDesktopAvailable: the App runs on this machine for that Codex home (its bus socket is there).
func codexDesktopAvailable(home string) bool {
	if home == "" {
		return false
	}
	st, err := os.Stat(codexDesktopSocket(home))
	return err == nil && st.Mode()&os.ModeSocket != 0
}

var codexDesktopConnectWarn sync.Once

func dialCodexDesktopBus(ctx context.Context, home string) (net.Conn, error) {
	socket := codexDesktopSocket(home)
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		codexDesktopConnectWarn.Do(func() {
			log.Printf("WARN codex app: connect to socket %q: %v", socket, err)
		})
	}
	return conn, err
}

// openCodexThread asks the App to open a thread (it comes to the front, showing it). A variable for tests.
var openCodexThread = func(thread string) error {
	return exec.Command("open", "codex://threads/"+thread).Run()
}
