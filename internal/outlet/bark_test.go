package outlet

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const secretKey = "SECRETKEY1234567890"

func TestBarkSendsJSONWithKeyInBodyOnly(t *testing.T) {
	var path, ctype string
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ctype = r.URL.Path+"?"+r.URL.RawQuery, r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		_, _ = w.Write([]byte(`{"code":200,"message":"success"}`))
	}))
	defer srv.Close()

	err := (&Bark{}).Send(context.Background(), Device{Name: "p", Key: secretKey, Server: srv.URL + "/"},
		Message{Title: "t", Body: "b", Level: "passive", URL: "https://x/", Group: "g"})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/push?" || !strings.HasPrefix(ctype, "application/json") {
		t.Fatalf("path=%q content-type=%q", path, ctype)
	}
	if strings.Contains(path, secretKey) {
		t.Fatal("device key must not appear in the URL")
	}
	for k, want := range map[string]string{"device_key": secretKey, "title": "t", "body": "b", "level": "passive", "url": "https://x/", "group": "g"} {
		if got[k] != want {
			t.Errorf("payload[%s] = %v, want %s", k, got[k], want)
		}
	}
}

func TestBarkOmitsEmptyOptionalFields(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
	}))
	defer srv.Close()
	if err := (&Bark{}).Send(context.Background(), Device{Key: "k123456", Server: srv.URL}, Message{Title: "t"}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"level", "url", "group"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s should be omitted when empty", k)
		}
	}
}

func TestBarkErrorClassification(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		wantErr   bool
		retryable bool
	}{
		{"ok", 200, `{"code":200}`, false, false},
		{"app level code", 200, `{"code":400,"message":"bad key ` + secretKey + `"}`, true, false},
		{"client error", 400, `{"message":"failed to get device token"}`, true, false},
		{"server error", 502, `bad gateway`, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			err := (&Bark{}).Send(context.Background(), Device{Key: secretKey, Server: srv.URL}, Message{Title: "t"})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v", err)
			}
			if err == nil {
				return
			}
			if Retryable(err) != tc.retryable {
				t.Errorf("retryable = %v, want %v", Retryable(err), tc.retryable)
			}
			if strings.Contains(err.Error(), secretKey) {
				t.Errorf("error leaks the device key: %v", err)
			}
		})
	}
}

func TestBarkNetworkErrorIsRetryableAndScrubbed(t *testing.T) {
	// nothing listens on this port
	err := (&Bark{}).Send(context.Background(), Device{Key: secretKey, Server: "http://127.0.0.1:1"}, Message{Title: "t"})
	if err == nil || !Retryable(err) {
		t.Fatalf("err = %v, want retryable network error", err)
	}
	if strings.Contains(err.Error(), secretKey) {
		t.Fatal("error leaks the device key")
	}
}
