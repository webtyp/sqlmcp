package sqlmcp

import (
	"strings"
	"testing"

	"webtyp.com/context"
	"webtyp.com/ddl"
	"webtyp.com/mcp"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/storage"
)

func TestDaemonProvider_Tools(t *testing.T) {
	p := NewDaemonProvider(nil)
	tools := p.Tools()
	if len(tools) != 4 {
		t.Errorf("expected 4 tools, got %d", len(tools))
	}

	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.Name] = true
	}

	for _, name := range []string{"db_schema", "db_query", "db_exec", "db_export_schema"} {
		if !names[name] {
			t.Errorf("missing tool %s", name)
		}
	}
}

func TestDaemonProvider_NoDB(t *testing.T) {
	p := NewDaemonProvider(nil)
	ctx := context.Background()

	for _, tool := range p.Tools() {
		_, err := tool.Execute(ctx, mcp.Request{})
		if err == nil || !strings.Contains(err.Error(), "no database configured") {
			t.Errorf("tool %s: expected 'no database configured' error, got %v", tool.Name, err)
		}
	}
}

// mockConn implements storage.Conn + ddl.SchemaInspector for the daemon provider tests.
type mockConn struct {
	table       string
	queryCalled bool
	execCalled  bool
}

func (m *mockConn) Exec(query string, args ...any) (storage.Result, error) {
	m.execCalled = true
	return storage.Affected(0), nil
}

func (m *mockConn) QueryRow(query string, args ...any) storage.Scanner {
	return &mockScanner{}
}

func (m *mockConn) Query(query string, args ...any) (storage.Rows, error) {
	m.queryCalled = true
	return &mockRows{}, nil
}

func (m *mockConn) Close() error { return nil }

func (m *mockConn) Compile(q storage.Query, mdl model.Model) (storage.Plan, error) {
	return storage.Plan{}, nil
}

func (m *mockConn) Tables() ([]string, error) {
	if m.table != "" {
		return []string{m.table}, nil
	}
	return []string{"users"}, nil
}

func (m *mockConn) Columns(table string) ([]ddl.ColumnInfo, error) {
	return []ddl.ColumnInfo{{Name: "id", Type: "INTEGER", PK: true}}, nil
}

func (*mockConn) Indexes(string) ([]string, error) { return nil, nil }

type mockScanner struct{}

func (m *mockScanner) Scan(dest ...any) error { return nil }

type mockRows struct{}

func (m *mockRows) Columns() ([]string, error) { return []string{"col1"}, nil }
func (m *mockRows) Next() bool                 { return false }
func (m *mockRows) Scan(dest ...any) error     { return nil }
func (m *mockRows) Close() error               { return nil }
func (m *mockRows) Err() error                 { return nil }

func TestDaemonProvider_WithDB(t *testing.T) {
	conn := &mockConn{}
	db := orm.New(conn)
	active := true
	p := NewDaemonProvider(func(_ *context.Context) (*orm.DB, ExportFunc) {
		if !active {
			return nil, nil
		}
		return db, func() (string, error) { return "-- exported schema", nil }
	})

	ctx := context.Background()

	// Test db_query
	reqQuery := mcp.Request{Params: mcp.CallToolParams{Arguments: `{"SQL": "SELECT 1"}`}}
	_, err := p.Tools()[1].Execute(ctx, reqQuery)
	if err != nil {
		t.Errorf("db_query failed: %v", err)
	}
	if !conn.queryCalled {
		t.Errorf("db_query did not call conn.Query")
	}

	// Test db_exec
	reqExec := mcp.Request{Params: mcp.CallToolParams{Arguments: `{"SQL": "UPDATE x SET y=1"}`}}
	_, err = p.Tools()[2].Execute(ctx, reqExec)
	if err != nil {
		t.Errorf("db_exec failed: %v", err)
	}
	if !conn.execCalled {
		t.Errorf("db_exec did not call conn.Exec")
	}

	// Test db_schema
	_, err = p.Tools()[0].Execute(ctx, mcp.Request{})
	if err != nil {
		t.Errorf("db_schema failed: %v", err)
	}

	// Test db_export_schema
	_, err = p.Tools()[3].Execute(ctx, mcp.Request{})
	if err != nil {
		t.Errorf("db_export_schema failed: %v", err)
	}

	// When resolver returns nil DB, tools report "no database configured".
	active = false
	_, err = p.Tools()[1].Execute(ctx, reqQuery)
	if err == nil || !strings.Contains(err.Error(), "no database configured") {
		t.Errorf("expected error when resolver returns nil, got %v", err)
	}
}

func TestDaemonProvider_SessionIsolation(t *testing.T) {
	connA := &mockConn{table: "patients"}
	connB := &mockConn{table: "articles"}
	dbA := orm.New(connA)
	dbB := orm.New(connB)

	p := NewDaemonProvider(func(ctx *context.Context) (*orm.DB, ExportFunc) {
		switch ctx.Value(mcp.CtxKeySessionID) {
		case "agent-a":
			return dbA, func() (string, error) { return "CREATE TABLE patients;", nil }
		case "agent-b":
			return dbB, func() (string, error) { return "CREATE TABLE articles;", nil }
		default:
			return nil, nil
		}
	})

	ctxA := context.Background()
	ctxA.Set(mcp.CtxKeySessionID, "agent-a")
	ctxB := context.Background()
	ctxB.Set(mcp.CtxKeySessionID, "agent-b")

	resA, err := p.Tools()[0].Execute(ctxA, mcp.Request{})
	if err != nil || !strings.Contains(resA.Content, "patients") || strings.Contains(resA.Content, "articles") {
		t.Fatalf("agent-a db_schema = %v (%v), want patients only", resA, err)
	}
	resB, err := p.Tools()[0].Execute(ctxB, mcp.Request{})
	if err != nil || !strings.Contains(resB.Content, "articles") || strings.Contains(resB.Content, "patients") {
		t.Fatalf("agent-b db_schema = %v (%v), want articles only", resB, err)
	}
}
