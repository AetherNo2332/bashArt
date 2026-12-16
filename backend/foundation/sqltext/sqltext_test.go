package sqltext

import "testing"

func TestRebind(t *testing.T) {
	cases := []struct {
		name      string
		statement string
		dialect   string
		want      string
	}{
		{name: "postgres", statement: "SELECT 1 WHERE a = ? AND b = ?", dialect: "postgres", want: "SELECT 1 WHERE a = $1 AND b = $2"},
		{name: "sqlite keeps question marks", statement: "SELECT 1 WHERE a = ?", dialect: "sqlite", want: "SELECT 1 WHERE a = ?"},
		{name: "empty dialect keeps question marks", statement: "SELECT 1 WHERE a = ?", dialect: "", want: "SELECT 1 WHERE a = ?"},
		{name: "no placeholders", statement: "SELECT 1", dialect: "postgres", want: "SELECT 1"},
		{name: "empty statement", statement: "", dialect: "postgres", want: ""},
		{
			name:      "upsert keeps the conflict target intact",
			statement: "VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET a = excluded.a",
			dialect:   "postgres",
			want:      "VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET a = excluded.a",
		},
		{
			name:      "literal question mark is rewritten (lexical contract)",
			statement: "SELECT '?' AS literal",
			dialect:   "postgres",
			want:      "SELECT '$1' AS literal",
		},
		{name: "typed postgres constant", statement: "SELECT ?", dialect: string(Postgres), want: "SELECT $1"},
		{name: "typed sqlite constant", statement: "SELECT ?", dialect: string(SQLite), want: "SELECT ?"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Rebind(tc.statement, tc.dialect); got != tc.want {
				t.Fatalf("Rebind(%q, %q) = %q, want %q", tc.statement, tc.dialect, got, tc.want)
			}
		})
	}
}

func TestPlaceholders(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{-1, ""},
		{0, ""},
		{1, "?"},
		{3, "?, ?, ?"},
	}
	for _, tc := range cases {
		if got := Placeholders(tc.in); got != tc.want {
			t.Fatalf("Placeholders(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
