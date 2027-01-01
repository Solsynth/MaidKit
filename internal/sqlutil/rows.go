// Package sqlutil holds small conversions and query helpers for MaidKit's
// SQLite stores. SQLite is dynamically typed, and Drift (the Flutter app)
// stores timestamps as Unix seconds, so values are normalized here rather
// than at every call site.
package sqlutil

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Queryer is satisfied by *sql.DB and *sql.Tx.
type Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Execer is satisfied by *sql.DB and *sql.Tx.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Row is one result row addressed by column name.
type Row struct {
	Values map[string]any
}

// Query runs a SELECT and returns rows keyed by column name.
func Query(ctx context.Context, q Queryer, query string, args ...any) ([]Row, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []Row
	for rows.Next() {
		cells := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for i := range cells {
			ptrs[i] = &cells[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(columns))
		for i, c := range columns {
			if _, exists := m[c]; !exists {
				m[c] = cells[i]
			}
		}
		out = append(out, Row{Values: m})
	}
	return out, rows.Err()
}

// QueryOne returns the first row, or nil when the query matched nothing.
func QueryOne(ctx context.Context, q Queryer, query string, args ...any) (Row, bool, error) {
	rows, err := Query(ctx, q, query, args...)
	if err != nil || len(rows) == 0 {
		return Row{}, false, err
	}
	return rows[0], true, nil
}

// Get returns the raw value of a column, or nil.
func (r Row) Get(name string) any {
	if r.Values == nil {
		return nil
	}
	return r.Values[name]
}

// AsInt64 converts a SQLite integer, float, bool or numeric text.
func AsInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case nil:
		return 0, false
	case int64:
		return x, true
	case int:
		return int64(x), true
	case uint64:
		return int64(x), true
	case float64:
		return int64(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		if err != nil {
			f, ferr := strconv.ParseFloat(strings.TrimSpace(x), 64)
			if ferr != nil {
				return 0, false
			}
			return int64(f), true
		}
		return n, true
	case []byte:
		return AsInt64(string(x))
	case time.Time:
		return x.Unix(), true
	default:
		return 0, false
	}
}

// AsFloat64 converts a SQLite number or numeric text.
func AsFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case nil:
		return 0, false
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	case []byte:
		return AsFloat64(string(x))
	default:
		return 0, false
	}
}

// AsString converts a SQLite text value, returning "" for NULL.
func AsString(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case string:
		return x, true
	case []byte:
		return string(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		if x {
			return "1", true
		}
		return "0", true
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano), true
	default:
		return fmt.Sprint(x), true
	}
}

// AsBool converts a SQLite boolean stored as an integer or text.
func AsBool(v any) (bool, bool) {
	if n, ok := AsInt64(v); ok {
		return n != 0, true
	}
	if s, ok := AsString(v); ok {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "true", "t", "yes", "1":
			return true, true
		case "false", "f", "no", "0", "":
			return false, true
		}
	}
	return false, false
}

// TimeFromSQL reads a timestamp stored either as Unix seconds/milliseconds
// (Drift's default) or as an ISO-8601 string.
func TimeFromSQL(v any) (time.Time, bool) {
	switch x := v.(type) {
	case nil:
		return time.Time{}, false
	case time.Time:
		return x.UTC(), true
	case int64:
		return unixTime(x), true
	case int:
		return unixTime(int64(x)), true
	case float64:
		return unixTime(int64(x)), true
	case []byte:
		return TimeFromSQL(string(x))
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return time.Time{}, false
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return unixTime(n), true
		}
		for _, layout := range []string{
			time.RFC3339Nano, time.RFC3339,
			"2006-01-02 15:04:05.999999999Z07:00",
			"2006-01-02 15:04:05.999999999",
			"2006-01-02 15:04:05",
		} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC(), true
			}
		}
	}
	return time.Time{}, false
}

func unixTime(n int64) time.Time {
	if n > 1e12 { // milliseconds
		return time.UnixMilli(n).UTC()
	}
	return time.Unix(n, 0).UTC()
}

// String returns a column's text, or "".
func (r Row) String(name string) string {
	s, _ := AsString(r.Get(name))
	return s
}

// StringPtr returns a column's nullable text.
func (r Row) StringPtr(name string) *string {
	if s, ok := AsString(r.Get(name)); ok {
		return &s
	}
	return nil
}

// Int returns a column's integer, or 0.
func (r Row) Int(name string) int64 {
	n, _ := AsInt64(r.Get(name))
	return n
}

// IntPtr returns a column's nullable integer.
func (r Row) IntPtr(name string) *int64 {
	if n, ok := AsInt64(r.Get(name)); ok {
		return &n
	}
	return nil
}

// Bool returns a column's boolean, or false.
func (r Row) Bool(name string) bool {
	b, _ := AsBool(r.Get(name))
	return b
}

// Float returns a column's float, or 0.
func (r Row) Float(name string) float64 {
	f, _ := AsFloat64(r.Get(name))
	return f
}

// Time returns a column's timestamp, or the zero time.
func (r Row) Time(name string) time.Time {
	t, _ := TimeFromSQL(r.Get(name))
	return t
}

// TimePtr returns a column's nullable timestamp.
func (r Row) TimePtr(name string) *time.Time {
	if t, ok := TimeFromSQL(r.Get(name)); ok {
		return &t
	}
	return nil
}

// NullString converts a nullable string pointer for SQL binding.
func NullString(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// NullStringValue converts a string to NULL when empty.
func NullStringValue(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// NullInt converts a nullable integer pointer for SQL binding.
func NullInt(n *int64) any {
	if n == nil {
		return nil
	}
	return *n
}

// NullTime binds a timestamp as Unix seconds or NULL.
func NullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Unix()
}

// Time binds a non-null timestamp as Unix seconds.
func TimeValue(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Unix()
}

// BoolInt binds a boolean as 0/1.
func BoolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
