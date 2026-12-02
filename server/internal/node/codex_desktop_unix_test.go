//go:build !windows

package node

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCodexDesktopSocket(t *testing.T) {
	for _, tt := range []struct {
		name, override, want string
	}{
		{"default", "", filepath.Join("codex-home", "ipc", "ipc.sock")},
		{"override", "/tmp/x.sock", "/tmp/x.sock"},
		{"literal", "/tmp//codex/../x.sock ", "/tmp//codex/../x.sock "},
		{"tilde", "~/ipc//x.sock", "/user-home/ipc//x.sock"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", "/user-home")
			t.Setenv("PERSONA_CODEX_DESKTOP_SOCKET", tt.override)
			if got := codexDesktopSocket("codex-home"); got != tt.want {
				t.Fatalf("socket = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCodexDesktopSocketOverrideConnects(t *testing.T) {
	home, listener := listenFakeCodexBus(t)
	defer listener.Close()
	t.Setenv("PERSONA_CODEX_DESKTOP_SOCKET", codexDesktopSocket(home))
	otherHome := t.TempDir()
	if !codexDesktopAvailable(otherHome) {
		t.Fatal("configured socket is not available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := dialCodexDesktopBus(ctx, otherHome)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

// listenFakeCodexBus serves a fake App bus where the App on macOS does: a socket in the home's ipc directory.
func listenFakeCodexBus(t *testing.T) (home string, l net.Listener) {
	t.Helper()
	t.Setenv("PERSONA_CODEX_DESKTOP_SOCKET", "")
	// A short path: a unix socket path over ~104 bytes (macOS's t.TempDir()) cannot be bound.
	home, err := os.MkdirTemp("/tmp", "cxbus")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	os.MkdirAll(filepath.Join(home, "ipc"), 0o700)
	l, err = net.Listen("unix", codexDesktopSocket(home))
	if err != nil {
		t.Fatal(err)
	}
	return home, l
}

// noFakeCodexBus: no bus is served where the test looks (each test home has its own socket path).
func noFakeCodexBus(t *testing.T) {
	t.Helper()
	t.Setenv("PERSONA_CODEX_DESKTOP_SOCKET", "")
}
