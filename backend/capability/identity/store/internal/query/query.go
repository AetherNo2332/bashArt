// Package query holds the pure timestamp codec of the identity store.
// Placeholder rebinding and the boolean codec live in foundation/sqldb; this
// package keeps only the write-layout formatter, because the on-disk timestamp
// layout here is a load-bearing ordering invariant.
package query

import (
	"time"

	"bashart/backend/foundation/sqldb"
)

// Layout is the fixed-width UTC timestamp format. Fixed width means
// lexicographic order equals chronological order, so rows indexed or compared by
// created_at / expires_at / used_at stay correctly ordered even when two stamps
// fall in the same second.
//
// 特例（承重不变量，见迁移简报 §5）：写入必须保留这个定宽 3 位毫秒布局；
// 读取解析统一上收到 foundation/sqldb.ParseTimeText（兼容定宽 9 位/3 位毫秒
// 与可变宽 RFC3339Nano）。
const Layout = "2006-01-02T15:04:05.000Z"

// Time renders a timestamp for a TEXT column (zero time becomes the empty
// string, which the column stores as "").
func Time(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(Layout)
}

// NullableTime renders a timestamp for a nullable TEXT column: zero becomes SQL
// NULL, so absence is distinguishable from the zero instant.
func NullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(Layout)
}

// ParseTime reads a timestamp column back. Parsing is delegated to the shared
// foundation codec, which accepts both the fixed-width form written by Time and
// the variable-width RFC3339Nano rows of older data. An empty value is the zero
// time.
func ParseTime(raw string) (time.Time, error) {
	return sqldb.ParseTimeText(raw)
}
