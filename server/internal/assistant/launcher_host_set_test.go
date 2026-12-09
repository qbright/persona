//go:build !assistant_shard || assistant_launcher

package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/nwverse/persona/server/internal/assistant/models"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/db"
	"github.com/nwverse/persona/server/internal/proto"
)

// A computer with several engines enabled (an engine set, docs/integrations/engines.md "Host sets", #19313): New Agent
// asks for the launchers of the host a start opens in (?host=), and a start is fitted to that host, whichever of the
// set is the default.

// hostSetHub: sbox enables Orca and Paseo, def its default. Its login shell has codex, krcc and traex; Paseo's providers
// are claude-sub, codex-cpa and krcc.
func hostSetHub(t *testing.T, def string) (*Service, *fakeHub) {
	t.Helper()
	f := newFakeHub().withMachine()
	f.sessions["sbox"] = nil
	f.devices = []Device{
		{ID: "server", Name: "server", Home: "/home/me", Online: true, Reachable: true},
		{ID: "sbox", Name: "sbox", Home: "/home/me", Online: true, Reachable: true, ClaudeVersion: "2.1.0", Engine: def},
	}
	f.zshrc = map[string][]proto.Launcher{"sbox": {{Name: "codex", Agent: "codex", Source: "zshrc"}, {Name: "krcc", Source: "zshrc"}, {Name: "traex", Agent: "traex", Source: "zshrc"}}}
	f.hostLaunchers = map[string][]proto.Launcher{"sbox": {
		{Name: "claude-sub", Source: "paseo"}, {Name: "codex-cpa", Source: "paseo", Agent: "codex", PromptOptional: true}, {Name: "krcc", Source: "paseo"},
	}}
	s := newServiceOn(t, f, &profileTaskStore{memStore: &memStore{}, plans: map[string]db.TaskPlanRow{}})
	return s, f
}

// listOn is New Agent's list on sbox for query, and the host the manager asked sbox's node for ("" for none).
func listOn(t *testing.T, s *Service, f *fakeHub, query string) (names []string, asked string) {
	t.Helper()
	f.mu.Lock()
	f.launcherListParams = nil
	f.mu.Unlock()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/machines/sbox/launchers"+query, nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req.WithContext(context.Background()))
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", query, w.Code, w.Body)
	}
	var body struct {
		Launchers []struct {
			Name string `json:"name"`
		} `json:"launchers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, l := range body.Launchers {
		names = append(names, l.Name)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.launcherListParams {
		if h, _ := p["host"].(string); h != "" {
			asked = h
		}
	}
	return names, asked
}

// ownList: the computer's own launchers (the shell's and plain claude), which a start in a terminal host can run; none
// of Paseo's own providers.
func ownList(names []string) bool {
	return slices.Contains(names, "codex") && slices.Contains(names, "traex") && slices.Contains(names, "claude") &&
		!slices.Contains(names, "claude-sub") && !slices.Contains(names, "codex-cpa")
}

func TestNewAgentListFollowsTheStartsHost(t *testing.T) {
	paseo := []string{"claude-sub", "codex-cpa", "krcc"}
	t.Run("orca default", func(t *testing.T) {
		s, f := hostSetHub(t, proto.EngineOrca)
		// No host, or a terminal host of the set (the default one too): the computer's own list, asked with no host, so
		// the default's answer and Open in Orca share one read.
		for _, query := range []string{"", "?host=orca", "?host=herdr", "?purpose=agent.new&host=orca"} {
			names, asked := listOn(t, s, f, query)
			if !ownList(names) || asked != "" {
				t.Fatalf("%q lists %v (asked the node for host %q)", query, names, asked)
			}
		}
		// Open in Paseo: Paseo's providers alone, in its order, asked for that host.
		if names, asked := listOn(t, s, f, "?host=paseo"); !slices.Equal(names, paseo) || asked != proto.EnginePaseo {
			t.Fatalf("?host=paseo lists %v (asked %q)", names, asked)
		}
	})
	t.Run("paseo default", func(t *testing.T) {
		s, f := hostSetHub(t, proto.EnginePaseo)
		if names, asked := listOn(t, s, f, ""); !slices.Equal(names, paseo) || asked != proto.EnginePaseo {
			t.Fatalf("the default lists %v (asked %q)", names, asked)
		}
		// Open in Orca (or herdr) on a computer whose default is Paseo: the terminal's list, not Paseo's.
		for _, query := range []string{"?host=orca", "?host=herdr"} {
			names, asked := listOn(t, s, f, query)
			if !ownList(names) || asked != "" {
				t.Fatalf("%q lists %v (asked the node for host %q)", query, names, asked)
			}
		}
	})
}

func TestNewAgentStartFitsTheStartsHost(t *testing.T) {
	start := func(t *testing.T, s *Service, params map[string]any) (map[string]any, error) {
		t.Helper()
		params["cwd"] = "/home/me/code"
		return s.AgentStartParams(context.Background(), AgentStartParams{MachineID: "sbox", Params: params, Lang: "en"})
	}
	t.Run("orca default", func(t *testing.T) {
		s, _ := hostSetHub(t, proto.EngineOrca)
		// In the terminal the shell's codex runs as picked.
		for _, host := range []string{"", proto.EngineOrca} {
			if p, err := start(t, s, map[string]any{"launcher": "codex", "host": host}); err != nil || p["launcher"] != "codex" {
				t.Fatalf("host %q: %v %v", host, p, err)
			}
		}
		// Open in Paseo: Paseo has no codex, so its provider of the same kind runs; one with none of its kind is refused.
		if p, err := start(t, s, map[string]any{"launcher": "codex", "host": proto.EnginePaseo}); err != nil || p["launcher"] != "codex-cpa" {
			t.Fatalf("codex in Paseo: %v %v", p, err)
		}
		if p, err := start(t, s, map[string]any{"launcher": "traex", "host": proto.EnginePaseo}); err == nil {
			t.Fatalf("traex in Paseo was not refused: %v", p)
		}
	})
	t.Run("paseo default", func(t *testing.T) {
		s, _ := hostSetHub(t, proto.EnginePaseo)
		if p, err := start(t, s, map[string]any{"launcher": "traex"}); err == nil {
			t.Fatalf("traex in the default Paseo was not refused: %v", p)
		}
		// Open in Orca or herdr: the terminal runs the shell's launchers, whatever the default.
		for _, host := range []string{proto.EngineOrca, proto.EngineHerdr} {
			if p, err := start(t, s, map[string]any{"launcher": "traex", "host": host}); err != nil || p["launcher"] != "traex" {
				t.Fatalf("traex in %s: %v %v", host, p, err)
			}
			if p, err := start(t, s, map[string]any{"launcher": "codex", "host": host}); err != nil || p["launcher"] != "codex" {
				t.Fatalf("codex in %s: %v %v", host, p, err)
			}
		}
	})
}

// Paseo names its native Codex provider "codex", just like the shell CLI. A shell sign-in failure
// must still hide the shell provider in a terminal, but it must not hide Paseo's ready provider or
// block either New Agent's start-parameter path or the agent_start/task-plan path.
func TestPaseoNativeCodexIgnoresShellSignInHealth(t *testing.T) {
	ctx := context.Background()
	s, f := hostSetHub(t, proto.EngineOrca)
	f.sessions["server"] = nil
	f.hostLaunchers["sbox"] = []proto.Launcher{{
		Name: "codex", Agent: "codex", Source: proto.EnginePaseo, PromptOptional: true,
	}}
	// A real start would have moved to this healthy-looking destination before the fix.
	f.zshrc["server"] = []proto.Launcher{{Name: "codex", Agent: "codex", Source: "zshrc"}}
	s.models().RecordHealth(ctx, "server", "codex", models.HealthResult{Agent: "codex", Ok: true, Source: models.HealthSourceCheck})
	s.models().RecordHealth(ctx, "sbox", "codex", models.HealthResult{
		Agent: "codex", NotLoggedIn: true, Err: "not logged in", Source: models.HealthSourceCheck,
	})

	params, err := s.AgentStartParams(ctx, AgentStartParams{MachineID: "sbox", Lang: "en", Params: map[string]any{
		"cwd": "/home/me/code", "launcher": "codex", "host": proto.EnginePaseo,
	}})
	if err != nil || params["launcher"] != "codex" || params["host"] != proto.EnginePaseo {
		t.Fatalf("Paseo Codex start params = %+v, %v", params, err)
	}

	var machine Device
	for _, d := range f.devices {
		if d.ID == "sbox" {
			machine = d
			break
		}
	}
	taskParams := map[string]any{"cwd": "/home/me/code"}
	if _, err := s.fitTaskLauncher(ctx, &PlanTask{Host: proto.EnginePaseo}, machine, models.StartPick{Launcher: "codex"}, taskParams); err != nil || taskParams["launcher"] != "codex" {
		t.Fatalf("Paseo Codex task start = %+v, %v", taskParams, err)
	}

	resolved := assistantwire.ResolvedLaunchWire{
		Machine: "sbox", Runtime: "codex", Channel: proto.NativeChannel("codex"), Host: proto.EnginePaseo, LegacyLauncher: "codex",
	}
	task := PlanTask{Machine: "sbox", Cwd: "/home/me/code", Launcher: "codex", Host: proto.EnginePaseo,
		MachinePolicy: machineFlexible, Resolved: &resolved}
	if s.healthyPlace(ctx, &task) || task.Machine != "sbox" || task.Reroute != nil {
		t.Fatalf("Paseo-native Codex task was rerouted from its selected host: %+v", task)
	}

	if _, err := s.runTool(ctx, "server", "conv1", "agent_start", json.RawMessage(`{
		"machine":"sbox","cwd":"/home/me/code","launcher":"codex","host":"paseo",
		"prompt":"Reply with exactly PASEO_CODEX_OK."
	}`)); err != nil {
		t.Fatalf("agent_start through Paseo native Codex: %v", err)
	}
	f.mu.Lock()
	var starts []DeviceCall
	for _, call := range f.calls {
		if call.Method == DeviceSessionStart {
			starts = append(starts, call)
		}
	}
	f.mu.Unlock()
	if len(starts) != 1 || starts[0].Device != "sbox" {
		t.Fatalf("session.start destinations = %+v, want only sbox", starts)
	}

	if _, err := s.AgentStartParams(ctx, AgentStartParams{MachineID: "sbox", Lang: "en", Params: map[string]any{
		"cwd": "/home/me/code", "launcher": "codex", "host": proto.EngineOrca,
	}}); err == nil {
		t.Fatal("the unauthenticated shell Codex was allowed in a terminal")
	}
}

func TestNativeRuntimeHostCodexIsExact(t *testing.T) {
	base := assistantwire.ResolvedLaunchWire{
		Runtime: "codex", Channel: proto.NativeChannel("codex"), Host: proto.EnginePaseo, LegacyLauncher: "codex",
	}
	for _, tc := range []struct {
		name     string
		resolved assistantwire.ResolvedLaunchWire
		launcher string
		agent    string
		want     bool
	}{
		{name: "Paseo native Codex", resolved: base, launcher: "codex", agent: "codex", want: true},
		{name: "Paseo Grok", resolved: assistantwire.ResolvedLaunchWire{Runtime: "grok", Channel: proto.NativeChannel("grok"), Host: proto.EnginePaseo, LegacyLauncher: "grok"}, launcher: "grok", agent: "grok"},
		{name: "name and agent mismatch", resolved: base, launcher: "codex", agent: "grok"},
		{name: "custom endpoint", resolved: assistantwire.ResolvedLaunchWire{Runtime: "codex", Channel: "gateway", Host: proto.EnginePaseo, LegacyLauncher: "codex"}, launcher: "codex", agent: "codex"},
		{name: "terminal host", resolved: assistantwire.ResolvedLaunchWire{Runtime: "codex", Channel: proto.NativeChannel("codex"), Host: proto.EngineOrca, LegacyLauncher: "codex"}, launcher: "codex", agent: "codex"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := models.NativeRuntimeHostCodex(tc.resolved, tc.launcher, tc.agent); got != tc.want {
				t.Fatalf("NativeRuntimeHostCodex() = %v, want %v", got, tc.want)
			}
		})
	}
}
