package database

import (
	"context"
	"errors"
	"strings"
	"testing"

	"brewjenkins/go-ai-insight-advisor/internal/config"
)

func TestOpenRedisCanceledContext(t *testing.T) {
	cfg := config.NewConfig().Redis
	cfg.Password = "sample-redis-password"

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	client, err := OpenRedis(ctx, cfg)
	if client != nil {
		defer client.Close()
		t.Fatal("expected no client when context is canceled")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if strings.Contains(err.Error(), cfg.Password) {
		t.Fatal("expected error without redis password")
	}
}
