package observability

import (
	"context"

	"ripple-as-a-service/internal/ports"

	"go.uber.org/fx"
	"go.uber.org/zap"
)

type Logger struct {
	zap *zap.Logger
}

func NewLogger(lc fx.Lifecycle) (ports.Logger, *zap.Logger, error) {
	logger, err := zap.NewProduction()
	if err != nil {
		return nil, nil, err
	}
	lc.Append(fx.Hook{
		OnStop: func(context.Context) error {
			_ = logger.Sync()
			return nil
		},
	})
	return Logger{zap: logger}, logger, nil
}

func NewNopLogger() ports.Logger {
	return Logger{zap: zap.NewNop()}
}

func (l Logger) Info(message string, fields ...ports.LogField) {
	l.zap.Info(message, zapFields(fields)...)
}

func (l Logger) Warn(message string, fields ...ports.LogField) {
	l.zap.Warn(message, zapFields(fields)...)
}

func (l Logger) Error(message string, fields ...ports.LogField) {
	l.zap.Error(message, zapFields(fields)...)
}

func zapFields(fields []ports.LogField) []zap.Field {
	zapFields := make([]zap.Field, 0, len(fields))
	for _, field := range fields {
		zapFields = append(zapFields, zap.Any(field.Key, field.Value))
	}
	return zapFields
}
