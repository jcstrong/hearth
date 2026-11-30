package hoststat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"
)

// dockerTimeout bounds the one request a frame makes to the Docker daemon.
const dockerTimeout = 3 * time.Second

// DefaultDockerSocket is where the Docker daemon listens unless
// HEARTH_DOCKER_SOCKET says otherwise.
const DefaultDockerSocket = "/var/run/docker.sock"

var (
	errNoDocker     = errors.New("the Docker socket was not found")
	errDockerDenied = errors.New("no permission to use the Docker socket")
	errDockerDown   = errors.New("nothing answers on the Docker socket")
)

// dockerSocketPath resolves the daemon's socket: the Collector's field, then
// HEARTH_DOCKER_SOCKET, then the default — the same order the rest of Hearth
// resolves it in.
func (c *Collector) dockerSocketPath() string {
	if c.DockerSocket != "" {
		return c.DockerSocket
	}
	if v := os.Getenv("HEARTH_DOCKER_SOCKET"); v != "" {
		return v
	}
	return DefaultDockerSocket
}

// dockerContainer is the subset of GET /containers/json that a frame keeps.
type dockerContainer struct {
	ID     string   `json:"Id"`
	Names  []string `json:"Names"`
	Image  string   `json:"Image"`
	State  string   `json:"State"`
	Status string   `json:"Status"`
}

// containers asks the Docker daemon for its list and cgroup v2 for the memory
// of the containers that run.
func (r *reader) containers(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()
	list, err := dockerContainers(ctx, r.c.dockerSocketPath())
	if err != nil {
		r.miss("containers", err)
		r.f.Docker = &Docker{State: dockerState(err), Detail: err.Error()}
		return
	}
	for i := range list {
		ct := &list[i]
		switch {
		case ct.State != "running" && ct.State != "paused":
			ct.MemoryUnavailable = "the container is not running"
		case !r.mountsOK:
			ct.MemoryUnavailable = "the mount table is not readable, so cgroup v2 cannot be found"
		case r.cgroup2 == "":
			ct.MemoryUnavailable = "cgroup v2 is not mounted (cgroup v1 is not supported)"
		default:
			ct.Memory, ct.MemoryUnavailable = cgroupMemory(r.c.file(r.cgroup2), ct.ID)
		}
	}
	r.f.Containers = &Containers{List: list}
	r.f.Docker = &Docker{State: DockerOK}
}

// dockerState is the code a page can branch on for why the daemon could not
// be asked: the three usual ways, and error for anything else.
func dockerState(err error) string {
	switch {
	case errors.Is(err, errNoDocker):
		return DockerMissing
	case errors.Is(err, errDockerDenied):
		return DockerDenied
	case errors.Is(err, errDockerDown):
		return DockerDown
	}
	return DockerError
}

// dockerContainers asks the daemon for every container it knows, stopped ones
// included, by name. A missing socket and one that may not be used are normal
// on many machines and come back as errNoDocker and errDockerDenied.
func dockerContainers(ctx context.Context, socket string) ([]Container, error) {
	var d net.Dialer
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return d.DialContext(ctx, "unix", socket)
		},
	}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json?all=1", nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return nil, dockerError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden {
			return nil, errDockerDenied
		}
		return nil, fmt.Errorf("the Docker daemon answered HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("read the Docker daemon's answer: %w", err)
	}
	return parseDockerList(body)
}

// dockerError names the usual ways of not reaching the daemon.
func dockerError(err error) error {
	switch {
	case errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ENOENT):
		return errNoDocker
	case errors.Is(err, syscall.ECONNREFUSED):
		return errDockerDown
	case errors.Is(err, os.ErrPermission), errors.Is(err, syscall.EACCES):
		return errDockerDenied
	}
	return err
}

// parseDockerList keeps what a frame shows and sorts the containers by name.
func parseDockerList(body []byte) ([]Container, error) {
	var raw []dockerContainer
	err := json.Unmarshal(body, &raw)
	if err == nil && raw == nil {
		err = errors.New("it is null")
	}
	if err != nil {
		return nil, fmt.Errorf("the Docker daemon's answer is not a container list: %w", err)
	}
	out := make([]Container, 0, len(raw))
	for _, c := range raw {
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		out = append(out, Container{ID: c.ID, Name: name, Image: c.Image, State: c.State, Status: c.Status})
	}
	slices.SortFunc(out, func(a, b Container) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}
