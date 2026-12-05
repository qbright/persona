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
	"time"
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

// codexDesktopBusAvailable requires a listener on the legacy desktop bus, not just the socket file an App update or
// exit can leave behind. A list pass probes once per home. Connecting and closing sends no bus request and changes
// no conversation.
func codexDesktopBusAvailable(home string) bool {
	if home == "" {
		return false
	}
	st, err := os.Stat(codexDesktopSocket(home))
	if err != nil || st.Mode()&os.ModeSocket == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	conn, err := dialCodexDesktopBus(ctx, home)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// codexDesktopAvailable reports whether Persona can deliver messages to a Codex App chat in home, either over the
// legacy follower bus or through the bundled macOS CLI's native thread queue (codex_desktop_native_queue.go).
func codexDesktopAvailable(home string) bool {
	if home == "" {
		return false
	}
	if codexDesktopQueueCLI(home) != "" {
		return true
	}
	return codexDesktopBusAvailable(home)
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
