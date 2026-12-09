//go:build darwin

package node

import (
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func init() {
	if os.Getenv("PERSONA_TEST_PROCESS_FIXTURE") == "1" {
		select {}
	}
}

// startNamed starts this test binary under argv0 with env and the extra arguments, and stops it when the test ends.
// init blocks the child before the test runner parses flags, leaving the requested argv and environment untouched.
// TestNormalizeCodexShellPSCommand separately covers macOS splitting a shell preamble into `read x`.
func startNamed(t *testing.T, argv0 string, extra []string, env []string) int {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := &exec.Cmd{
		Path: exe,
		Args: append([]string{argv0}, extra...),
		Env:  append(append([]string{}, env...), "PERSONA_TEST_PROCESS_FIXTURE=1"),
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := cmd.Process.Pid
	waitFor(t, "the named process's arguments", func() bool {
		args, err := updateProcessArgv(pid)
		return err == nil && len(args) > 0
	})
	return pid
}

// On this Mac: the in-process walk finds a claude and a codex the test starts, with their arguments; their environments
// are read only for them, without the kernel's own strings; the scans give exactly what the ps -E scans give for them
// (an option follows --mcp-config, as in Persona's command: from a ps line the value runs up to the next option, so a
// last one would take the environment with it, psMCPConfigs); an exited process's environment is "not there".
func TestDarwinProcessWalkMatchesPs(t *testing.T) {
	// Earlier tests in this package may have populated the ten-second shared walk before these processes existed.
	procSnapshot.Lock()
	procSnapshot.argv, procSnapshot.complete = nil, false
	procSnapshot.Unlock()

	claude := startNamed(t, "/no/such/dir/claude", []string{"--mcp-config", "/tmp/energy-probe-mcp.json", "--resume"},
		[]string{"CLAUDE_CONFIG_DIR=/tmp/energy-probe/claude", "ANTHROPIC_BASE_URL=http://127.0.0.1:9", "ANTHROPIC_MODEL=probe"})
	codex := startNamed(t, "/no/such/dir/codex", []string{"app-server", "--listen", "unix:///tmp/energy-probe.sock"},
		[]string{"CODEX_HOME=/tmp/energy-probe/codex", herdrPaneEnv + "=w9:p9"})

	procs, complete := readProcArgvChecked("", uint32(os.Getuid()))
	if procs == nil {
		t.Fatal("the process table could not be listed")
	}
	if got := strings.Join(procs[claude], " "); got != "/no/such/dir/claude --mcp-config /tmp/energy-probe-mcp.json --resume" {
		t.Fatalf("claude's arguments = %q", got)
	}
	if _, ok := procs[os.Getpid()]; !ok {
		t.Fatal("the walk left out this process")
	}
	t.Logf("walk: %d processes, complete=%v", len(procs), complete)

	env, err := readProcEnviron(claude)
	wantEnv := []string{
		"CLAUDE_CONFIG_DIR=/tmp/energy-probe/claude",
		"ANTHROPIC_BASE_URL=http://127.0.0.1:9",
		"ANTHROPIC_MODEL=probe",
	}
	if err != nil {
		t.Fatalf("claude's environment = %q, %v", env, err)
	}
	for _, want := range wantEnv {
		if !slices.Contains(strings.Split(env, "\x00"), want) {
			t.Fatalf("claude's environment = %q, missing %q", env, want)
		}
	}

	scanned, _ := scanClaudeProcessesCheckedMode(true)
	fromPS, _ := scanClaudeProcessesPS()
	want := procEnv{ConfigDir: "/tmp/energy-probe/claude", BaseURL: "http://127.0.0.1:9", Model: "probe", Cmd: true,
		MCPConfig: "/tmp/energy-probe-mcp.json"}
	if scanned[claude] != want || fromPS[claude] != want {
		t.Fatalf("claude: walk %+v, ps %+v, want %+v", scanned[claude], fromPS[claude], want)
	}
	if _, listed := scanned[codex]; listed {
		t.Fatal("the Claude scan listed the codex")
	}

	find := func(ps []codexProcess) (codexProcess, bool) {
		for _, p := range ps {
			if p.pid == codex {
				return p, true
			}
		}
		return codexProcess{}, false
	}
	walked, _ := scanCodexProcessesChecked()
	viaPS, _ := scanCodexProcessesPS()
	w, ok1 := find(walked)
	p, ok2 := find(viaPS)
	if !ok1 || !ok2 || w != p || w.home != "/tmp/energy-probe/codex" || w.pane != "w9:p9" ||
		w.endpoint != "unix:///tmp/energy-probe.sock" {
		raw, _ := exec.Command("ps", "-E", "-ww", "-o", "pid=,command=", "-p", strconv.Itoa(codex)).Output()
		t.Logf("ps row for codex pid %d: %.300s", codex, raw)
		t.Fatalf("codex: walk %+v (%v), ps %+v (%v)", w, ok1, p, ok2)
	}

	done := exec.Command("/usr/bin/true")
	if err := done.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := readProcEnviron(done.Process.Pid); !os.IsNotExist(err) {
		t.Fatalf("an exited process's environment: %v", err)
	}
}
