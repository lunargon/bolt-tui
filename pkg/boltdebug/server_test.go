package boltdebug

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	bbolt "go.etcd.io/bbolt"
)

func openHostDB(t *testing.T) *bbolt.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "host.db")
	db, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("bbolt.Open: %v", err)
	}
	if err := db.Update(func(tx *bbolt.Tx) error {
		b, err := tx.CreateBucket([]byte("users"))
		if err != nil {
			return err
		}
		return b.Put([]byte("alice"), []byte("v1"))
	}); err != nil {
		_ = db.Close()
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	return db
}

func TestParseAddress(t *testing.T) {
	cases := []struct {
		raw     string
		wantNet string
		wantAdr string
		wantErr bool
	}{
		{"unix:///tmp/app.sock", "unix", "/tmp/app.sock", false},
		{"/tmp/app.sock", "unix", "/tmp/app.sock", false},
		{"./local.sock", "unix", "./local.sock", false},
		{"tcp://127.0.0.1:9456", "tcp", "127.0.0.1:9456", false},
		{"http://127.0.0.1:9456/", "tcp", "127.0.0.1:9456", false},
		{"127.0.0.1:9456", "tcp", "127.0.0.1:9456", false},
		{"", "", "", true},
		{"unix://", "", "", true},
		{"tcp://", "", "", true},
	}
	for _, tc := range cases {
		netw, addr, err := ParseAddress(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Errorf("ParseAddress(%q) err=%v wantErr=%v", tc.raw, err, tc.wantErr)
			continue
		}
		if netw != tc.wantNet || addr != tc.wantAdr {
			t.Errorf("ParseAddress(%q) = (%q, %q), want (%q, %q)", tc.raw, netw, addr, tc.wantNet, tc.wantAdr)
		}
	}
}

func TestListenTCP_ReadOnlyAndPreservesHostDB(t *testing.T) {
	db := openHostDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := ListenTCP(ctx, db, "127.0.0.1:0", Options{AllowWrite: false})
	if err != nil {
		t.Fatalf("ListenTCP: %v", err)
	}

	_, hostPort, err := ParseAddress(srv.Addr())
	if err != nil {
		t.Fatalf("ParseAddress(%q): %v", srv.Addr(), err)
	}

	// Verify /v1/info reports read-only.
	resp, err := http.Get("http://" + hostPort + "/v1/info")
	if err != nil {
		t.Fatalf("GET /v1/info: %v", err)
	}
	defer resp.Body.Close()
	var info InfoResponse
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatalf("decode info: %v", err)
	}
	if info.AllowWrite || info.ProtocolVersion != ProtocolVersion {
		t.Fatalf("unexpected info: %+v", info)
	}

	// Mutating endpoints must return 403 read_only.
	body, _ := json.Marshal(PutValueRequest{Path: [][]byte{[]byte("users")}, Key: []byte("k"), Value: []byte("v")})
	wresp, err := http.Post("http://"+hostPort+"/v1/value/put", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST /v1/value/put: %v", err)
	}
	defer wresp.Body.Close()
	if wresp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden, got %d", wresp.StatusCode)
	}
	var errResp ErrorResponse
	if err := json.NewDecoder(wresp.Body).Decode(&errResp); err != nil || errResp.Code != CodeReadOnly {
		t.Fatalf("expected code=%q, got %+v err=%v", CodeReadOnly, errResp, err)
	}

	// Closing the server must NOT close the host *bbolt.DB.
	if err := srv.Close(); err != nil {
		t.Fatalf("srv.Close: %v", err)
	}
	if err := db.View(func(tx *bbolt.Tx) error {
		if tx.Bucket([]byte("users")) == nil {
			t.Fatal("expected users bucket still readable")
		}
		return nil
	}); err != nil {
		t.Fatalf("host db unreadable after srv.Close: %v", err)
	}
}

func TestListenUnix_RefusesRegularFileAndCleansUpSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX socket permissions and paths behave differently on Windows")
	}
	db := openHostDB(t)

	// Use short /tmp directory to stay well under macOS's 104-byte sun_path limit.
	shortDir, err := os.MkdirTemp("/tmp", "bd-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer os.RemoveAll(shortDir)

	regular := filepath.Join(shortDir, "keep.txt")
	if err := os.WriteFile(regular, []byte("do not delete"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := ListenUnix(context.Background(), db, regular, Options{}); err == nil {
		t.Fatal("expected ListenUnix to refuse replacing a regular file")
	}
	if data, err := os.ReadFile(regular); err != nil || string(data) != "do not delete" {
		t.Fatalf("regular file was disturbed: data=%q err=%v", data, err)
	}

	sockPath := filepath.Join(shortDir, "bolt.sock")
	srv, err := ListenUnix(context.Background(), db, sockPath, Options{})
	if err != nil {
		t.Fatalf("ListenUnix: %v", err)
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("srv.Close: %v", err)
	}
	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("expected socket %q removed on Close, err=%v", sockPath, err)
	}
}
