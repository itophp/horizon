//go:build integration && (taskeval || designeval)

package tests

import (
	"github.com/jackc/pgx/v5"
	"os"
	"strings"
	"testing"
)

func evalSchemaRemoved(t *testing.T, schema string) bool {
	if !strings.HasPrefix(schema, "iam_") {
		return false
	}
	conn, err := pgx.Connect(t.Context(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		return false
	}
	var removed bool
	err = conn.QueryRow(t.Context(), "SELECT NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname=$1)", schema).Scan(&removed)
	return conn.Close(t.Context()) == nil && err == nil && removed
}
