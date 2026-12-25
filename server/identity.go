package main

import (
	"context"
	"net/http"
)

type identityKey struct{}

// singleUserID is the identity injected by the pass-through auth middleware.
// Vela v1 has no login; when auth arrives this middleware will resolve the
// real user and the handlers already read the ID from context.
const singleUserID int64 = 1

// withIdentity reserves the auth middleware slot: it attaches the current
// user ID to every request context (pass-through identity for now).
func withIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), identityKey{}, singleUserID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// userIDFromContext returns the identity attached by withIdentity (0 if none).
func userIDFromContext(ctx context.Context) int64 {
	id, _ := ctx.Value(identityKey{}).(int64)
	return id
}
