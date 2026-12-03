//go:build dockerintegration

package fleet

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// These tests create real containers, volumes and networks on the host's Docker
// with a unique name prefix and a test label, and remove them in a cleanup.
//
// What they do not prove: the egress rules of scripts/node-host-firewall.sh.
// Those rules are a host setting this test must not apply. The checks that need
// them run only when DELEGORA_FLEET_TEST_HOST_FIREWALL=applied says an operator
// loaded the rules; otherwise they skip with that reason.

const testLabel = "io.delegora.fleet.test"

func testImage() string {
	if v := os.Getenv("DELEGORA_NODE_TEST_IMAGE"); v != "" {
		return v
	}
	return "delegora-node:local"
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// integrationDriver returns a driver whose resources all carry a unique prefix
// and label, and removes everything with that label when the test ends.
func integrationDriver(t *testing.T) *DockerDriver {
	t.Helper()
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skipf("docker is not available: %v", err)
	}
	if err := exec.Command("docker", "image", "inspect", testImage()).Run(); err != nil {
		t.Fatalf("the node image %s is not built (scripts/build-images.sh local node)", testImage())
	}
	id := randomHex(t, 4)
	prefix := "delegora-fleet-test-" + id + "-"
	d := NewDockerDriver(DockerConfig{
		Image: testImage(), NamePrefix: prefix, Labels: map[string]string{testLabel: id},
		Cmd: []string{"sleep", "3600"},
	})
	t.Cleanup(func() { cleanupLabelled(d, id) })
	return d
}

type listed struct {
	ID   string `json:"Id"`
	Name string `json:"Name"`
}

// cleanupLabelled removes every container, volume and network that carries the
// test's label, and nothing else.
func cleanupLabelled(d *DockerDriver, id string) {
	ctx := context.Background()
	q := url.Values{"all": {"true"}, "filters": {fmt.Sprintf(`{"label":["%s=%s"]}`, testLabel, id)}}
	var cs []listed
	_, _ = d.engine(ctx, http.MethodGet, "/containers/json", q, nil, &cs, 200)
	for _, c := range cs {
		_, _ = d.engine(ctx, http.MethodDelete, "/containers/"+c.ID, url.Values{"force": {"true"}}, nil, nil, 204, 404)
	}
	var ns []listed
	_, _ = d.engine(ctx, http.MethodGet, "/networks", url.Values{"filters": q["filters"]}, nil, &ns, 200)
	for _, n := range ns {
		_, _ = d.engine(ctx, http.MethodDelete, "/networks/"+n.ID, nil, nil, nil, 204, 404)
	}
	var vs struct{ Volumes []listed }
	_, _ = d.engine(ctx, http.MethodGet, "/volumes", url.Values{"filters": q["filters"]}, nil, &vs, 200)
	for _, v := range vs.Volumes {
		_, _ = d.engine(ctx, http.MethodDelete, "/volumes/"+v.Name, nil, nil, nil, 204, 404)
	}
}

func newSpec(t *testing.T) NodeSpec {
	t.Helper()
	tok, _, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	return NodeSpec{
		InstanceID: "node-" + randomHex(t, 6), WorkspaceID: "00000000-0000-0000-0000-000000000001", Token: tok,
		APIURL: "https://api.example.test", GatewayURL: "https://gateway.example.test",
	}
}

// inNode runs a command in the machine's container and returns its output.
func inNode(d *DockerDriver, instanceID string, args ...string) (string, error) {
	container, _, _, _ := d.Names(instanceID)
	out, err := exec.Command("docker", append([]string{"exec", container}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func waitRunning(t *testing.T, d *DockerDriver, instanceID string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if st, err := d.Status(context.Background(), instanceID); err == nil && st == StatusRunning {
			if _, err := inNode(d, instanceID, "test", "-f", "/home/node/.delegora/config.json"); err == nil {
				return
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("machine %s did not come up with its config written", instanceID)
}

func networkInfo(t *testing.T, d *DockerDriver, name string) (gateway, subnet string) {
	t.Helper()
	var n struct {
		IPAM struct {
			Config []struct{ Subnet, Gateway string }
		}
	}
	if _, err := d.engine(context.Background(), http.MethodGet, "/networks/"+name, nil, nil, &n, 200); err != nil || len(n.IPAM.Config) == 0 {
		t.Fatalf("inspect network %s: %v", name, err)
	}
	return n.IPAM.Config[0].Gateway, n.IPAM.Config[0].Subnet
}

func containerIP(t *testing.T, d *DockerDriver, instanceID string) string {
	t.Helper()
	container, _, network, _ := d.Names(instanceID)
	var info struct {
		NetworkSettings struct {
			Networks map[string]struct{ IPAddress string }
		}
	}
	if _, err := d.engine(context.Background(), http.MethodGet, "/containers/"+container+"/json", nil, nil, &info, 200); err != nil {
		t.Fatal(err)
	}
	return info.NetworkSettings.Networks[network].IPAddress
}

// get calls a URL from inside the machine and returns the HTTP status, or 0
// when the request failed (refused, dropped, timed out).
func get(d *DockerDriver, instanceID, target string) int {
	out, err := inNode(d, instanceID, "curl", "-sS", "-m", "4", "-o", "/dev/null", "-w", "%{http_code}", target)
	if err != nil {
		return 0
	}
	var code int
	_, _ = fmt.Sscanf(out, "%d", &code)
	return code
}

func TestDockerNodeEndToEnd(t *testing.T) {
	d := integrationDriver(t)
	ctx := context.Background()
	a, b := newSpec(t), newSpec(t)
	b.WorkspaceID = "00000000-0000-0000-0000-000000000002"
	dB := NewDockerDriver(DockerConfig{
		Image: d.cfg.Image, NamePrefix: d.cfg.NamePrefix, Labels: d.cfg.Labels,
		Cmd: []string{"python3", "-m", "http.server", "8000", "--bind", "0.0.0.0"},
	})

	if err := d.Create(ctx, a); err != nil {
		t.Fatalf("create A: %v", err)
	}
	if err := dB.Create(ctx, b); err != nil {
		t.Fatalf("create B: %v", err)
	}
	waitRunning(t, d, a.InstanceID)
	waitRunning(t, d, b.InstanceID)

	t.Run("the container is hardened as created", func(t *testing.T) {
		container, volume, network, _ := d.Names(a.InstanceID)
		var info struct {
			Config     struct{ User string }
			HostConfig struct {
				Privileged  bool
				CapDrop     []string
				Memory      int64
				NanoCpus    int64
				PidsLimit   int64
				Binds       []string
				NetworkMode string
			}
			Mounts []struct{ Type, Name, Source string }
		}
		if _, err := d.engine(ctx, http.MethodGet, "/containers/"+container+"/json", nil, nil, &info, 200); err != nil {
			t.Fatal(err)
		}
		h := info.HostConfig
		if info.Config.User != "10001:10001" || h.Privileged || len(h.CapDrop) == 0 || h.Memory == 0 || h.NanoCpus == 0 || h.PidsLimit == 0 || len(h.Binds) != 0 {
			t.Errorf("host config = %+v, user %q", h, info.Config.User)
		}
		if len(info.Mounts) != 1 || info.Mounts[0].Type != "volume" || info.Mounts[0].Name != volume {
			t.Errorf("mounts = %+v, want only the data volume", info.Mounts)
		}
		if h.NetworkMode != network {
			t.Errorf("network = %q, want %q", h.NetworkMode, network)
		}
		if uid, _ := inNode(d, a.InstanceID, "id", "-u"); uid != "10001" {
			t.Errorf("uid in the node = %q, want 10001", uid)
		}
		if _, err := inNode(d, a.InstanceID, "test", "-S", "/var/run/docker.sock"); err == nil {
			t.Error("a Docker socket is visible in the node")
		}
		if mode, _ := inNode(d, a.InstanceID, "stat", "-c", "%a %u", "/etc/delegora-node/token"); mode != "400 10001" {
			t.Errorf("token file mode and owner = %q, want 400 10001", mode)
		}
		var n struct {
			Options map[string]string
			Labels  map[string]string
		}
		if _, err := d.engine(ctx, http.MethodGet, "/networks/"+network, nil, nil, &n, 200); err != nil {
			t.Fatal(err)
		}
		if n.Options["com.docker.network.bridge.enable_icc"] != "false" {
			t.Errorf("network options = %v, want inter-container traffic off", n.Options)
		}
	})

	t.Run("the entrypoint wrote the config and the gateway key", func(t *testing.T) {
		if out, err := inNode(d, a.InstanceID, "grep", "-c", a.Token, "/home/node/.delegora/config.json"); err != nil || out != "1" {
			t.Errorf("config.json does not hold the node token once: %q %v", out, err)
		}
		// PID 1 is the container's init; the entrypoint's command is a child of it.
		if _, err := inNode(d, a.InstanceID, "sh", "-c", `cat /proc/[0-9]*/environ 2>/dev/null | tr '\0' '\n' | grep -q '^ANTHROPIC_API_KEY=mcn_'`); err != nil {
			t.Errorf("no process sees the node token as its model key: %v", err)
		}
		if _, err := inNode(d, a.InstanceID, "sh", "-c", "env | grep -E '^(OPENAI|ANTHROPIC)_API_KEY=' | grep -v 'mcn_'"); err == nil {
			t.Error("a model key other than the node token is present")
		}
	})

	gateway, _ := networkInfo(t, d, mustNetwork(d, a.InstanceID))
	standIn := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A stand-in for the public API listener: it answers /api/ok and nothing
		// of /api/v1/internal/. That a request to the real listener is refused is
		// covered by the server package's exposure test, not here.
		if r.URL.Path == "/api/ok" {
			w.WriteHeader(200)
			return
		}
		http.NotFound(w, r)
	}))
	l, err := net.Listen("tcp", net.JoinHostPort(gateway, "0"))
	if err != nil {
		t.Fatalf("listen on the node network's gateway address: %v", err)
	}
	standIn.Listener = l
	standIn.Start()
	defer standIn.Close()
	base := "http://" + l.Addr().String()

	t.Run("a call to the public API stand-in succeeds", func(t *testing.T) {
		if code := get(d, a.InstanceID, base+"/api/ok"); code != 200 {
			t.Fatalf("status = %d, want 200", code)
		}
	})

	t.Run("/api/v1/internal/ is not served on the public stand-in", func(t *testing.T) {
		if code := get(d, a.InstanceID, base+"/api/v1/internal/entitlement-policies/x"); code < 400 {
			t.Fatalf("status = %d, want a refusal", code)
		}
		if code := get(d, a.InstanceID, base+"/api/v1/pat/verify"); code < 400 {
			t.Fatalf("status = %d, want a refusal", code)
		}
	})

	t.Run("a machine cannot reach another machine", func(t *testing.T) {
		ipB := containerIP(t, d, b.InstanceID)
		if ipB == "" {
			t.Fatal("no address for B")
		}
		if code := get(dB, b.InstanceID, "http://127.0.0.1:8000/"); code != 200 {
			t.Fatalf("control: B does not answer itself (status %d)", code)
		}
		if code := get(d, a.InstanceID, "http://"+ipB+":8000/"); code != 0 {
			t.Fatalf("A reached B (status %d)", code)
		}
	})

	t.Run("host firewall: metadata, private ranges and the host itself", func(t *testing.T) {
		if os.Getenv("DELEGORA_FLEET_TEST_HOST_FIREWALL") != "applied" {
			t.Skip("UNVERIFIED: these checks need the egress rules of scripts/node-host-firewall.sh, a host setting " +
				"this test must not apply. Set DELEGORA_FLEET_TEST_HOST_FIREWALL=applied once an operator loaded them " +
				"with this test's stand-in address allowed.")
		}
		// The private target is the default bridge's gateway: a private address
		// of the host that is not the allowed stand-in address. A positive
		// control from the host shows a failure from the node is the rules.
		defGW, _ := networkInfo(t, d, "bridge")
		priv, err := net.Listen("tcp", net.JoinHostPort(defGW, "0"))
		if err != nil {
			t.Fatalf("listen on the default bridge gateway: %v", err)
		}
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
		srv.Listener = priv
		srv.Start()
		defer srv.Close()
		resp, err := http.Get("http://" + priv.Addr().String() + "/")
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("control: the host cannot reach its own private listener: %v", err)
		}
		resp.Body.Close()
		if code := get(d, a.InstanceID, "http://"+priv.Addr().String()+"/"); code != 0 {
			t.Errorf("the node reached a private address (status %d)", code)
		}
		if code := get(d, a.InstanceID, "http://169.254.169.254/latest/meta-data/"); code != 0 {
			t.Errorf("the node reached the metadata address (status %d)", code)
		}
	})

	t.Run("stop and start rotates the token and keeps the data", func(t *testing.T) {
		if _, err := inNode(d, a.InstanceID, "sh", "-c", "echo kept > /home/node/marker"); err != nil {
			t.Fatal(err)
		}
		if err := d.Stop(ctx, a.InstanceID); err != nil {
			t.Fatal(err)
		}
		if st, _ := d.Status(ctx, a.InstanceID); st != StatusStopped {
			t.Fatalf("status after Stop = %s", st)
		}
		fresh, _, _ := NewToken()
		if err := d.SetToken(ctx, a.InstanceID, fresh); err != nil {
			t.Fatal(err)
		}
		if err := d.Start(ctx, a.InstanceID); err != nil {
			t.Fatal(err)
		}
		waitRunning(t, d, a.InstanceID)
		if out, _ := inNode(d, a.InstanceID, "grep", "-c", fresh, "/home/node/.delegora/config.json"); out != "1" {
			t.Errorf("the new token is not in config.json: %q", out)
		}
		if out, _ := inNode(d, a.InstanceID, "grep", "-c", a.Token, "/home/node/.delegora/config.json"); out != "0" {
			t.Errorf("the old token is still in config.json: %q", out)
		}
		if out, _ := inNode(d, a.InstanceID, "cat", "/home/node/marker"); out != "kept" {
			t.Errorf("data lost across stop and start: %q", out)
		}
	})

	t.Run("remove keeps or deletes the data volume", func(t *testing.T) {
		_, volume, network, _ := d.Names(a.InstanceID)
		hasVolume := func() bool {
			_, err := d.engine(ctx, http.MethodGet, "/volumes/"+volume, nil, nil, nil, 200)
			return err == nil
		}
		if err := d.Remove(ctx, a.InstanceID, true); err != nil {
			t.Fatal(err)
		}
		if !hasVolume() {
			t.Fatal("Remove(keepData=true) deleted the volume")
		}
		if _, err := d.engine(ctx, http.MethodGet, "/networks/"+network, nil, nil, nil, 200); err == nil {
			t.Fatal("the network survived Remove")
		}
		if err := d.Remove(ctx, a.InstanceID, false); err != nil {
			t.Fatal(err)
		}
		if hasVolume() {
			t.Fatal("Remove(keepData=false) kept the volume")
		}
		if err := d.Remove(ctx, a.InstanceID, false); err != nil {
			t.Fatalf("removing twice: %v", err)
		}
	})
}

func mustNetwork(d *DockerDriver, instanceID string) string {
	_, _, network, _ := d.Names(instanceID)
	return network
}
