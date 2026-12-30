package ctxkey

import "context"

type clientIDKey struct{}

func SetClientID(ctx context.Context, clientID string) context.Context {
	return context.WithValue(ctx, clientIDKey{}, clientID)
}

func ClientID(ctx context.Context) string {
	value, _ := ctx.Value(clientIDKey{}).(string)
	return value
}
