package fleet

import (
	"archive/tar"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// A stand-in for the Docker Engine on a unix socket. It records every request,
// so the tests can check what the driver asks for without a Docker host.
type fakeEngine struct {
	mu       sync.Mutex
	reqs     []string
	bodies   map[string][]byte
	failPath string // a request whose "METHOD path" contains this gets 500
}

func startFakeEngine(t *testing.T) (*fakeEngine, *DockerDriver) {
	t.Helper()
	fe := &fakeEngine{bodies: map[string][]byte{}}
	sock := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("unix sockets are not available: %v", err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, engineAPI)
		fe.mu.Lock()
		fe.reqs = append(fe.reqs, key)
		fe.bodies[key] = body
		fail := fe.failPath != "" && strings.Contains(key, fe.failPath)
		fe.mu.Unlock()
		if fail {
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{"message":"boom"}`))
			return
		}
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/create"):
			w.WriteHeader(201)
		case r.Method == http.MethodPut:
			w.WriteHeader(200)
		default:
			w.WriteHeader(204)
		}
	}))
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	return fe, NewDockerDriver(DockerConfig{Socket: sock, NamePrefix: "delegora-fleet-test-abc-", Image: "delegora-node:test"})
}

func (fe *fakeEngine) saw(key string) bool {
	fe.mu.Lock()
	defer fe.mu.Unlock()
	for _, r := range fe.reqs {
		if r == key {
			return true
		}
	}
	return false
}

func goodSpec() NodeSpec {
	return NodeSpec{
		InstanceID: "node-0123456789abcdef", WorkspaceID: "00000000-0000-0000-0000-000000000001",
		Token:  TokenPrefix + strings.Repeat("A", 43),
		APIURL: "https://api.example.test", GatewayURL: "https://gateway.example.test",
	}
}

func TestDockerCreateIsHardened(t *testing.T) {
	fe, d := startFakeEngine(t)
	spec := goodSpec()
	if err := d.Create(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	container, volume, network, bridge := d.Names(spec.InstanceID)
	var c containerConfig
	if err := json.Unmarshal(fe.bodies["POST /containers/create"], &c); err != nil {
		t.Fatal(err)
	}
	h := c.HostConfig
	if c.User != "10001:10001" || h.Privileged {
		t.Errorf("user = %q, privileged = %v, want a fixed non-root user and no privilege", c.User, h.Privileged)
	}
	if len(h.CapDrop) != 1 || h.CapDrop[0] != "ALL" || len(h.SecurityOpt) != 1 || h.SecurityOpt[0] != "no-new-privileges" {
		t.Errorf("cap drop = %v, security opt = %v", h.CapDrop, h.SecurityOpt)
	}
	if h.Memory <= 0 || h.MemorySwap != h.Memory || h.NanoCpus <= 0 || h.PidsLimit <= 0 {
		t.Errorf("limits: memory %d swap %d cpus %d pids %d, want all set and no swap", h.Memory, h.MemorySwap, h.NanoCpus, h.PidsLimit)
	}
	if len(h.Mounts) != 1 || h.Mounts[0].Type != "volume" || h.Mounts[0].Source != volume || h.Mounts[0].Target != nodeHome {
		t.Errorf("mounts = %+v, want only the node's data volume", h.Mounts)
	}
	if h.NetworkMode != network || h.RestartPolicy.Name != "no" {
		t.Errorf("network = %q, restart = %q", h.NetworkMode, h.RestartPolicy.Name)
	}
	raw := string(fe.bodies["POST /containers/create"])
	for _, bad := range []string{"docker.sock", `"Binds"`, "/var/run", spec.Token} {
		if strings.Contains(raw, bad) {
			t.Errorf("the create request contains %q", bad)
		}
	}
	var net struct {
		Name    string
		Options map[string]string
	}
	if err := json.Unmarshal(fe.bodies["POST /networks/create"], &net); err != nil {
		t.Fatal(err)
	}
	if net.Name != network || net.Options["com.docker.network.bridge.enable_icc"] != "false" ||
		net.Options["com.docker.network.bridge.name"] != bridge || len(bridge) > 15 || !strings.HasPrefix(bridge, "dn-") {
		t.Errorf("network = %+v, bridge %q", net, bridge)
	}
	if c.Labels[LabelManaged] != "true" || c.Labels[LabelInstance] != spec.InstanceID {
		t.Errorf("labels = %v", c.Labels)
	}
	if !strings.HasPrefix(container, "delegora-fleet-test-abc-") {
		t.Errorf("container name %q lacks the prefix", container)
	}
	if !fe.saw("POST /containers/" + container + "/start") {
		t.Error("the container was not started")
	}
}

func TestDockerTokenGoesInAPrivateFileNotTheEnvironment(t *testing.T) {
	fe, d := startFakeEngine(t)
	spec := goodSpec()
	if err := d.Create(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	container, _, _, _ := d.Names(spec.InstanceID)
	tr := tar.NewReader(strings.NewReader(string(fe.bodies["PUT /containers/"+container+"/archive"])))
	found := false
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		if h.Name == "etc/delegora-node/token" {
			found = true
			body, _ := io.ReadAll(tr)
			if string(body) != spec.Token || h.Mode != 0o400 || h.Uid != 10001 {
				t.Errorf("token file: mode %o uid %d", h.Mode, h.Uid)
			}
		}
	}
	if !found {
		t.Fatal("no token file in the archive")
	}
	var c containerConfig
	_ = json.Unmarshal(fe.bodies["POST /containers/create"], &c)
	for _, e := range c.Env {
		if strings.Contains(e, spec.Token) || strings.HasPrefix(e, "ANTHROPIC_API_KEY") {
			t.Errorf("environment variable %q carries the token", strings.SplitN(e, "=", 2)[0])
		}
	}
	if !contains(c.Env, "ANTHROPIC_BASE_URL=https://gateway.example.test") || !contains(c.Env, "DELEGORA_SERVER_URL=https://api.example.test") {
		t.Errorf("env = %v", c.Env)
	}
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

func TestDockerCreateCleansUpWhenAStepFails(t *testing.T) {
	fe, d := startFakeEngine(t)
	fe.failPath = "/start"
	spec := goodSpec()
	if err := d.Create(t.Context(), spec); err == nil {
		t.Fatal("Create succeeded though the start failed")
	}
	container, volume, network, _ := d.Names(spec.InstanceID)
	for _, want := range []string{"DELETE /containers/" + container, "DELETE /networks/" + network, "DELETE /volumes/" + volume} {
		if !fe.saw(want) {
			t.Errorf("missing cleanup request %q; saw %v", want, fe.reqs)
		}
	}
}

func TestDockerRemoveKeepsOrDeletesTheVolume(t *testing.T) {
	for _, keep := range []bool{true, false} {
		fe, d := startFakeEngine(t)
		id := goodSpec().InstanceID
		if err := d.Remove(t.Context(), id, keep); err != nil {
			t.Fatal(err)
		}
		container, volume, network, _ := d.Names(id)
		if !fe.saw("DELETE /containers/"+container) || !fe.saw("DELETE /networks/"+network) {
			t.Errorf("keep=%v: container and network were not removed: %v", keep, fe.reqs)
		}
		if got := fe.saw("DELETE /volumes/" + volume); got == keep {
			t.Errorf("keep=%v: volume deleted = %v", keep, got)
		}
	}
}

func TestDockerRejectsBadSpecs(t *testing.T) {
	_, d := startFakeEngine(t)
	for name, mut := range map[string]func(*NodeSpec){
		"instance with a path": func(s *NodeSpec) { s.InstanceID = "../etc" },
		"upper-case instance":  func(s *NodeSpec) { s.InstanceID = "Node" },
		"no token prefix":      func(s *NodeSpec) { s.Token = strings.Repeat("A", 40) },
		"newline in token":     func(s *NodeSpec) { s.Token += "\nX=1" },
		"quote in API URL":     func(s *NodeSpec) { s.APIURL = `https://api.example.test/"x` },
		"credentials in URL":   func(s *NodeSpec) { s.GatewayURL = "https://u:p@gateway.example.test" },
		"not http":             func(s *NodeSpec) { s.APIURL = "file:///etc/passwd" },
	} {
		s := goodSpec()
		mut(&s)
		if err := d.Create(t.Context(), s); err == nil {
			t.Errorf("%s: Create succeeded", name)
		}
	}
}

func TestStatusFromState(t *testing.T) {
	for state, want := range map[string]string{
		"running": StatusRunning, "paused": StatusRunning, "restarting": StatusLaunching,
		"created": StatusStopped, "exited": StatusStopped, "dead": StatusTerminating, "removing": StatusTerminating,
	} {
		if got := statusFromState(state); got != want {
			t.Errorf("%s -> %s, want %s", state, got, want)
		}
	}
}
