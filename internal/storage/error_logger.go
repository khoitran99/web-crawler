package storage

import (
	"context"

	"github.com/web-crawler/internal/db"
	"github.com/web-crawler/internal/model"
)

// ErrorLogger implements model.ErrorLogger using PostgreSQL.
type ErrorLogger struct {
	querier *db.Querier
}

// NewErrorLogger creates an ErrorLogger backed by the given DB querier.
func NewErrorLogger(querier *db.Querier) *ErrorLogger {
	return &ErrorLogger{querier: querier}
}

// Log persists a crawl error to the error_logs table.
func (el *ErrorLogger) Log(ctx context.Context, u model.URL, errType string, statusCode int, message string) error {
	return el.querier.InsertErrorLog(ctx, u.Normalized, u.Host, errType, statusCode, message)
}
