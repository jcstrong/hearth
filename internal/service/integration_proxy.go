package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/version"
)

// maxIntegrationProxyBody caps upstream API / media proxy responses at 8 MiB.
const maxIntegrationProxyBody = 8 << 20

// IntegrationProxyResp is the upstream response returned by ProxyIntegration.
type IntegrationProxyResp struct {
	Status      int
	ContentType string
	KeyState    string // "none" | "unset" | "set"
	Headers     http.Header
	Body        []byte
}

// integrationProxyClient builds an HTTP client constrained to stay on the
// initial upstream host so stored auth headers are never forwarded cross-origin
// via open redirects.
func integrationProxyClient(base *http.Client) *http.Client {
	tr := http.DefaultTransport
	if base != nil && base.Transport != nil {
		tr = base.Transport
	}
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("too many redirects")
			}
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func cleanIntegrationSubPath(raw string) (string, bool) {
	if raw == "" {
		return "", true
	}
	if strings.Contains(raw, "\\") || strings.ContainsRune(raw, 0) {
		return "", false
	}
	lower := strings.ToLower(raw)
	for _, seg := range strings.Split(lower, "/") {
		if seg == ".." || seg == "%2e%2e" || seg == ".%2e" || seg == "%2e." {
			return "", false
		}
	}
	clean := path.Clean("/" + raw)
	if clean == "/" {
		return "", true
	}
	return strings.TrimPrefix(clean, "/"), true
}

func joinIntegrationURL(baseRaw, subPath string, extraQuery url.Values, authKind, authName, secret string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(baseRaw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", herr.New("invalid_integration", "integration base URL is not a valid http(s) URL", "update the integration URL in app settings")
	}
	if subPath != "" {
		basePath := u.Path
		if !strings.HasSuffix(basePath, "/") {
			basePath += "/"
		}
		u.Path = basePath + subPath
	}
	q := u.Query()
	for k, vs := range extraQuery {
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	if authKind == "query" && authName != "" && secret != "" {
		q.Set(authName, secret)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

var droppedIntegrationHeaders = []string{
	"Set-Cookie",
	"WWW-Authenticate",
	"Content-Security-Policy",
	"Content-Security-Policy-Report-Only",
	"X-Frame-Options",
	"Strict-Transport-Security",
	"Content-Length",
	"Connection",
	"Transfer-Encoding",
	"Access-Control-Allow-Origin",
	"Access-Control-Allow-Methods",
	"Access-Control-Allow-Headers",
	"Access-Control-Allow-Credentials",
}

func filterIntegrationHeaders(src http.Header) http.Header {
	out := http.Header{}
	for k, vs := range src {
		drop := false
		for _, d := range droppedIntegrationHeaders {
			if strings.EqualFold(k, d) {
				drop = true
				break
			}
		}
		if !drop {
			out[k] = append([]string(nil), vs...)
		}
	}
	return out
}

func scrubSecret(msg, secret string) string {
	if secret == "" {
		return msg
	}
	msg = strings.ReplaceAll(msg, secret, "[redacted]")
	esc := url.QueryEscape(secret)
	if esc != "" && esc != secret {
		msg = strings.ReplaceAll(msg, esc, "[redacted]")
	}
	return msg
}

// ProxyIntegration forwards a read-only GET/HEAD request to the named
// integration of appID, injecting any server-held credentials so widgets and
// hosted previews never see or embed secrets.
func (s *UIService) ProxyIntegration(ctx context.Context, appID, name, subPath, method string, rawQuery url.Values, reqHeaders http.Header) (*IntegrationProxyResp, error) {
	if method != http.MethodGet && method != http.MethodHead {
		return nil, herr.New("method_not_allowed", "integration proxy only accepts GET and HEAD", "use a read-only GET request")
	}
	cleanSub, ok := cleanIntegrationSubPath(subPath)
	if !ok {
		return nil, herr.New("invalid_argument", "invalid integration proxy path", "use a clean relative path without '..'")
	}
	r := s.d.Store.Reads()
	app, err := getApp(ctx, r, appID)
	if err != nil {
		return nil, err
	}
	integrations := parseIntegrations(app.Integrations)
	var found *Integration
	for i := range integrations {
		if integrations[i].Name == name {
			found = &integrations[i]
			break
		}
	}
	if found == nil {
		for i := range integrations {
			if strings.EqualFold(integrations[i].Name, name) {
				found = &integrations[i]
				break
			}
		}
	}
	if found == nil {
		return nil, herr.New("not_found", fmt.Sprintf("integration %q not found on app %s", name, appID), "declare the integration in app settings or app_set_meta")
	}
	if found.EffectiveKind() != IntegrationKindAPI {
		return nil, herr.New("invalid_integration",
			fmt.Sprintf("integration %q has kind %q and cannot be proxied", found.Name, found.EffectiveKind()),
			"only HTTP API integrations (kind=api) can be accessed through the read-only proxy")
	}
	if strings.TrimSpace(found.URL) == "" {
		return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q has no upstream URL", found.Name), "configure the integration's upstream URL in app settings")
	}
	secret, _, err := r.IntegrationSecret(ctx, appID, found.Name)
	if err != nil {
		return nil, storeErr(err, "failed to read integration secret")
	}
	targetURL, err := joinIntegrationURL(found.URL, cleanSub, rawQuery, found.AuthKind, found.AuthName, secret)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
	if err != nil {
		return nil, herr.New("invalid_integration", scrubSecret(err.Error(), secret), "check the integration URL")
	}
	for _, h := range []string{"Accept", "Accept-Language", "Range", "If-None-Match", "If-Modified-Since"} {
		if v := reqHeaders.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	req.Header.Set("User-Agent", "Hearth/"+version.Version)
	if secret != "" {
		switch found.AuthKind {
		case "bearer":
			req.Header.Set("Authorization", "Bearer "+secret)
		case "header":
			if found.AuthName != "" {
				req.Header.Set(found.AuthName, secret)
			}
		}
	}

	client := integrationProxyClient(s.d.HTTP)
	resp, err := client.Do(req)
	if err != nil {
		return nil, herr.New("icon_error", "upstream request failed: "+scrubSecret(err.Error(), secret), "check that the upstream service is running and reachable from Hearth")
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIntegrationProxyBody+1))
	if err != nil {
		return nil, herr.New("icon_error", "failed reading upstream response: "+scrubSecret(err.Error(), secret), "retry the request")
	}
	if len(body) > maxIntegrationProxyBody {
		return nil, herr.New("static_too_large", fmt.Sprintf("upstream response exceeds %d bytes", maxIntegrationProxyBody), "request a smaller endpoint or thumbnail")
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	keyState := "none"
	if found.AuthKind != "" && found.AuthKind != "none" {
		if secret != "" {
			keyState = "set"
		} else {
			keyState = "unset"
		}
	}
	return &IntegrationProxyResp{
		Status:      resp.StatusCode,
		ContentType: ct,
		KeyState:    keyState,
		Headers:     filterIntegrationHeaders(resp.Header),
		Body:        body,
	}, nil
}
