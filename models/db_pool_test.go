package models

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"fotstat/global/config"
)

// 요청마다 풀을 새로 만들지 않고, 요청이 끝나도(Close) 공유 풀을 닫지 않는지 본다.
func TestConnectionsShareOnePool(t *testing.T) {
	origType, origConn := config.Database.TypeString, config.Database.ConnectionString
	config.Database.TypeString = "mysql"
	config.Database.ConnectionString = "user:pass@tcp(127.0.0.1:1)/none?timeout=200ms"
	sharedDBMu.Lock()
	sharedDB = nil
	sharedDBMu.Unlock()
	t.Cleanup(func() {
		sharedDBMu.Lock()
		if sharedDB != nil {
			sharedDB.Close()
		}
		sharedDB = nil
		sharedDBMu.Unlock()
		config.Database.TypeString, config.Database.ConnectionString = origType, origConn
	})

	a := NewConnection()
	b := NewConnection()
	if a == nil || b == nil {
		t.Fatal("NewConnection returned nil")
	}
	if a.Conn != b.Conn {
		t.Fatal("connections must share one *sql.DB pool")
	}

	a.Close()

	// 풀이 닫혔다면 Ping 은 바로 sql: database is closed 를 돌려준다.
	// 닫히지 않았다면 (주소가 없으므로) 연결 오류가 난다.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := b.Conn.PingContext(ctx)
	if err == nil {
		t.Fatal("expected a connection error from the unreachable address")
	}
	if errors.Is(err, sql.ErrConnDone) || strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("Close must not close the shared pool: %v", err)
	}
}

func TestNewConnectionFailsFastWithoutDriver(t *testing.T) {
	origType := config.Database.TypeString
	config.Database.TypeString = "no-such-driver"
	sharedDBMu.Lock()
	sharedDB = nil
	sharedDBMu.Unlock()
	t.Cleanup(func() { config.Database.TypeString = origType })

	start := time.Now()
	if c := NewConnection(); c != nil {
		t.Fatal("expected nil connection for an unknown driver")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("NewConnection must not retry with sleeps, took %v", d)
	}
}

func TestNilConnectionIsSafe(t *testing.T) {
	var c *Connection
	if c.IsConnect() {
		t.Fatal("nil connection must not report connected")
	}
	c.Close() // 멈추지 않아야 한다
}

func TestCommitWithoutTransactionFails(t *testing.T) {
	c := &Connection{}
	if err := c.Commit(); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("Commit without Begin must return sql.ErrTxDone, got %v", err)
	}
	c.Rollback() // 트랜잭션이 없으면 아무 일도 하지 않는다
}

func TestBeginFailureReturnsError(t *testing.T) {
	db, err := sql.Open("mysql", "user:pass@tcp(127.0.0.1:1)/none")
	if err != nil {
		t.Fatal(err)
	}
	db.Close() // 닫힌 풀에서는 Begin 이 바로 실패한다
	c := &Connection{Conn: db}
	if err := c.Begin(); err == nil {
		t.Fatal("Begin on a closed pool must return an error")
	}
	if c.Transaction {
		t.Fatal("failed Begin must not leave the connection in a transaction")
	}
	if err := c.Commit(); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("Commit after failed Begin must fail, got %v", err)
	}
}
