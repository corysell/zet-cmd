package model

import (
	"database/sql/driver"
	"fmt"
	"time"
)

// Time wraps time.Time with custom SQL and JSON serialization using RFC 3339
// with millisecond precision.
type Time struct {
	T time.Time
}

// rfc3339Milli is like time.RFC3339Nano, but with millisecond precision, and
// fractional seconds do not have trailing zeros removed.
const rfc3339Milli = "2006-01-02T15:04:05.000Z07:00"

// Value satisfies driver.Valuer interface. A zero Time binds as NULL so
// inserts can fall back to the column default via coalesce.
func (t Time) Value() (driver.Value, error) {
	if t.T.IsZero() {
		return nil, nil
	}
	return t.T.UTC().Format(rfc3339Milli), nil
}

// MarshalJSON satisfies json.Marshaler interface.
func (t *Time) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf("\"%s\"", t.T.UTC().Format(rfc3339Milli))), nil
}

// Scan satisfies sql.Scanner interface.
func (t *Time) Scan(src any) error {
	if src == nil {
		return nil
	}

	s, ok := src.(string)
	if !ok {
		return fmt.Errorf("error scanning time, got %+v", src)
	}

	parsedT, err := time.Parse(rfc3339Milli, s)
	if err != nil {
		return err
	}

	t.T = parsedT.UTC()

	return nil
}
