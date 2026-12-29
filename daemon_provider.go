package sqlmcp

import (
	"webtyp.com/context"
	"webtyp.com/mcp"
	"webtyp.com/orm"
)

// DBResolver returns the database and DDL export function for the calling MCP
// session context (e.g. via ctx.Value(mcp.CtxKeySessionID)).
type DBResolver func(ctx *context.Context) (*orm.DB, ExportFunc)

// DaemonProvider implements mcp.ToolProvider for the MCP daemon.
// Tools are registered once at startup; each call resolves its database from
// the request context so concurrent MCP agents on different projects never collide.
type DaemonProvider struct {
	resolve DBResolver
}

// NewDaemonProvider creates a DaemonProvider that resolves the active database
// per request through resolve. A nil resolver behaves as "no database configured".
func NewDaemonProvider(resolve DBResolver) *DaemonProvider {
	return &DaemonProvider{resolve: resolve}
}

func (p *DaemonProvider) resolveFor(ctx *context.Context) (*orm.DB, ExportFunc) {
	if p == nil || p.resolve == nil {
		return nil, nil
	}
	return p.resolve(ctx)
}

// Tools returns db_schema, db_query, db_exec and db_export_schema — fixed schemas,
// resolving the live database per session on each call.
func (p *DaemonProvider) Tools() []mcp.Tool {
	return []mcp.Tool{
		p.schemaToolD(),
		p.queryToolD(),
		p.execToolD(),
		p.exportToolD(),
	}
}

func (p *DaemonProvider) schemaToolD() mcp.Tool {
	return mcp.Tool{
		Name:        "db_schema",
		Description: "List all tables and their columns with types and constraints. Use this first to understand the database structure before writing queries.",
		Resource:    "database",
		Action:      'r',
		Execute: func(ctx *context.Context, req mcp.Request) (*mcp.Result, error) {
			db, _ := p.resolveFor(ctx)
			return executeSchema(db, req)
		},
	}
}

func (p *DaemonProvider) exportToolD() mcp.Tool {
	return mcp.Tool{
		Name:        "db_export_schema",
		Description: "Export the full CREATE TABLE DDL for all synced tables as SQL text.",
		Resource:    "database",
		Action:      'r',
		Execute: func(ctx *context.Context, req mcp.Request) (*mcp.Result, error) {
			_, exportFn := p.resolveFor(ctx)
			return executeExportSchema(exportFn, req)
		},
	}
}

func (p *DaemonProvider) queryToolD() mcp.Tool {
	return mcp.Tool{
		Name:        "db_query",
		Description: "Execute a read-only SQL query (SELECT/WITH) and return the results as text. Use db_exec for INSERT, UPDATE, DELETE, or DDL.",
		InputSchema: mcp.SchemaOf(new(QueryArgs)),
		Resource:    "database",
		Action:      'r',
		Execute: func(ctx *context.Context, req mcp.Request) (*mcp.Result, error) {
			db, _ := p.resolveFor(ctx)
			return executeQuery(db, req)
		},
	}
}

func (p *DaemonProvider) execToolD() mcp.Tool {
	return mcp.Tool{
		Name:        "db_exec",
		Description: "Execute a SQL statement that modifies data or schema: INSERT, UPDATE, DELETE, CREATE TABLE, ALTER TABLE, DROP TABLE, etc.",
		InputSchema: mcp.SchemaOf(new(ExecArgs)),
		Resource:    "database",
		Action:      'u',
		Execute: func(ctx *context.Context, req mcp.Request) (*mcp.Result, error) {
			db, _ := p.resolveFor(ctx)
			return executeExec(db, req)
		},
	}
}
