package auth

import "context"

type ctxKey struct{}

func WithUser(ctx context.Context, user User) context.Context {
	return context.WithValue(ctx, ctxKey{}, user)
}

func FromContext(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(ctxKey{}).(User)
	return user, ok
}

type readOnlyKey struct{}

func WithReadOnly(ctx context.Context, user User) context.Context {
	return context.WithValue(WithUser(ctx, user), readOnlyKey{}, true)
}

func ReadOnly(ctx context.Context) bool {
	value, _ := ctx.Value(readOnlyKey{}).(bool)
	return value
}
