package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"brewjenkins/go-ai-insight-advisor/internal/config"

	"github.com/gin-gonic/gin"
)

type rateCounterStub struct {
	counts map[string]int64
	err    error
}

func (s *rateCounterStub) Increment(_ context.Context, key string, _ time.Duration) (int64, error) {
	if s.err != nil {
		return 0, s.err
	}
	s.counts[key]++
	return s.counts[key], nil
}

func TestNewRouterHealthz(t *testing.T) {
	cfg := config.NewConfig()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	r := NewRouter(cfg, nil, nil, logger)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want %d", rec.Code, http.StatusOK)
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("GET /healthz missing X-Request-ID header")
	}
}

func TestNewRouterUnknownRoute(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(config.NewConfig(), nil, nil, logger)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /missing status = %d, want %d", rec.Code, http.StatusNotFound)
	}

	var body struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("GET /missing response is not JSON: %v", err)
	}
	if body.Error != "route not found" {
		t.Fatalf("GET /missing error = %q, want %q", body.Error, "route not found")
	}
}

func TestNewRouterReadyzNilDB(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(config.NewConfig(), nil, nil, logger)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}

	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("GET /readyz response is not JSON: %v", err)
	}
	if body.Status != "not_ready" {
		t.Fatalf("GET /readyz status body = %q, want %q", body.Status, "not_ready")
	}
}

func TestNewRouterEmployeesProtected(t *testing.T) {
	cfg := config.NewConfig()
	cfg.JWT.Secret = "test-secret"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(cfg, nil, nil, logger)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/employees/1", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /employees/1 status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestNewRouterLogoutRequiresBearer(t *testing.T) {
	cfg := config.NewConfig()
	cfg.JWT.Secret = "test-secret"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(cfg, nil, nil, logger)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/auth/logout", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /auth/logout without bearer status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestRateLimitMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("enforces per-IP limit", func(t *testing.T) {
		counter := &rateCounterStub{counts: map[string]int64{}}
		r := gin.New()
		r.POST("/auth/login", RateLimitMiddleware(counter, 2, time.Minute, nil), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})

		for i := range 2 {
			req := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
			req.RemoteAddr = "192.0.2.10:1234"
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("request %d status = %d, want 200", i+1, rec.Code)
			}
		}

		blockedReq := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
		blockedReq.RemoteAddr = "192.0.2.10:1234"
		blockedRec := httptest.NewRecorder()
		r.ServeHTTP(blockedRec, blockedReq)
		if blockedRec.Code != http.StatusTooManyRequests {
			t.Fatalf("3rd request status = %d, want 429", blockedRec.Code)
		}

		otherIPReq := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
		otherIPReq.RemoteAddr = "192.0.2.20:1234"
		otherIPRec := httptest.NewRecorder()
		r.ServeHTTP(otherIPRec, otherIPReq)
		if otherIPRec.Code != http.StatusOK {
			t.Fatalf("other IP request status = %d, want 200", otherIPRec.Code)
		}
	})

	t.Run("skips when counter is nil", func(t *testing.T) {
		r := gin.New()
		r.POST("/auth/login", RateLimitMiddleware(nil, 2, time.Minute, nil), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/auth/login", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("nil counter status = %d, want 200", rec.Code)
		}
	})

	t.Run("fails open on counter error", func(t *testing.T) {
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		counter := &rateCounterStub{err: errors.New("redis unavailable")}
		r := gin.New()
		r.POST("/auth/login", RateLimitMiddleware(counter, 2, time.Minute, logger), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/auth/login", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("counter error status = %d, want 200", rec.Code)
		}
	})
}
