package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/casbin/casbin/v2"
	"github.com/casbin/casbin/v2/model"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/time/rate"
	"gorm.io/gorm"
)

type Config struct {
	JWTSecret    string
	MetricsToken string
	Tracing      bool
}
type Server struct {
	DB       *gorm.DB
	Config   Config
	Policy   *casbin.Enforcer
	Registry *prometheus.Registry
}

const policyModel = `[request_definition]
r = sub, obj, act
[policy_definition]
p = sub, obj, act
[role_definition]
g = _, _
[policy_effect]
e = some(where (p.eft == allow))
[matchers]
m = g(r.sub, p.sub) && keyMatch2(r.obj, p.obj) && regexMatch(r.act, p.act)`

func New(db *gorm.DB, cfg Config) (*Server, error) {
	if len(cfg.JWTSecret) < 32 {
		return nil, errors.New("JWT_SECRET must contain at least 32 bytes")
	}
	m, err := model.NewModelFromString(policyModel)
	if err != nil {
		return nil, err
	}
	e, err := casbin.NewEnforcer(m)
	if err != nil {
		return nil, err
	}
	for _, path := range []string{"/api/categories", "/api/categories/:name", "/api/transactions", "/api/transactions/:id", "/api/goals", "/api/goals/:id", "/api/reports/monthly/:year/:month", "/api/reports/yearly/:year"} {
		if _, err = e.AddPolicy("ROLE_USER", path, "^(GET|POST|PUT|DELETE)$"); err != nil {
			return nil, err
		}
	}
	if _, err = e.AddGroupingPolicy("ROLE_ADMIN", "ROLE_USER"); err != nil {
		return nil, err
	}
	if _, err = e.AddPolicy("ROLE_ADMIN", "/api/admin/stats", "^GET$"); err != nil {
		return nil, err
	}
	return &Server{db, cfg, e, prometheus.NewRegistry()}, nil
}

func (s *Server) Router() *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())
	count := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "financex_http_requests_total", Help: "HTTP requests by bounded route template."}, []string{"method", "route", "status"})
	latency := prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "financex_http_request_duration_seconds", Help: "HTTP request latency.", Buckets: []float64{.005, .01, .025, .05, .1, .142, .21, .38, .5, 1, 2, 5}}, []string{"method", "route"})
	s.Registry.MustRegister(count, latency, prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}))
	r.Use(func(c *gin.Context) {
		started := time.Now()
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		c.Next()
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		method := c.Request.Method
		if method != "GET" && method != "POST" && method != "PUT" && method != "DELETE" && method != "PATCH" && method != "OPTIONS" && method != "HEAD" {
			method = "OTHER"
		}
		if route != "/metrics" && route != "/healthz" && route != "/readyz" {
			count.WithLabelValues(method, route, strconv.Itoa(c.Writer.Status())).Inc()
			latency.WithLabelValues(method, route).Observe(time.Since(started).Seconds())
		}
	})
	if s.Config.Tracing {
		r.Use(traceHTTP())
	}
	r.GET("/healthz", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
	r.GET("/readyz", func(c *gin.Context) {
		db, err := s.DB.DB()
		if err == nil {
			err = db.PingContext(c.Request.Context())
		}
		if err != nil {
			fail(c, 503, "database unavailable")
			return
		}
		c.JSON(200, gin.H{"status": "ready"})
	})
	r.GET("/metrics", s.metricsAuth(), gin.WrapH(promhttp.HandlerFor(s.Registry, promhttp.HandlerOpts{})))
	r.GET("/api/auth/check", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
	// Bound bcrypt work per instance. Deploy an IP/account limiter at the gateway too.
	limiter := rate.NewLimiter(5, 20)
	limitAuth := func(c *gin.Context) {
		if !limiter.Allow() {
			c.Header("Retry-After", "1")
			fail(c, 429, "authentication rate exceeded")
			return
		}
		c.Next()
	}
	r.POST("/api/auth/register", limitAuth, s.register)
	r.POST("/api/auth/signup", limitAuth, s.register)
	r.POST("/api/auth/login", limitAuth, s.login)
	a := r.Group("/api", s.authenticate(), s.authorize())
	a.GET("/categories", s.categories)
	a.POST("/categories", s.createCategory)
	a.DELETE("/categories/:name", s.deleteCategory)
	a.GET("/transactions", s.transactions)
	a.GET("/transactions/filter", s.transactions)
	a.GET("/transactions/check", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
	a.POST("/transactions", s.saveTransaction)
	a.PUT("/transactions/:id", s.saveTransaction)
	a.DELETE("/transactions/:id", s.deleteTransaction)
	a.GET("/goals", s.goals)
	a.POST("/goals", s.saveGoal)
	a.PUT("/goals/:id", s.saveGoal)
	a.DELETE("/goals/:id", s.deleteGoal)
	a.GET("/reports/monthly/:year/:month", s.report)
	a.GET("/reports/yearly/:year", s.report)
	a.GET("/admin/stats", s.stats)
	a.GET("/transactions/:id", s.getTransaction)
	return r
}
func (s *Server) db(c *gin.Context) *gorm.DB      { return s.DB.WithContext(c.Request.Context()) }
func fail(c *gin.Context, status int, msg string) { c.AbortWithStatusJSON(status, gin.H{"error": msg}) }
func dbError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		fail(c, 404, "resource not found")
	case errors.Is(err, gorm.ErrDuplicatedKey):
		fail(c, 409, "resource already exists")
	case errors.Is(err, gorm.ErrForeignKeyViolated):
		fail(c, 409, "resource is referenced or no longer available")
	default:
		slog.Error("database operation failed", "error", err)
		fail(c, 500, "internal server error")
	}
}
func bind(c *gin.Context, v any) bool {
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		fail(c, 400, "invalid JSON body or unknown field")
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		fail(c, 400, "expected one JSON object")
		return false
	}
	return true
}
func owner(c *gin.Context) int64 { return c.MustGet("user").(User).ID }
func pathID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		fail(c, 400, "invalid id")
		return 0, false
	}
	return id, true
}
func pageLimit(c *gin.Context) (int, bool) {
	n := 50
	if v := c.Query("limit"); v != "" {
		var err error
		n, err = strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			fail(c, 400, "limit must be between 1 and 200")
			return 0, false
		}
	}
	return n, true
}
func dateOnly(v string) (string, error) {
	d, err := time.Parse("2006-01-02", v)
	if err != nil {
		return "", err
	}
	return d.Format("2006-01-02"), nil
}
func today() string           { return time.Now().UTC().Format("2006-01-02") }
func validType(v string) bool { return v == "INCOME" || v == "EXPENSE" }
func clean(v string) string   { return strings.TrimSpace(v) }
