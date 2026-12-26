package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"FinanceX/internal/store"
	"github.com/DataDog/dd-trace-go/v2/ddtrace/mocktracer"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/shopspring/decimal"
)

func TestMoney(t *testing.T) {
	for value, want := range map[string]bool{"0": false, "-1": false, "0.01": true, "10.001": false, "9999999999999999.99": true, "10000000000000000": false} {
		if validMoney(decimal.RequireFromString(value)) != want {
			t.Errorf("money %s", value)
		}
	}
	for _, raw := range []string{`1e2147483647`, `"1e-2147483647"`, `null`, `"1.001"`} {
		var m moneyInput
		if json.Unmarshal([]byte(raw), &m) == nil {
			t.Fatalf("accepted unbounded or invalid money: %s", raw)
		}
	}
}
func TestPolicyAndMetrics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, err := New(nil, Config{JWTSecret: strings.Repeat("s", 32), MetricsToken: "test-metrics"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		role, path, method string
		want               bool
	}{
		{"ROLE_USER", "/api/admin/stats", "GET", false},
		{"ROLE_ADMIN", "/api/admin/stats", "GET", true},
		{"ROLE_USER", "/api/transactions/1", "GET", true},
		{"ROLE_ADMIN", "/api/transactions/1", "GET", true},
		{"ROLE_USER", "/api/transactions/1", "PUT", true},
		{"ROLE_USER", "/api/reports/yearly/2025", "GET", true},
		{"ROLE_USER", "/api/nope", "GET", false},
	} {
		got, err := s.Policy.Enforce(tc.role, tc.path, tc.method)
		if err != nil || got != tc.want {
			t.Fatalf("policy %+v: %v %v", tc, got, err)
		}
	}
	r := s.Router()
	for _, tc := range []struct {
		path, token string
		status      int
	}{{"/healthz", "", 200}, {"/metrics", "", 401}, {"/metrics", "test-metrics", 200}, {"/api/transactions", "", 401}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", tc.path, nil)
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		r.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
	}
}

func TestPostgresAPI(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required; test uses a disposable schema")
	}
	db, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	schema := fmt.Sprintf("financex_test_%d", time.Now().UnixNano())
	if err = db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	if err = db.Exec("SET search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("t", 32)
	mt := mocktracer.Start()
	defer mt.Stop()
	if err = InstrumentDB(db); err != nil {
		t.Fatal(err)
	}
	s, err := New(db, Config{JWTSecret: secret, MetricsToken: "metrics", Tracing: true})
	if err != nil {
		t.Fatal(err)
	}
	r := s.Router()
	request := func(method, path, body, token string, status int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		r.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: want %d got %d %s", method, path, status, w.Code, w.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	register := func(name string) string {
		request("POST", "/api/auth/register", `{"username":"`+name+`@example.test","password":"long-password-123","fullName":"Test User","phoneNumber":"+919876543210"}`, "", 201)
		res := request("POST", "/api/auth/login", `{"username":"`+name+`@example.test","password":"long-password-123"}`, "", 200)
		return res["token"].(string)
	}
	a, b := register("alice"), register("bob")
	request("POST", "/api/auth/register", `{"username":"evil@example.test","password":"long-password-123","role":"ROLE_ADMIN"}`, "", 400)
	request("POST", "/api/auth/login", `{"username":"alice@example.test","password":"wrong"}`, "", 401)
	request("POST", "/api/auth/register", `{"username":"alice@example.test","password":"long-password-123","fullName":"A","phoneNumber":"+919876543210"}`, "", 409)
	request("GET", "/api/admin/stats", "", a, 403)
	request("POST", "/api/categories", `{"name":"Secret","type":"INCOME"}`, a, 201)
	request("POST", "/api/transactions", `{"amount":"100","date":"2025-01-01","category":"Secret"}`, b, 404)
	request("DELETE", "/api/categories/Secret", "", b, 404)
	first := request("POST", "/api/transactions", `{"amount":"100.10","date":"2025-01-01","category":"Secret","description":"x"}`, a, 201)
	detailPath := fmt.Sprintf("/api/transactions/%.0f", first["id"])
	detail := request("GET", detailPath, "", a, 200)
	if detail["id"] != first["id"] || detail["amount"] != "100.1" {
		t.Fatalf("transaction details: %+v", detail)
	}
	for _, tc := range []struct{ path, token, message string }{
		{detailPath, b, fmt.Sprintf("no transaction with id: %.0f found", first["id"])},
		{"/api/transactions/999999999", a, "no transaction with id: 999999999 found"},
	} {
		body := request("GET", tc.path, "", tc.token, 404)
		if body["code"] != float64(404) || body["message"] != tc.message || len(body) != 2 {
			t.Fatalf("transaction not-found response: %+v", body)
		}
	}
	path := fmt.Sprintf("/api/transactions/%.0f", first["id"])
	request("PUT", path, `{"amount":"5","date":"2025-01-02","category":"Food"}`, b, 404)
	request("DELETE", path, "", b, 404)
	request("PUT", path, `{"amount":"100.10","date":"2025-01-02","category":"Salary","description":""}`, a, 200)
	request("POST", "/api/transactions", `{"amount":"0.20","date":"2025-01-02","category":"Food"}`, a, 201)
	request("POST", "/api/transactions", `{"amount":"0.001","date":"2025-01-01","category":"Food"}`, a, 400)
	request("POST", "/api/transactions", `{"amount":"1","date":"9998-01-01","category":"Food"}`, a, 400)
	res := request("GET", "/api/reports/monthly/2025/1", "", a, 200)
	if res["netSaving"] != "99.90" && res["netSaving"] != "99.9" {
		t.Fatalf("net saving: %+v", res)
	}
	res = request("GET", "/api/reports/yearly/2025", "", b, 200)
	if res["netSaving"] != "0" {
		t.Fatalf("leaked totals: %+v", res)
	}
	request("GET", "/api/reports/monthly/2025/13", "", a, 400)
	res = request("GET", "/api/transactions?limit=1", "", a, 200)
	next := res["nextCursor"].(string)
	if next == "" {
		t.Fatal("missing cursor")
	}
	second := request("GET", "/api/transactions?limit=1&cursor="+next, "", a, 200)
	if second["nextCursor"] != "" {
		t.Fatal("unexpected extra page")
	}
	items := res["items"].([]any)
	items2 := second["items"].([]any)
	if items[0].(map[string]any)["id"] == items2[0].(map[string]any)["id"] {
		t.Fatal("pagination duplicated transaction")
	}
	request("GET", "/api/transactions?limit=201", "", a, 400)
	request("GET", "/api/transactions?cursor=bad", "", a, 400)
	request("POST", "/api/transactions", `{"amount":"20","date":"2025-02-01","category":"Salary"}`, a, 201)
	request("POST", "/api/transactions", `{"amount":"900","date":"2024-12-31","category":"Salary"}`, a, 201)
	res = request("GET", "/api/reports/yearly/2025", "", a, 200)
	if res["netSaving"] != "119.9" {
		t.Fatalf("year boundaries: %+v", res)
	}
	breakdown := res["breakdown"].([]any)
	if breakdown[len(breakdown)-1].(map[string]any)["runningNet"] != "119.9" {
		t.Fatalf("window result: %+v", breakdown)
	}
	goal := request("POST", "/api/goals", `{"goalName":"Savings","goalAmount":"500","targetDate":"2099-01-01"}`, a, 201)
	gp := fmt.Sprintf("/api/goals/%.0f", goal["id"])
	request("DELETE", gp, "", b, 404)
	request("PUT", gp, `{"goalName":"Updated","goalAmount":"600","targetDate":"2099-01-02"}`, a, 200)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/goals", nil)
	req.Header.Set("Authorization", "Bearer "+a)
	r.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Updated") {
		t.Fatalf("goals: %s", w.Body.String())
	}
	request("DELETE", gp, "", a, 204)
	expired := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "1", Issuer: "financex", Audience: jwt.ClaimStrings{"financex-api"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour))})
	signed, _ := expired.SignedString([]byte(secret))
	request("GET", "/api/transactions", "", signed, 401)
	wrong := jwt.NewWithClaims(jwt.SigningMethodHS384, jwt.RegisteredClaims{Subject: "1", Issuer: "financex", Audience: jwt.ClaimStrings{"financex-api"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))})
	signed, _ = wrong.SignedString([]byte(secret))
	request("GET", "/api/transactions", "", signed, 401)
	if err = db.Model(&User{}).Where("username=?", "alice@example.test").Update("role", "ROLE_ADMIN").Error; err != nil {
		t.Fatal(err)
	}
	request("GET", "/api/admin/stats", "", a, 200)
	request("DELETE", path, "", a, 204)
	var httpSpan, sqlChild bool
	for _, span := range mt.FinishedSpans() {
		if span.OperationName() == "http.request" {
			httpSpan = true
		}
		if span.OperationName() == "postgres.query" && span.ParentID() != 0 {
			sqlChild = true
		}
	}
	if !httpSpan || !sqlChild {
		t.Fatal("missing HTTP/database tracing relationship")
	}
}
