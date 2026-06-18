package observability

import (
	"context"
	"testing"

	"ripple-as-a-service/internal/ports"

	"go.uber.org/fx"
)

func TestNopLogger(t *testing.T) {
	logger := NewNopLogger()

	logger.Info("info", ports.LogField{Key: "component", Value: "test"})
	logger.Warn("warn", ports.LogField{Key: "component", Value: "test"})
	logger.Error("error", ports.LogField{Key: "component", Value: "test"})
}

func TestNewLoggerWithFxLifecycle(t *testing.T) {
	var logger ports.Logger
	app := fx.New(
		fx.NopLogger,
		fx.Provide(NewLogger),
		fx.Populate(&logger),
	)

	ctx := context.Background()
	if err := app.Start(ctx); err != nil {
		t.Fatalf("start app: %v", err)
	}

	logger.Info("logger started", ports.LogField{Key: "component", Value: "test"})

	if err := app.Stop(ctx); err != nil {
		t.Fatalf("stop app: %v", err)
	}
}
