package store

import (
	"database/sql"
	"encoding/json"
	"strings"
)

func jsonMarshalForTest(v any) ([]byte, error) {
	return json.Marshal(v)
}

func containsStr(s, sub string) bool {
	return strings.Contains(s, sub)
}

func openRawSQLiteForTest(path string) (*sql.DB, error) {
	return sql.Open("sqlite", path)
}
