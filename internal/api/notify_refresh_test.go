package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

func TestWidgetRefreshEndpoint(t *testing.T) {
	env := newV1Env(t)
	pub, err := env.svc.Apps.Publish(context.Background(), service.PublishRequest{
		Name: "Demo", ID: "demo", Port: 5199, NoExpose: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := env.srv.Config.Handler

	// Without Bearer key (CLI / same-origin): succeeds.
	req := httptest.NewRequest(http.MethodPost, "/api/apps/demo/widgets/refresh", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh without bearer status = %d body=%s", rec.Code, rec.Body.String())
	}

	// With wrong Bearer key: 401 unauthorized.
	reqBad := httptest.NewRequest(http.MethodPost, "/api/apps/demo/widgets/refresh", nil)
	reqBad.Header.Set("Authorization", "Bearer wrong-key")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("refresh with wrong bearer status = %d body=%s", recBad.Code, recBad.Body.String())
	}

	// With valid Bearer notify_key (cross-origin allowed): 200 OK + CORS header.
	reqOK := httptest.NewRequest(http.MethodPost, "/api/apps/demo/widgets/refresh", nil)
	reqOK.Header.Set("Origin", "http://127.0.0.1:5199")
	reqOK.Header.Set("Authorization", "Bearer "+pub.NotifyKey)
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("refresh with valid bearer status = %d body=%s", recOK.Code, recOK.Body.String())
	}
	if recOK.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("missing CORS header: %q", recOK.Header().Get("Access-Control-Allow-Origin"))
	}

	// Unknown app -> 404 not_found.
	reqMiss := httptest.NewRequest(http.MethodPost, "/api/apps/missing/widgets/refresh", nil)
	recMiss := httptest.NewRecorder()
	h.ServeHTTP(recMiss, reqMiss)
	if recMiss.Code != http.StatusNotFound || errCode(t, recMiss.Body.Bytes()) != "not_found" {
		t.Fatalf("missing app status = %d body=%s", recMiss.Code, recMiss.Body.String())
	}
}
