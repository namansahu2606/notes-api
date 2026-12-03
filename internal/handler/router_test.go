package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/namansahu2606/notes-api/internal/model"
	"github.com/namansahu2606/notes-api/internal/service"
	"github.com/namansahu2606/notes-api/pkg/response"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"golang.org/x/crypto/bcrypt"
)

const (
	testSecret   = "test-secret-that-is-at-least-32-characters"
	testPassword = "correct-horse"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

type testEnv struct {
	router  *gin.Engine
	users   *fakeUserRepo
	notes   *fakeNoteRepo
	tokens  map[string]string
	refresh map[string]string
}

func newTestRouter(t *testing.T, configure ...func(*RouterConfig)) *testEnv {
	t.Helper()
	env := &testEnv{
		users:   newFakeUserRepo(),
		notes:   newFakeNoteRepo(),
		tokens:  map[string]string{},
		refresh: map[string]string{},
	}
	cfg := RouterConfig{
		Notes:           service.NewNoteService(env.notes),
		Auth:            service.NewAuthService(env.users, newFakeRefreshRepo(), testSecret, bcrypt.MinCost),
		Users:           service.NewUserService(env.users),
		GlobalRateLimit: 1000,
		LoginRateLimit:  1000,
	}
	for _, c := range configure {
		c(&cfg)
	}
	router, err := NewRouter(cfg)
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	env.router = router
	return env
}

func (e *testEnv) do(t *testing.T, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	return w
}

func (e *testEnv) signUp(t *testing.T, name, role string) {
	t.Helper()
	email := name + "@example.com"
	creds := `{"email":"` + email + `","password":"` + testPassword + `"}`
	if w := e.do(t, http.MethodPost, "/api/v1/auth/register", creds); w.Code != http.StatusCreated {
		t.Fatalf("register %s: %d %s", name, w.Code, w.Body)
	}
	if role != service.RoleUser {
		e.users.setRole(email, role)
	}
	w := e.do(t, http.MethodPost, "/api/v1/auth/login", creds)
	if w.Code != http.StatusOK {
		t.Fatalf("login %s: %d %s", name, w.Code, w.Body)
	}
	var res struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
	}
	decode(t, w, &res)
	e.tokens[name] = res.Token
	e.refresh[name] = res.RefreshToken
}

func (e *testEnv) bearer(name string) []string {
	return []string{"Authorization", "Bearer " + e.tokens[name]}
}

func decode(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
}

func newSeededEnv(t *testing.T) *testEnv {
	t.Helper()
	env := newTestRouter(t)
	env.signUp(t, "alice", service.RoleUser)
	env.signUp(t, "bob", service.RoleUser)
	env.signUp(t, "root", service.RoleAdmin)
	w := env.do(t, http.MethodPost, "/api/v1/notes", `{"title":"Alice's note","body":"private"}`, env.bearer("alice")...)
	if w.Code != http.StatusCreated {
		t.Fatalf("seed note: %d %s", w.Code, w.Body)
	}
	return env
}

func signed(t *testing.T, key string, sub string, exp time.Time) string {
	t.Helper()
	claims := service.Claims{Role: service.RoleUser, RegisteredClaims: jwt.RegisteredClaims{
		Subject:   sub,
		IssuedAt:  jwt.NewNumericDate(exp.Add(-service.TokenTTL)),
		ExpiresAt: jwt.NewNumericDate(exp),
	}}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEndpoints(t *testing.T) {
	type authFn func(t *testing.T, e *testEnv) []string
	as := func(name string) authFn {
		return func(t *testing.T, e *testEnv) []string { return e.bearer(name) }
	}
	header := func(value string) authFn {
		return func(t *testing.T, e *testEnv) []string { return []string{"Authorization", value} }
	}
	none := func(t *testing.T, e *testEnv) []string { return nil }
	refreshBody := func(t *testing.T, e *testEnv) string {
		return `{"refresh_token":"` + e.refresh["alice"] + `"}`
	}
	fixed := func(body string) func(*testing.T, *testEnv) string {
		return func(*testing.T, *testEnv) string { return body }
	}
	expired := func(t *testing.T, e *testEnv) []string {
		return []string{"Authorization", "Bearer " + signed(t, testSecret, "1", time.Now().Add(-time.Minute))}
	}
	forged := func(t *testing.T, e *testEnv) []string {
		return []string{"Authorization", "Bearer " + signed(t, "some-other-secret-with-32-characters!", "1", time.Now().Add(time.Hour))}
	}

	tests := []struct {
		name       string
		method     string
		path       string
		body       func(*testing.T, *testEnv) string
		auth       authFn
		wantStatus int
		wantCode   string
	}{
		{"register", "POST", "/api/v1/auth/register", fixed(`{"email":"new@example.com","password":"correct-horse"}`), none, 201, ""},
		{"register invalid email", "POST", "/api/v1/auth/register", fixed(`{"email":"nope","password":"correct-horse"}`), none, 400, "VALIDATION_FAILED"},
		{"register short password", "POST", "/api/v1/auth/register", fixed(`{"email":"new@example.com","password":"short"}`), none, 400, "VALIDATION_FAILED"},
		{"register invalid JSON", "POST", "/api/v1/auth/register", fixed(`{"email":`), none, 400, "INVALID_JSON"},
		{"register duplicate email", "POST", "/api/v1/auth/register", fixed(`{"email":"ALICE@example.com","password":"correct-horse"}`), none, 409, "EMAIL_TAKEN"},

		{"login", "POST", "/api/v1/auth/login", fixed(`{"email":"alice@example.com","password":"correct-horse"}`), none, 200, ""},
		{"login missing password", "POST", "/api/v1/auth/login", fixed(`{"email":"alice@example.com"}`), none, 400, "VALIDATION_FAILED"},
		{"login wrong password", "POST", "/api/v1/auth/login", fixed(`{"email":"alice@example.com","password":"wrong-horse"}`), none, 401, "INVALID_CREDENTIALS"},
		{"login unknown email", "POST", "/api/v1/auth/login", fixed(`{"email":"ghost@example.com","password":"correct-horse"}`), none, 401, "INVALID_CREDENTIALS"},

		{"refresh", "POST", "/api/v1/auth/refresh", refreshBody, none, 200, ""},
		{"refresh missing token", "POST", "/api/v1/auth/refresh", fixed(`{}`), none, 400, "VALIDATION_FAILED"},
		{"refresh unknown token", "POST", "/api/v1/auth/refresh", fixed(`{"refresh_token":"nope"}`), none, 401, "UNAUTHORIZED"},

		{"logout", "POST", "/api/v1/auth/logout", refreshBody, none, 204, ""},
		{"logout missing token", "POST", "/api/v1/auth/logout", fixed(`{}`), none, 400, "VALIDATION_FAILED"},
		{"logout invalid JSON", "POST", "/api/v1/auth/logout", fixed(`nope`), none, 400, "INVALID_JSON"},

		{"me", "GET", "/api/v1/auth/me", nil, as("alice"), 200, ""},
		{"me without token", "GET", "/api/v1/auth/me", nil, none, 401, "UNAUTHORIZED"},
		{"me with wrong scheme", "GET", "/api/v1/auth/me", nil, header("Token abc"), 401, "UNAUTHORIZED"},
		{"me with two spaces", "GET", "/api/v1/auth/me", nil, func(t *testing.T, e *testEnv) []string {
			return []string{"Authorization", "Bearer  " + e.tokens["alice"]}
		}, 401, "UNAUTHORIZED"},
		{"me with malformed token", "GET", "/api/v1/auth/me", nil, header("Bearer not.a.jwt"), 401, "UNAUTHORIZED"},
		{"me with expired token", "GET", "/api/v1/auth/me", nil, expired, 401, "UNAUTHORIZED"},
		{"me with forged token", "GET", "/api/v1/auth/me", nil, forged, 401, "UNAUTHORIZED"},
		{"me for a deleted user", "GET", "/api/v1/auth/me", nil, func(t *testing.T, e *testEnv) []string {
			return []string{"Authorization", "Bearer " + signed(t, testSecret, "99", time.Now().Add(time.Hour))}
		}, 401, "UNAUTHORIZED"},

		{"create note", "POST", "/api/v1/notes", fixed(`{"title":"New note","priority":"high"}`), as("bob"), 201, ""},
		{"create short title", "POST", "/api/v1/notes", fixed(`{"title":"x"}`), as("bob"), 400, "VALIDATION_FAILED"},
		{"create blank title", "POST", "/api/v1/notes", fixed(`{"title":"   "}`), as("bob"), 400, "VALIDATION_FAILED"},
		{"create bad priority", "POST", "/api/v1/notes", fixed(`{"title":"New note","priority":"urgent"}`), as("bob"), 400, "VALIDATION_FAILED"},
		{"create invalid JSON", "POST", "/api/v1/notes", fixed(`{"title":`), as("bob"), 400, "INVALID_JSON"},
		{"create without token", "POST", "/api/v1/notes", fixed(`{"title":"New note"}`), none, 401, "UNAUTHORIZED"},

		{"list notes", "GET", "/api/v1/notes?search=alice&sort=title", nil, as("alice"), 200, ""},
		{"list bad sort", "GET", "/api/v1/notes?sort=priority", nil, as("alice"), 400, "VALIDATION_FAILED"},
		{"list without token", "GET", "/api/v1/notes", nil, none, 401, "UNAUTHORIZED"},

		{"get note", "GET", "/api/v1/notes/1", nil, as("alice"), 200, ""},
		{"get invalid id", "GET", "/api/v1/notes/abc", nil, as("alice"), 400, "VALIDATION_FAILED"},
		{"get without token", "GET", "/api/v1/notes/1", nil, none, 401, "UNAUTHORIZED"},
		{"get someone else's note", "GET", "/api/v1/notes/1", nil, as("bob"), 403, "FORBIDDEN"},
		{"get missing note", "GET", "/api/v1/notes/99", nil, as("alice"), 404, "NOT_FOUND"},

		{"update note", "PUT", "/api/v1/notes/1", fixed(`{"title":"Changed","body":"new"}`), as("alice"), 200, ""},
		{"update invalid body", "PUT", "/api/v1/notes/1", fixed(`{"body":"no title"}`), as("alice"), 400, "VALIDATION_FAILED"},
		{"update invalid id", "PUT", "/api/v1/notes/-1", fixed(`{"title":"Changed"}`), as("alice"), 400, "VALIDATION_FAILED"},
		{"update without token", "PUT", "/api/v1/notes/1", fixed(`{"title":"Changed"}`), none, 401, "UNAUTHORIZED"},
		{"update someone else's note", "PUT", "/api/v1/notes/1", fixed(`{"title":"Changed"}`), as("bob"), 403, "FORBIDDEN"},
		{"update missing note", "PUT", "/api/v1/notes/99", fixed(`{"title":"Changed"}`), as("alice"), 404, "NOT_FOUND"},

		{"delete note", "DELETE", "/api/v1/notes/1", nil, as("alice"), 204, ""},
		{"admin deletes any note", "DELETE", "/api/v1/notes/1", nil, as("root"), 204, ""},
		{"delete invalid id", "DELETE", "/api/v1/notes/0", nil, as("alice"), 400, "VALIDATION_FAILED"},
		{"delete without token", "DELETE", "/api/v1/notes/1", nil, none, 401, "UNAUTHORIZED"},
		{"delete someone else's note", "DELETE", "/api/v1/notes/1", nil, as("bob"), 403, "FORBIDDEN"},
		{"delete missing note", "DELETE", "/api/v1/notes/99", nil, as("alice"), 404, "NOT_FOUND"},

		{"admin lists users", "GET", "/api/v1/admin/users", nil, as("root"), 200, ""},
		{"admin users without token", "GET", "/api/v1/admin/users", nil, none, 401, "UNAUTHORIZED"},
		{"admin users as normal user", "GET", "/api/v1/admin/users", nil, as("alice"), 403, "FORBIDDEN"},

		{"healthz", "GET", "/healthz", nil, none, 200, ""},
		{"readyz", "GET", "/readyz", nil, none, 200, ""},
		{"unknown route", "GET", "/api/v1/nope", nil, none, 404, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newSeededEnv(t)
			body := ""
			if tt.body != nil {
				body = tt.body(t, env)
			}

			w := env.do(t, tt.method, tt.path, body, tt.auth(t, env)...)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", w.Code, tt.wantStatus, w.Body)
			}
			if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
			if tt.wantCode != "" {
				var errRes response.ErrorResponse
				decode(t, w, &errRes)
				if errRes.Code != tt.wantCode || errRes.Message == "" {
					t.Errorf("error = %+v, want code %q with a message", errRes, tt.wantCode)
				}
			}
		})
	}
}

func TestNoteResponsesAndOwnership(t *testing.T) {
	env := newSeededEnv(t)

	w := env.do(t, "POST", "/api/v1/notes", `{"title":"Bob's note","user_id":1}`, env.bearer("bob")...)
	var created model.Note
	decode(t, w, &created)
	if created.UserID == 1 || created.Priority != "medium" {
		t.Errorf("created = %+v; owner must come from the token and priority default to medium", created)
	}

	w = env.do(t, "GET", "/api/v1/notes", "", env.bearer("bob")...)
	var list []model.Note
	decode(t, w, &list)
	if len(list) != 1 || list[0].ID != created.ID {
		t.Errorf("bob's list = %+v, want only his own note", list)
	}

	env.do(t, "PUT", "/api/v1/notes/1", `{"title":"Hacked"}`, env.bearer("bob")...)
	w = env.do(t, "GET", "/api/v1/notes/1", "", env.bearer("alice")...)
	var note model.Note
	decode(t, w, &note)
	if note.Title != "Alice's note" {
		t.Errorf("title after forbidden update = %q", note.Title)
	}

	w = env.do(t, "GET", "/api/v1/auth/me", "", env.bearer("alice")...)
	if strings.Contains(w.Body.String(), "password") || strings.Contains(w.Body.String(), "$2a$") {
		t.Errorf("/auth/me leaks the password hash: %s", w.Body)
	}
}

func TestLoginResponse(t *testing.T) {
	env := newSeededEnv(t)
	w := env.do(t, "POST", "/api/v1/auth/login", `{"email":"alice@example.com","password":"correct-horse"}`)
	var res map[string]any
	decode(t, w, &res)
	if res["token_type"] != "Bearer" || res["expires_in"] != float64(900) || res["token"] == "" || res["refresh_token"] == "" {
		t.Errorf("login response = %v", res)
	}
}

func TestRefreshTokenWorksOnce(t *testing.T) {
	env := newSeededEnv(t)
	body := `{"refresh_token":"` + env.refresh["alice"] + `"}`

	if w := env.do(t, "POST", "/api/v1/auth/refresh", body); w.Code != http.StatusOK {
		t.Fatalf("first refresh = %d", w.Code)
	}
	if w := env.do(t, "POST", "/api/v1/auth/refresh", body); w.Code != http.StatusUnauthorized {
		t.Errorf("reused refresh = %d, want 401", w.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	env := newTestRouter(t, func(c *RouterConfig) { c.LoginRateLimit = 5 })
	body := `{"email":"ghost@example.com","password":"wrong-horse"}`
	for i := 1; i <= 5; i++ {
		if w := env.do(t, "POST", "/api/v1/auth/login", body); w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d = %d, want 401", i, w.Code)
		}
	}
	w := env.do(t, "POST", "/api/v1/auth/login", body, "X-Forwarded-For", "203.0.113.9")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("sixth attempt = %d, want 429", w.Code)
	}
	if secs, err := strconv.Atoi(w.Header().Get("Retry-After")); err != nil || secs < 1 || secs > 60 {
		t.Errorf("Retry-After = %q, want 1-60 seconds", w.Header().Get("Retry-After"))
	}
	var errRes response.ErrorResponse
	decode(t, w, &errRes)
	if errRes.Code != "RATE_LIMITED" {
		t.Errorf("code = %q, want RATE_LIMITED", errRes.Code)
	}
	if w := env.do(t, "GET", "/api/v1/notes", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("other routes limited too: %d", w.Code)
	}
}

func TestGlobalRateLimit(t *testing.T) {
	env := newTestRouter(t, func(c *RouterConfig) { c.GlobalRateLimit = 3 })
	for i := 1; i <= 3; i++ {
		if w := env.do(t, "GET", "/api/v1/notes", ""); w.Code != http.StatusUnauthorized {
			t.Fatalf("request %d = %d, want 401", i, w.Code)
		}
	}
	if w := env.do(t, "GET", "/api/v1/notes", ""); w.Code != http.StatusTooManyRequests {
		t.Errorf("fourth request = %d, want 429", w.Code)
	}
	for _, probe := range []string{"/healthz", "/readyz"} {
		if w := env.do(t, "GET", probe, ""); w.Code != http.StatusOK {
			t.Errorf("%s = %d after the limit, want 200: probes are not rate limited", probe, w.Code)
		}
	}
}

func TestRateLimiterSlidingWindow(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	l := NewRateLimiter(2, time.Minute)
	l.now = func() time.Time { return now }

	allow := func(key string) bool {
		ok, _ := l.Allow(key)
		return ok
	}
	if !allow("a") || !allow("a") {
		t.Fatal("first two requests should pass")
	}
	if ok, wait := l.Allow("a"); ok || wait != time.Minute {
		t.Errorf("third request: ok=%v wait=%v, want blocked for 1m", ok, wait)
	}
	if !allow("b") {
		t.Error("another IP should have its own limit")
	}
	now = now.Add(time.Minute + time.Second)
	if !allow("a") {
		t.Error("request after the window should pass")
	}
	if _, ok := l.hits["b"]; ok {
		t.Error("expired keys should be swept")
	}
}

func TestCORS(t *testing.T) {
	env := newTestRouter(t, func(c *RouterConfig) {
		c.CORSAllowedOrigins = []string{"http://localhost:3000"}
	})
	preflight := func(origin string) *httptest.ResponseRecorder {
		return env.do(t, http.MethodOptions, "/api/v1/notes", "",
			"Origin", origin, "Access-Control-Request-Method", "GET", "Access-Control-Request-Headers", "authorization")
	}

	w := preflight("http://localhost:3000")
	if w.Code != http.StatusNoContent {
		t.Errorf("allowed preflight = %d, want 204", w.Code)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" ||
		w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("allowed preflight headers = %v", w.Header())
	}

	for _, origin := range []string{"https://evil.example", "http://localhost:4000"} {
		w := preflight(origin)
		for k := range w.Header() {
			if strings.HasPrefix(k, "Access-Control-") {
				t.Errorf("origin %s got CORS header %s", origin, k)
			}
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	env := newTestRouter(t)
	w := env.do(t, http.MethodHead, "/healthz", "")
	want := map[string]string{
		"X-Content-Type-Options":     "nosniff",
		"X-Frame-Options":            "DENY",
		"Content-Security-Policy":    "default-src 'none'; frame-ancestors 'none'",
		"Referrer-Policy":            "no-referrer",
		"Strict-Transport-Security":  "max-age=31536000; includeSubDomains",
		"Cross-Origin-Opener-Policy": "same-origin",
		"Cache-Control":              "no-store",
	}
	if w.Code != http.StatusOK {
		t.Fatalf("HEAD /healthz = %d", w.Code)
	}
	for k, v := range want {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestUnexpectedErrorsAreHidden(t *testing.T) {
	env := newSeededEnv(t)
	env.notes.listErr = errors.New("pq: connection refused to 10.0.0.5")

	w := env.do(t, "GET", "/api/v1/notes", "", env.bearer("alice")...)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if strings.Contains(w.Body.String(), "10.0.0.5") {
		t.Errorf("internal error leaked: %s", w.Body)
	}
}

func TestRecoveryReturnsJSON(t *testing.T) {
	r := gin.New()
	r.Use(Recovery(zap.NewNop()))
	r.GET("/boom", func(*gin.Context) { panic("secret detail") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/boom", nil))

	var errRes response.ErrorResponse
	decode(t, w, &errRes)
	if w.Code != http.StatusInternalServerError || errRes.Code != "INTERNAL" || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("panic response = %d %s", w.Code, w.Body)
	}
}

func TestInvalidTrustedProxy(t *testing.T) {
	_, err := NewRouter(RouterConfig{TrustedProxies: []string{"not-an-ip"}, GlobalRateLimit: 1, LoginRateLimit: 1})
	if err == nil {
		t.Error("NewRouter accepted an invalid trusted proxy")
	}
}

func TestRequestIDAndRequestLog(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	env := newTestRouter(t, func(c *RouterConfig) { c.Logger = zap.New(core) })
	env.signUp(t, "alice", service.RoleUser)
	logs.TakeAll()

	w := env.do(t, "GET", "/api/v1/notes?search=secret", "", env.bearer("alice")...)
	id := w.Header().Get("X-Request-ID")
	if len(id) != 32 {
		t.Fatalf("X-Request-ID = %q, want a generated 32-character id", id)
	}

	entries := logs.FilterMessage("request").AllUntimed()
	if len(entries) != 1 {
		t.Fatalf("got %d request log lines, want exactly 1", len(entries))
	}
	fields := entries[0].ContextMap()
	want := map[string]any{
		"request_id": id,
		"method":     "GET",
		"path":       "/api/v1/notes",
		"status":     int64(200),
		"user_id":    uint64(1),
	}
	for k, v := range want {
		if fields[k] != v {
			t.Errorf("log field %s = %#v, want %#v", k, fields[k], v)
		}
	}
	if _, ok := fields["latency"]; !ok {
		t.Error("log line has no latency")
	}
	if strings.Contains(fmt.Sprint(fields), "secret") || strings.Contains(fmt.Sprint(fields), env.tokens["alice"]) {
		t.Error("log line contains the query string or the token")
	}
	if entries[0].Level != zapcore.InfoLevel {
		t.Errorf("200 logged at %s, want info", entries[0].Level)
	}
}

func TestRequestLogLevels(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	env := newTestRouter(t, func(c *RouterConfig) { c.Logger = zap.New(core) })
	env.notes.listErr = errors.New("database is down")

	tests := []struct {
		path  string
		auth  bool
		level zapcore.Level
	}{
		{"/healthz", false, zapcore.DebugLevel},
		{"/api/v1/notes", false, zapcore.WarnLevel},
		{"/api/v1/notes", true, zapcore.ErrorLevel},
	}
	env.signUp(t, "alice", service.RoleUser)
	for _, tt := range tests {
		logs.TakeAll()
		var headers []string
		if tt.auth {
			headers = env.bearer("alice")
		}
		w := env.do(t, "GET", tt.path, "", headers...)
		entries := logs.FilterMessage("request").AllUntimed()
		if len(entries) != 1 || entries[0].Level != tt.level {
			t.Errorf("%s (%d) logged %v, want one line at %s", tt.path, w.Code, entries, tt.level)
		}
		if w.Code == http.StatusInternalServerError {
			errs := logs.FilterMessage("unexpected error").AllUntimed()
			if len(errs) != 1 || errs[0].ContextMap()["request_id"] != w.Header().Get("X-Request-ID") {
				t.Errorf("500 error log = %v, want one line with the same request_id", errs)
			}
		}
	}
}

func TestIncomingRequestID(t *testing.T) {
	env := newTestRouter(t)
	tests := []struct {
		incoming string
		keep     bool
	}{
		{"abc-123_DEF.9", true},
		{"has spaces in it", false},
		{strings.Repeat("a", 65), false},
		{"", false},
	}
	for _, tt := range tests {
		w := env.do(t, "GET", "/healthz", "", "X-Request-ID", tt.incoming)
		got := w.Header().Get("X-Request-ID")
		if (got == tt.incoming) != tt.keep || got == "" {
			t.Errorf("incoming %q -> %q, keep=%v", tt.incoming, got, tt.keep)
		}
	}
}

func TestReadyzWhenDatabaseIsDown(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	env := newTestRouter(t, func(c *RouterConfig) {
		c.Logger = zap.New(core)
		c.Ready = func(context.Context) error { return errors.New("dial tcp 127.0.0.1:5432: connection refused") }
	})

	w := env.do(t, "GET", "/readyz", "")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz = %d, want 503", w.Code)
	}
	if strings.Contains(w.Body.String(), "127.0.0.1") {
		t.Errorf("/readyz leaks the error: %s", w.Body)
	}
	if w := env.do(t, "GET", "/healthz", ""); w.Code != http.StatusOK {
		t.Errorf("/healthz = %d while the database is down, want 200", w.Code)
	}
	if logs.FilterMessage("readiness check failed").Len() != 1 {
		t.Error("failed readiness check was not logged")
	}
}
