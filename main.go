package main

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAPIEndpoint = "https://api.stopbot.net/services/shorterlink"
	maxBodySize        = 1 << 20
)

//go:embed template/message.html
var assets embed.FS

type config struct {
	address           string
	apiKey            string
	apiEndpoint       string
	signingKey        string
	trustProxyHeaders bool
}

type application struct {
	cfg    config
	client *http.Client
}

type redirectResponse struct {
	RedirectTo  string    `json:"redirectTo"`
	JSResponse  boolValue `json:"jsResponse"`
	UniqueCode  string    `json:"uniqueCode"`
	BlockAccess int       `json:"blockAccess"`
	IPStatus    struct {
		BlockAccess int `json:"BlockAccess"`
	} `json:"IPStatus"`
}

type boolValue bool

type visitorResponse struct {
	AddVisitorStatus int `json:"AddVisitorStatus"`
}

type verificationToken struct {
	Keyname    string `json:"keyname"`
	UniqueCode string `json:"uniqueCode"`
	ExpiresAt  int64  `json:"expiresAt"`
}

func (value *boolValue) UnmarshalJSON(data []byte) error {
	switch strings.TrimSpace(string(data)) {
	case "true", "1", `"1"`, `"true"`:
		*value = true
		return nil
	case "false", "0", `"0"`, `"false"`, "null", `""`:
		*value = false
		return nil
	default:
		return fmt.Errorf("unsupported boolean value %s", data)
	}
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}

	app := &application{
		cfg: cfg,
		client: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}

	server := &http.Server{
		Addr:              cfg.address,
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("SmartURLs Go listening on %s", cfg.address)
	log.Fatal(server.ListenAndServe())
}

func loadConfig() (config, error) {
	if err := loadDotEnv(".env"); err != nil {
		return config{}, fmt.Errorf("load .env: %w", err)
	}

	cfg := config{
		address:           envOr("SMARTURLS_ADDR", ":8080"),
		apiKey:            strings.TrimSpace(os.Getenv("STOPBOT_API_KEY")),
		apiEndpoint:       envOr("STOPBOT_API_ENDPOINT", defaultAPIEndpoint),
		signingKey:        strings.TrimSpace(os.Getenv("SMARTURLS_SIGNING_KEY")),
		trustProxyHeaders: envBool("SMARTURLS_TRUST_PROXY_HEADERS", false),
	}
	if cfg.apiKey == "" {
		return config{}, errors.New("STOPBOT_API_KEY is required")
	}
	if cfg.signingKey == "" {
		cfg.signingKey = cfg.apiKey
	}
	parsed, err := url.Parse(cfg.apiEndpoint)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.RawQuery != "" {
		return config{}, errors.New("STOPBOT_API_ENDPOINT must be a valid HTTPS URL without a query string")
	}
	return cfg, nil
}

func loadDotEnv(filename string) error {
	file, err := os.Open(filename)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for lineNumber := 1; scanner.Scan(); lineNumber++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		name, value, found := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !found || name == "" {
			return fmt.Errorf("invalid entry on line %d", lineNumber)
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 {
			if value[0] == '"' && value[len(value)-1] == '"' {
				unquoted, err := strconv.Unquote(value)
				if err != nil {
					return fmt.Errorf("invalid quoted value on line %d: %w", lineNumber, err)
				}
				value = unquoted
			} else if value[0] == '\'' && value[len(value)-1] == '\'' {
				value = value[1 : len(value)-1]
			}
		}
		if _, exists := os.LookupEnv(name); !exists {
			if err := os.Setenv(name, value); err != nil {
				return fmt.Errorf("set %s: %w", name, err)
			}
		}
	}
	return scanner.Err()
}

func (app *application) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/rsc/rjs.json", app.handleJSResponse)
	mux.HandleFunc("/", app.handleRedirect)
	return securityHeaders(mux)
}

func (app *application) handleRedirect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		app.renderMessage(w, r, http.StatusMethodNotAllowed)
		return
	}

	key := strings.TrimPrefix(r.URL.Path, "/")
	if key == "" || key == "index" {
		app.renderMessage(w, r, http.StatusOK)
		return
	}
	if !validKey(key, 64, true) {
		app.renderMessage(w, r, http.StatusMethodNotAllowed)
		return
	}

	var result redirectResponse
	query := url.Values{
		"apikey":  {app.cfg.apiKey},
		"ip":      {app.clientIP(r)},
		"keyname": {key},
		"ua":      {r.UserAgent()},
		"url":     {app.currentURL(r)},
	}
	if err := app.getAPIJSON(r.Context(), query, &result); err != nil {
		log.Printf("redirect API gagal: %v", err)
		app.renderMessage(w, r, http.StatusServiceUnavailable)
		return
	}

	switch result.RedirectTo {
	case "STOPBOTNET 403":
		app.renderMessage(w, r, http.StatusForbidden)
	case "STOPBOTNET 404", "":
		app.renderMessage(w, r, http.StatusNotFound)
	case "SERVER NOT RESPOND":
		app.renderMessage(w, r, http.StatusServiceUnavailable)
	default:
		target, err := validateRedirect(result.RedirectTo)
		if err != nil {
			log.Printf("target redirect ditolak: %v", err)
			app.renderMessage(w, r, http.StatusBadGateway)
			return
		}
		if result.blockAccess() != 1 && bool(result.JSResponse) {
			if !validUniqueCode(result.UniqueCode) {
				log.Printf("API returned an invalid uniqueCode")
				app.renderMessage(w, r, http.StatusBadGateway)
				return
			}
			token, err := app.createVerificationToken(key, result.UniqueCode)
			if err != nil {
				log.Printf("failed to create verification token: %v", err)
				app.renderMessage(w, r, http.StatusBadGateway)
				return
			}
			app.renderJSCheck(w, r, token, target)
			return
		}
		http.Redirect(w, r, target, http.StatusFound)
	}
}

func (app *application) handleJSResponse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]bool{"stat": false})
		return
	}

	payload, err := app.verifyVerificationToken(r.URL.Query().Get("token"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]bool{"stat": false})
		return
	}

	var result visitorResponse
	query := url.Values{
		"apikey":  {app.cfg.apiKey},
		"ip":      {app.clientIP(r)},
		"keyname": {payload.Keyname},
		"code":    {payload.UniqueCode},
		"js":      {"1"},
	}
	if err := app.getAPIJSON(r.Context(), query, &result); err != nil {
		log.Printf("visitor API gagal: %v", err)
		w.WriteHeader(http.StatusBadGateway)
	}
	_ = json.NewEncoder(w).Encode(map[string]bool{"stat": result.AddVisitorStatus == 1})
}

func (app *application) getAPIJSON(ctx context.Context, query url.Values, destination any) error {
	endpoint := app.cfg.apiEndpoint + "?" + query.Encode()
	var lastErr error

	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Accept-Encoding", "identity")

		response, err := app.client.Do(req)
		if err == nil {
			err = decodeAPIResponse(response, destination)
		}
		if err == nil {
			return nil
		}
		lastErr = err

		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt < 3 {
			time.Sleep(time.Duration(attempt) * 150 * time.Millisecond)
		}
	}
	return fmt.Errorf("gagal setelah 3 percobaan: %w", lastErr)
}

func decodeAPIResponse(response *http.Response, destination any) error {
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxBodySize))
		return fmt.Errorf("API mengembalikan HTTP %d", response.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, maxBodySize))
	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("respons API bukan JSON valid: %w", err)
	}
	return nil
}

func (app *application) clientIP(r *http.Request) string {
	if app.cfg.trustProxyHeaders {
		if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); ip != nil {
			return ip.String()
		}
		if forwarded := strings.Split(r.Header.Get("X-Forwarded-For"), ","); len(forwarded) > 0 {
			if ip := net.ParseIP(strings.TrimSpace(forwarded[0])); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func (app *application) currentURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if app.cfg.trustProxyHeaders {
		if forwardedProto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))); forwardedProto == "http" || forwardedProto == "https" {
			scheme = forwardedProto
		}
		if cfVisitor := r.Header.Get("CF-Visitor"); strings.Contains(cfVisitor, `"scheme":"https"`) {
			scheme = "https"
		}
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host + r.URL.RequestURI()
}

func validKey(value string, maxLength int, extended bool) bool {
	if value == "" || len(value) > maxLength {
		return false
	}
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' {
			continue
		}
		if extended && (char == '.' || char == '_' || char == '-') {
			continue
		}
		return false
	}
	return true
}

func validUniqueCode(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '-' || char == '_' {
			continue
		}
		return false
	}
	return true
}

func (response redirectResponse) blockAccess() int {
	if response.BlockAccess != 0 {
		return response.BlockAccess
	}
	return response.IPStatus.BlockAccess
}

func validateRedirect(target string) (string, error) {
	parsed, err := url.Parse(target)
	if err != nil {
		return "", err
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("hanya URL HTTP/HTTPS absolut yang diperbolehkan")
	}
	return parsed.String(), nil
}

func (app *application) renderMessage(w http.ResponseWriter, r *http.Request, status int) {
	body, err := assets.ReadFile("template/message.html")
	if err != nil {
		http.Error(w, http.StatusText(status), status)
		return
	}

	host := displayHost(r.Host)
	head, description, contact := "[200]", "please contact administrator for more info.", "abuse@"+host
	switch status {
	case http.StatusForbidden:
		head, description, contact = "[403]", "You do not have permission to access this page.", "contact@"+host
	case http.StatusNotFound:
		head, description, contact = "[404]", "The file you are looking for was not found.", "contact@"+host
	case http.StatusMethodNotAllowed:
		head, description, contact = "[405]", "Method Not Allowed", "contact@"+host
	case http.StatusBadGateway:
		head, description, contact = "[502]", "The redirect service returned an invalid response.", "contact@"+host
	case http.StatusServiceUnavailable:
		head, description, contact = "[503]", "The redirect service is temporarily unavailable.", "contact@"+host
	}

	page := string(body)
	replacements := map[string]string{
		"{title}":   html.EscapeString(host),
		"{head}":    head,
		"{desc1}":   html.EscapeString(host),
		"{desc2}":   html.EscapeString(description),
		"{contact}": html.EscapeString(contact),
	}
	for old, replacement := range replacements {
		page = strings.ReplaceAll(page, old, replacement)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, page)
}

func (app *application) renderJSCheck(w http.ResponseWriter, r *http.Request, token, target string) {
	tokenJSON, _ := json.Marshal(token)
	targetJSON, _ := json.Marshal(target)
	host := html.EscapeString(displayHost(r.Host))

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><meta name="robots" content="noindex"><title>%s</title></head>
<body hidden>
<script>
(async () => {
  if (!navigator.cookieEnabled || navigator.webdriver) return;
  try {
    const response = await fetch("/rsc/rjs.json?token=" + encodeURIComponent(%s), {
      credentials: "same-origin",
      headers: {"Accept": "application/json"}
    });
    const data = await response.json();
    if (response.ok && data.stat === true) window.location.replace(%s);
  } catch (error) {
    console.error("Visitor verification failed", error);
  }
})();
</script>
</body>
</html>`, host, tokenJSON, targetJSON)
}

func (app *application) createVerificationToken(keyname, uniqueCode string) (string, error) {
	payload := verificationToken{
		Keyname:    keyname,
		UniqueCode: uniqueCode,
		ExpiresAt:  time.Now().Add(10 * time.Minute).Unix(),
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	payloadPart := base64.RawURLEncoding.EncodeToString(payloadJSON)
	signature := signValue(payloadPart, app.cfg.signingKey)
	return payloadPart + "." + signature, nil
}

func (app *application) verifyVerificationToken(token string) (verificationToken, error) {
	payloadPart, signature, ok := strings.Cut(token, ".")
	if !ok || payloadPart == "" || signature == "" {
		return verificationToken{}, errors.New("invalid token format")
	}
	expected := signValue(payloadPart, app.cfg.signingKey)
	if !hmac.Equal([]byte(signature), []byte(expected)) {
		return verificationToken{}, errors.New("invalid token signature")
	}
	payloadJSON, err := base64.RawURLEncoding.DecodeString(payloadPart)
	if err != nil {
		return verificationToken{}, err
	}
	var payload verificationToken
	if err := json.Unmarshal(payloadJSON, &payload); err != nil {
		return verificationToken{}, err
	}
	if time.Now().Unix() > payload.ExpiresAt {
		return verificationToken{}, errors.New("expired token")
	}
	if !validKey(payload.Keyname, 64, true) || !validUniqueCode(payload.UniqueCode) {
		return verificationToken{}, errors.New("invalid token payload")
	}
	return payload, nil
}

func signValue(value, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(value))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func displayHost(hostport string) string {
	host := hostport
	if parsed, _, err := net.SplitHostPort(hostport); err == nil {
		host = parsed
	}
	host = strings.Trim(host, "[]")
	if net.ParseIP(host) != nil {
		return host
	}
	var clean strings.Builder
	for _, char := range strings.ToLower(host) {
		if char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '.' || char == '-' {
			clean.WriteRune(char)
		}
	}
	if clean.Len() == 0 {
		return "localhost"
	}
	return clean.String()
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envBool(name string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}
