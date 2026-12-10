package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestSystemInfo(t *testing.T) {
	rec := get(t, NewRouter(NewServer()), "/api/v1/system/info")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var info SystemInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.ApiVersion != 1 || info.Name == "" || info.Version == "" || !info.SetupRequired {
		t.Fatalf("unexpected info: %+v", info)
	}
}

func TestUnknownEndpointReturnsErrorBody(t *testing.T) {
	rec := get(t, NewRouter(NewServer()), "/api/v1/nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
	var body ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.Code != "not_found" {
		t.Fatalf("unexpected body %q (err %v)", rec.Body, err)
	}
}
