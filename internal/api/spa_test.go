package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSPASubscriptionsFallback(t *testing.T) {
	handler := spaHandler()
	index := httptest.NewRecorder()
	handler.ServeHTTP(index, httptest.NewRequest(http.MethodGet, "/", nil))
	if index.Code != http.StatusOK {
		t.Fatalf("SPA index returned %d", index.Code)
	}

	for _, path := range []string{"/subscriptions", "/subscriptions/"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || response.Body.String() != index.Body.String() {
			t.Errorf("%s returned %d, want the SPA index", path, response.Code)
		}
	}

	for _, path := range []string{"/api", "/api/missing", "/sub", "/sub/missing"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusNotFound {
			t.Errorf("%s returned %d, want 404", path, response.Code)
		}
	}
}
