package main

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// Handler helpers. New handlers use these; old ones move over when a feature is touched.

// currentUser is the signed-in user the auth middleware stored on the request.
func currentUser(r *http.Request) authUser {
	return r.Context().Value(userContextKey).(authUser)
}

// pathDeviceID reads the {id} path value and answers 400 itself when it is not a UUID.
func pathDeviceID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return "", false
	}
	return id, true
}

// queryAll runs a query and collects one value per row. scan reads the current row.
func queryAll[T any](ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, scan func(pgx.Rows) (T, error), sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
