package discover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"
)

// Containers asks the Docker daemon over its unix socket for the running
// containers (GET /containers/json, 3 s timeout). A missing socket is
// ErrNoDocker, an unreadable one ErrDockerDenied; both are normal states the
// caller degrades from.
func (s System) Containers(ctx context.Context) ([]Container, error) {
	sock := s.dockerSocketPath()
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, "http://docker/containers/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			return nil, ErrNoDocker
		}
		if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) {
			return nil, ErrDockerDenied
		}
		return nil, fmt.Errorf("discover: docker: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden {
			return nil, ErrDockerDenied
		}
		return nil, fmt.Errorf("discover: docker: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("discover: docker: read body: %w", err)
	}
	return ParseContainers(body)
}

// dockerContainer / dockerPort are the subset of GET /containers/json that
// matters here.
type dockerPort struct {
	IP          string `json:"IP"`
	PrivatePort int    `json:"PrivatePort"`
	PublicPort  int    `json:"PublicPort"`
	Type        string `json:"Type"`
}

type dockerContainer struct {
	Names []string     `json:"Names"`
	Image string       `json:"Image"`
	State string       `json:"State"`
	Ports []dockerPort `json:"Ports"`
}

// ParseContainers keeps the running containers and their published tcp ports:
// Type=tcp with PublicPort>0, deduplicated by public port with the widest bind
// winning.
func ParseContainers(body []byte) ([]Container, error) {
	var raw []dockerContainer
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("discover: docker json: %w", err)
	}
	out := []Container{}
	for _, c := range raw {
		if c.State != "running" {
			continue
		}
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		var ports []ContainerPort
		at := map[int]int{}
		for _, p := range c.Ports {
			if p.Type != "tcp" || p.PublicPort <= 0 {
				continue
			}
			bind, ip := dockerBind(p.IP)
			if i, ok := at[p.PublicPort]; ok {
				if bindRank(bind) > bindRank(ports[i].Bind) {
					ports[i].Bind, ports[i].IP = bind, ip
				}
				continue
			}
			at[p.PublicPort] = len(ports)
			ports = append(ports, ContainerPort{Public: p.PublicPort, Bind: bind, IP: ip})
		}
		out = append(out, Container{Name: name, Image: c.Image, Ports: ports})
	}
	return out, nil
}

// dockerBind classifies a port mapping's IP: wildcard (also empty) → all,
// loopback → loopback (the address kept), anything else → ip.
func dockerBind(ip string) (Bind, string) {
	switch ip {
	case "", "0.0.0.0", "::":
		return BindAll, ""
	case "127.0.0.1", "::1":
		return BindLoopback, ip
	}
	return BindIP, ip
}
