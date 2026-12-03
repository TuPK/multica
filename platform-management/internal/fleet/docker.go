package fleet

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Labels every resource of a machine carries. A host can list, and a cleanup
// can find, exactly the resources this driver made.
const (
	LabelManaged    = "io.delegora.fleet"
	LabelInstance   = "io.delegora.fleet.instance"
	LabelWorkspace  = "io.delegora.fleet.workspace"
	engineAPI       = "/v1.44"
	nodeHome        = "/home/node"
	tokenDir        = "etc/delegora-node"
	tokenFile       = "/etc/delegora-node/token"
	stopGraceSecond = 20
)

// ErrNodeNotFound is returned when the host has no container for the machine.
var ErrNodeNotFound = errors.New("fleet: the host has no such machine")

// DockerConfig is how the Docker driver runs machines. Zero values take the
// defaults noted on each field.
type DockerConfig struct {
	// Socket is the Docker Engine socket. Default /var/run/docker.sock.
	Socket string
	// Image is the node image. Default delegora-node:local.
	Image string
	// NamePrefix starts every container, volume and network name. Default delegora-.
	NamePrefix string
	// Labels are added to every resource, next to the driver's own.
	Labels map[string]string
	// Cmd replaces the image's command. Default: the image's.
	Cmd []string
	// UID is the user the machine runs as. Default 10001, the image's user.
	UID int
	// NanoCPUs, MemoryBytes and Pids are the limits. Defaults 1 CPU, 2 GiB, 512.
	NanoCPUs    int64
	MemoryBytes int64
	Pids        int64
	// DNS lists resolvers the machine uses, when the host's cannot be reached.
	DNS []string
}

// DockerDriver runs machines as containers on one Docker host.
type DockerDriver struct {
	cfg  DockerConfig
	http *http.Client
}

// NewDockerDriver returns a driver over the Docker Engine API. It makes no call.
func NewDockerDriver(cfg DockerConfig) *DockerDriver {
	if cfg.Socket == "" {
		cfg.Socket = "/var/run/docker.sock"
	}
	if cfg.Image == "" {
		cfg.Image = "delegora-node:local"
	}
	if cfg.NamePrefix == "" {
		cfg.NamePrefix = "delegora-"
	}
	if cfg.UID == 0 {
		cfg.UID = 10001
	}
	if cfg.NanoCPUs == 0 {
		cfg.NanoCPUs = 1_000_000_000
	}
	if cfg.MemoryBytes == 0 {
		cfg.MemoryBytes = 2 << 30
	}
	if cfg.Pids == 0 {
		cfg.Pids = 512
	}
	sock := cfg.Socket
	return &DockerDriver{cfg: cfg, http: &http.Client{
		Timeout: 2 * time.Minute,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}},
	}}
}

var (
	instanceRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	tokenRE    = regexp.MustCompile(`^mcn_[A-Za-z0-9_-]{20,128}$`)
)

// names returns the container, volume, network and bridge names of a machine.
func (d *DockerDriver) names(instanceID string) (container, volume, network, bridge string) {
	container = d.cfg.NamePrefix + instanceID
	sum := sha256.Sum256([]byte(container))
	// A Linux interface name is at most 15 bytes. The fixed "dn-" prefix lets the
	// host firewall match every machine bridge with one pattern.
	return container, container + "-data", container + "-net", "dn-" + hex.EncodeToString(sum[:])[:12]
}

func (d *DockerDriver) labels(spec NodeSpec) map[string]string {
	l := map[string]string{LabelManaged: "true", LabelInstance: spec.InstanceID}
	if spec.WorkspaceID != "" {
		l[LabelWorkspace] = spec.WorkspaceID
	}
	for k, v := range d.cfg.Labels {
		l[k] = v
	}
	return l
}

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil &&
		!strings.ContainsAny(raw, "\"\\ \t\r\n")
}

func (s NodeSpec) validate() error {
	switch {
	case !instanceRE.MatchString(s.InstanceID):
		return errors.New("fleet: invalid instance id")
	case !tokenRE.MatchString(s.Token):
		return errors.New("fleet: invalid node token")
	case !validURL(s.APIURL):
		return errors.New("fleet: invalid API URL")
	case s.GatewayURL != "" && !validURL(s.GatewayURL):
		return errors.New("fleet: invalid gateway URL")
	}
	return nil
}

// engine calls the Docker Engine API. A status in ok is a success; any other
// returns an error that holds the engine's message. body is JSON-encoded, or
// sent as is when it is a *bytes.Reader. out, when set, receives the JSON reply.
func (d *DockerDriver) engine(ctx context.Context, method, path string, query url.Values, body any, out any, ok ...int) (int, error) {
	var rd io.Reader
	ctype := ""
	switch b := body.(type) {
	case nil:
	case *bytes.Reader:
		rd, ctype = b, "application/x-tar"
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			return 0, err
		}
		rd, ctype = bytes.NewReader(raw), "application/json"
	}
	u := "http://docker" + engineAPI + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("fleet: docker %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	for _, s := range ok {
		if resp.StatusCode == s {
			if out != nil && len(data) > 0 {
				if err := json.Unmarshal(data, out); err != nil {
					return resp.StatusCode, fmt.Errorf("fleet: docker %s %s: bad reply", method, path)
				}
			}
			return resp.StatusCode, nil
		}
	}
	var msg struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(data, &msg)
	if resp.StatusCode == http.StatusNotFound {
		return resp.StatusCode, fmt.Errorf("%w: %s %s", ErrNodeNotFound, method, path)
	}
	return resp.StatusCode, fmt.Errorf("fleet: docker %s %s: %d %s", method, path, resp.StatusCode, msg.Message)
}

type mount struct {
	Type   string `json:"Type"`
	Source string `json:"Source"`
	Target string `json:"Target"`
}

type restartPolicy struct {
	Name string `json:"Name"`
}

type hostConfig struct {
	Mounts         []mount       `json:"Mounts"`
	NetworkMode    string        `json:"NetworkMode"`
	Privileged     bool          `json:"Privileged"`
	CapDrop        []string      `json:"CapDrop"`
	SecurityOpt    []string      `json:"SecurityOpt"`
	Memory         int64         `json:"Memory"`
	MemorySwap     int64         `json:"MemorySwap"`
	NanoCpus       int64         `json:"NanoCpus"`
	PidsLimit      int64         `json:"PidsLimit"`
	Init           bool          `json:"Init"`
	RestartPolicy  restartPolicy `json:"RestartPolicy"`
	DNS            []string      `json:"Dns,omitempty"`
	PublishAllPort bool          `json:"PublishAllPorts"`
}

type containerConfig struct {
	Image      string            `json:"Image"`
	User       string            `json:"User"`
	Env        []string          `json:"Env"`
	Cmd        []string          `json:"Cmd,omitempty"`
	Labels     map[string]string `json:"Labels"`
	HostConfig hostConfig        `json:"HostConfig"`
}

// containerBody builds the create request of a machine. It holds the hardening:
// a fixed non-root user, no privilege, no capabilities, no new privileges, no
// swap, CPU, memory and PID limits, one data volume and one private network,
// and nothing else mounted, so no Docker socket and no host path.
func (d *DockerDriver) containerBody(spec NodeSpec) containerConfig {
	_, volume, network, _ := d.names(spec.InstanceID)
	env := []string{
		"HOME=" + nodeHome,
		"DELEGORA_SERVER_URL=" + spec.APIURL,
		"DELEGORA_NODE_TOKEN_FILE=" + tokenFile,
	}
	if spec.GatewayURL != "" {
		env = append(env, "ANTHROPIC_BASE_URL="+spec.GatewayURL)
	}
	return containerConfig{
		Image:  d.cfg.Image,
		User:   fmt.Sprintf("%d:%d", d.cfg.UID, d.cfg.UID),
		Env:    env,
		Cmd:    d.cfg.Cmd,
		Labels: d.labels(spec),
		HostConfig: hostConfig{
			Mounts:        []mount{{Type: "volume", Source: volume, Target: nodeHome}},
			NetworkMode:   network,
			CapDrop:       []string{"ALL"},
			SecurityOpt:   []string{"no-new-privileges"},
			Memory:        d.cfg.MemoryBytes,
			MemorySwap:    d.cfg.MemoryBytes,
			NanoCpus:      d.cfg.NanoCPUs,
			PidsLimit:     d.cfg.Pids,
			Init:          true,
			RestartPolicy: restartPolicy{Name: "no"},
			DNS:           d.cfg.DNS,
		},
	}
}

// networkBody builds the create request of a machine's private network: a
// bridge of its own, with traffic between containers switched off.
func (d *DockerDriver) networkBody(spec NodeSpec) map[string]any {
	_, _, network, bridge := d.names(spec.InstanceID)
	return map[string]any{
		"Name":   network,
		"Driver": "bridge",
		"Options": map[string]string{
			"com.docker.network.bridge.enable_icc": "false",
			"com.docker.network.bridge.name":       bridge,
		},
		"Labels": d.labels(spec),
	}
}

// tokenArchive is the tar that puts the token file in a container: readable by
// the machine's user only.
func (d *DockerDriver) tokenArchive(token string) (*bytes.Reader, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: tokenDir + "/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
		return nil, err
	}
	if err := tw.WriteHeader(&tar.Header{
		Name: tokenDir + "/token", Typeflag: tar.TypeReg, Mode: 0o400, Size: int64(len(token)), Uid: d.cfg.UID, Gid: d.cfg.UID,
	}); err != nil {
		return nil, err
	}
	if _, err := tw.Write([]byte(token)); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return bytes.NewReader(buf.Bytes()), nil
}

// Create makes the machine's network, data volume and container, writes the
// token in, and starts it. When a step fails it removes what this call made.
func (d *DockerDriver) Create(ctx context.Context, spec NodeSpec) (err error) {
	if err := spec.validate(); err != nil {
		return err
	}
	container, volume, network, _ := d.names(spec.InstanceID)
	var madeNet, madeVol, madeCtr bool
	defer func() {
		if err == nil {
			return
		}
		cctx := context.WithoutCancel(ctx)
		if madeCtr {
			_, _ = d.engine(cctx, http.MethodDelete, "/containers/"+container, url.Values{"force": {"true"}}, nil, nil, 204, 404)
		}
		if madeNet {
			_, _ = d.engine(cctx, http.MethodDelete, "/networks/"+network, nil, nil, nil, 204, 404)
		}
		if madeVol {
			_, _ = d.engine(cctx, http.MethodDelete, "/volumes/"+volume, nil, nil, nil, 204, 404)
		}
	}()
	if _, err = d.engine(ctx, http.MethodPost, "/networks/create", nil, d.networkBody(spec), nil, 201); err != nil {
		return err
	}
	madeNet = true
	if _, err = d.engine(ctx, http.MethodPost, "/volumes/create", nil, map[string]any{"Name": volume, "Labels": d.labels(spec)}, nil, 201); err != nil {
		return err
	}
	madeVol = true
	if _, err = d.engine(ctx, http.MethodPost, "/containers/create", url.Values{"name": {container}}, d.containerBody(spec), nil, 201); err != nil {
		return err
	}
	madeCtr = true
	if err = d.SetToken(ctx, spec.InstanceID, spec.Token); err != nil {
		return err
	}
	return d.Start(ctx, spec.InstanceID)
}

// SetToken writes the token file into the container's own layer, outside the
// data volume. The entrypoint reads it at every start.
func (d *DockerDriver) SetToken(ctx context.Context, instanceID, token string) error {
	if !instanceRE.MatchString(instanceID) || !tokenRE.MatchString(token) {
		return errors.New("fleet: invalid instance id or node token")
	}
	container, _, _, _ := d.names(instanceID)
	tarball, err := d.tokenArchive(token)
	if err != nil {
		return err
	}
	_, err = d.engine(ctx, http.MethodPut, "/containers/"+container+"/archive", url.Values{"path": {"/"}}, tarball, nil, 200)
	return err
}

// Start starts the container. A container that already runs is not an error.
func (d *DockerDriver) Start(ctx context.Context, instanceID string) error {
	if !instanceRE.MatchString(instanceID) {
		return errors.New("fleet: invalid instance id")
	}
	container, _, _, _ := d.names(instanceID)
	_, err := d.engine(ctx, http.MethodPost, "/containers/"+container+"/start", nil, nil, nil, 204, 304)
	return err
}

// Stop stops the container, keeping its data. A container that is stopped is
// not an error.
func (d *DockerDriver) Stop(ctx context.Context, instanceID string) error {
	if !instanceRE.MatchString(instanceID) {
		return errors.New("fleet: invalid instance id")
	}
	container, _, _, _ := d.names(instanceID)
	_, err := d.engine(ctx, http.MethodPost, "/containers/"+container+"/stop", url.Values{"t": {fmt.Sprint(stopGraceSecond)}}, nil, nil, 204, 304)
	return err
}

// Remove removes the container and its network, and the data volume unless
// keepData. A resource that is already gone is not an error.
func (d *DockerDriver) Remove(ctx context.Context, instanceID string, keepData bool) error {
	if !instanceRE.MatchString(instanceID) {
		return errors.New("fleet: invalid instance id")
	}
	container, volume, network, _ := d.names(instanceID)
	if _, err := d.engine(ctx, http.MethodDelete, "/containers/"+container, url.Values{"force": {"true"}}, nil, nil, 204, 404); err != nil && !errors.Is(err, ErrNodeNotFound) {
		return err
	}
	if _, err := d.engine(ctx, http.MethodDelete, "/networks/"+network, nil, nil, nil, 204, 404); err != nil && !errors.Is(err, ErrNodeNotFound) {
		return err
	}
	if keepData {
		return nil
	}
	if _, err := d.engine(ctx, http.MethodDelete, "/volumes/"+volume, nil, nil, nil, 204, 404); err != nil && !errors.Is(err, ErrNodeNotFound) {
		return err
	}
	return nil
}

// Status returns the machine's status from its container.
func (d *DockerDriver) Status(ctx context.Context, instanceID string) (string, error) {
	if !instanceRE.MatchString(instanceID) {
		return "", errors.New("fleet: invalid instance id")
	}
	container, _, _, _ := d.names(instanceID)
	var info struct {
		State struct {
			Status string `json:"Status"`
		} `json:"State"`
	}
	if _, err := d.engine(ctx, http.MethodGet, "/containers/"+container+"/json", nil, nil, &info, 200); err != nil {
		return "", err
	}
	return statusFromState(info.State.Status), nil
}

// statusFromState maps a Docker container state to a node status.
func statusFromState(state string) string {
	switch state {
	case "running", "paused":
		return StatusRunning
	case "restarting":
		return StatusLaunching
	case "removing", "dead":
		return StatusTerminating
	default: // created, exited
		return StatusStopped
	}
}

// Names reports the Docker resource names of a machine, for tests and for the
// operator's own tooling.
func (d *DockerDriver) Names(instanceID string) (container, volume, network, bridge string) {
	return d.names(instanceID)
}

var _ Driver = (*DockerDriver)(nil)
