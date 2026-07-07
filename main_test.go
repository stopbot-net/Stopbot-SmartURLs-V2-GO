package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDirectRedirect(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("keyname"); got != "abc-123._x" {
			t.Fatalf("keyname = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"redirectTo": "https://example.com/landing",
			"jsResponse": false,
			"IPStatus":   map[string]int{"BlockAccess": 0},
		})
	}))
	defer api.Close()

	app := testApplication(api.URL)
	request := httptest.NewRequest(http.MethodGet, "/abc-123._x", nil)
	response := httptest.NewRecorder()
	app.routes().ServeHTTP(response, request)

	if response.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusFound)
	}
	if got := response.Header().Get("Location"); got != "https://example.com/landing" {
		t.Fatalf("Location = %q", got)
	}
}

func TestJavaScriptVerificationFlow(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("js") == "1" {
			if got := r.URL.Query().Get("keyname"); got != "safeKey" {
				t.Fatalf("keyname = %q", got)
			}
			if got := r.URL.Query().Get("code"); got != "verification-code-123" {
				t.Fatalf("code = %q", got)
			}
			if got := r.URL.Query().Get("uniqueCode"); got != "" {
				t.Fatalf("verification request must not contain uniqueCode, got %q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]int{"AddVisitorStatus": 1})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"redirectTo":  "https://example.com/verified",
			"jsResponse":  1,
			"uniqueCode":  "verification-code-123",
			"blockAccess": 0,
		})
	}))
	defer api.Close()

	app := testApplication(api.URL)

	pageRequest := httptest.NewRequest(http.MethodGet, "/safeKey", nil)
	pageResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(pageResponse, pageRequest)
	if pageResponse.Code != http.StatusOK {
		t.Fatalf("page status = %d", pageResponse.Code)
	}
	if !strings.Contains(pageResponse.Body.String(), "window.location.replace") {
		t.Fatal("halaman tidak memuat pemeriksaan JavaScript")
	}
	if !strings.Contains(pageResponse.Body.String(), "/rsc/rjs.json?token=") {
		t.Fatal("halaman tidak memuat token verification endpoint")
	}
	if strings.Contains(pageResponse.Body.String(), "?keyname=") {
		t.Fatal("halaman masih menggunakan keyname untuk verifikasi")
	}

	token := extractVerificationToken(t, pageResponse.Body.String())
	jsRequest := httptest.NewRequest(http.MethodGet, "/rsc/rjs.json?token="+token, nil)
	jsResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(jsResponse, jsRequest)
	if jsResponse.Code != http.StatusOK || !strings.Contains(jsResponse.Body.String(), `"stat":true`) {
		t.Fatalf("JS response = %d %s", jsResponse.Code, jsResponse.Body.String())
	}
}

func TestInvalidKeyDoesNotCallAPI(t *testing.T) {
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer api.Close()

	app := testApplication(api.URL)
	request := httptest.NewRequest(http.MethodGet, "/invalid/key", nil)
	response := httptest.NewRecorder()
	app.routes().ServeHTTP(response, request)

	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", response.Code)
	}
	if calls.Load() != 0 {
		t.Fatalf("API dipanggil %d kali", calls.Load())
	}
}

func TestForwardedURLIsSentToAPIWhenProxyHeadersAreTrusted(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("url"); got != "https://links.example.com/abc123?utm=test" {
			t.Fatalf("url = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"redirectTo":  "https://example.com/landing",
			"jsResponse":  false,
			"blockAccess": 0,
		})
	}))
	defer api.Close()

	app := testApplication(api.URL)
	app.cfg.trustProxyHeaders = true

	request := httptest.NewRequest(http.MethodGet, "/abc123?utm=test", nil)
	request.Host = "links.example.com"
	request.Header.Set("X-Forwarded-Proto", "https")
	response := httptest.NewRecorder()
	app.routes().ServeHTTP(response, request)

	if response.Code != http.StatusFound {
		t.Fatalf("status = %d", response.Code)
	}
}

func TestAPIRetryIsBounded(t *testing.T) {
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "temporary failure", http.StatusBadGateway)
	}))
	defer api.Close()

	app := testApplication(api.URL)
	request := httptest.NewRequest(http.MethodGet, "/retry", nil)
	response := httptest.NewRecorder()
	app.routes().ServeHTTP(response, request)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", response.Code)
	}
	if calls.Load() != 3 {
		t.Fatalf("API dipanggil %d kali, want 3", calls.Load())
	}
}

func testApplication(apiEndpoint string) *application {
	return &application{
		cfg: config{apiKey: "test-key", apiEndpoint: apiEndpoint, signingKey: "test-signing-key"},
		client: &http.Client{
			Timeout: time.Second,
		},
	}
}

func extractVerificationToken(t *testing.T, page string) string {
	t.Helper()
	matches := regexp.MustCompile(`encodeURIComponent\("([^"]+)"\)`).FindStringSubmatch(page)
	if len(matches) != 2 {
		t.Fatalf("verification token not found in page: %s", page)
	}
	return matches[1]
}
