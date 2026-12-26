// Copyright (c) 2026 Google LLC
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	"github.com/mattn/go-sqlite3"
)

const (
	readOnlyDriverName = "sqlite3_readonly"

	// SQLite C API action code for WITH RECURSIVE CTEs (not exported by go-sqlite3).
	sqliteRecursive = 33
)

func init() {
	sql.Register(readOnlyDriverName, &sqlite3.SQLiteDriver{
		ConnectHook: func(conn *sqlite3.SQLiteConn) error {
			if _, err := conn.Exec("PRAGMA query_only = ON", nil); err != nil {
				return fmt.Errorf("failed to enable query_only mode: %w", err)
			}
			conn.RegisterAuthorizer(readOnlyAuthorizer)
			return nil
		},
	})
}

// OpenInMemory opens an in-memory SQLite database pinned to a single connection
// so schema creation, population, read-only lockdown, and subsequent queries
// share the exact same SQLite connection.
func OpenInMemory() (*sql.DB, error) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("failed to open in-memory database: %w", err)
	}
	pinSingleConnection(db)
	return db, nil
}

// OpenReadOnly opens an existing SQLite database file with every connection
// locked down to read-only SELECT access via PRAGMA query_only and a
// default-deny SQLite authorizer.
func OpenReadOnly(dbFile string) (*sql.DB, error) {
	if dbFile != ":memory:" && !strings.HasPrefix(dbFile, "file:") {
		if _, err := os.Stat(dbFile); err != nil {
			return nil, fmt.Errorf("failed to access database %q: %w", dbFile, err)
		}
	}

	db, err := sql.Open(readOnlyDriverName, dbFile)
	if err != nil {
		return nil, fmt.Errorf("failed to open read-only database: %w", err)
	}
	pinSingleConnection(db)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to initialize read-only database: %w", err)
	}
	return db, nil
}

// LockDownReadOnly pins db to a single connection, enables PRAGMA query_only,
// and installs a default-deny SQLite authorizer that permits only read-only
// SELECT operations on main/temp and blocks ATTACH DATABASE, writes, DDL,
// dangerous PRAGMAs, and extension loading.
func LockDownReadOnly(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("database handle is nil")
	}
	pinSingleConnection(db)

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("failed to acquire database connection for lockdown: %w", err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
		return fmt.Errorf("failed to enable query_only mode: %w", err)
	}

	if err := conn.Raw(func(driverConn any) error {
		sc, ok := driverConn.(*sqlite3.SQLiteConn)
		if !ok {
			return fmt.Errorf("unexpected SQLite driver connection type %T", driverConn)
		}
		sc.RegisterAuthorizer(readOnlyAuthorizer)
		return nil
	}); err != nil {
		return fmt.Errorf("failed to register read-only authorizer: %w", err)
	}

	return nil
}

func pinSingleConnection(db *sql.DB) {
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)
}

func readOnlyAuthorizer(op int, arg1, arg2, dbName string) int {
	switch op {
	case sqlite3.SQLITE_SELECT, sqliteRecursive:
		return sqlite3.SQLITE_OK
	case sqlite3.SQLITE_READ:
		if dbName == "" || dbName == "main" || dbName == "temp" {
			return sqlite3.SQLITE_OK
		}
		return sqlite3.SQLITE_DENY
	case sqlite3.SQLITE_FUNCTION:
		switch strings.ToLower(arg2) {
		case "load_extension", "fts3_tokenizer", "readfile", "writefile", "edit":
			return sqlite3.SQLITE_DENY
		default:
			return sqlite3.SQLITE_OK
		}
	case sqlite3.SQLITE_PRAGMA:
		if strings.EqualFold(arg1, "table_info") && (dbName == "" || dbName == "main") {
			return sqlite3.SQLITE_OK
		}
		return sqlite3.SQLITE_DENY
	default:
		return sqlite3.SQLITE_DENY
	}
}
