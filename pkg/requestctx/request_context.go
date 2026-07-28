package requestctx

import "context"

type requestIDContextKey struct{}
type databaseIDContextKey struct{}

// WithRequestID attaches an HTTP request correlation ID to a context.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDContextKey{}, id)
}

// RequestID returns the request correlation ID attached to a context.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDContextKey{}).(string)
	return id
}

// WithDatabaseID attaches a database identifier to a context.
func WithDatabaseID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, databaseIDContextKey{}, id)
}

// DatabaseID returns the database identifier attached to a context.
func DatabaseID(ctx context.Context) string {
	id, _ := ctx.Value(databaseIDContextKey{}).(string)
	return id
}
