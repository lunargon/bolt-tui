// Package remote adapts a live pkg/boltdebug HTTP+JSON server to store.Backend.
package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/lunargon/bolt-tui/internal/store"
	"github.com/lunargon/bolt-tui/pkg/boltdebug"
	bbolterrors "go.etcd.io/bbolt/errors"
)

const (
	baseURL         = "http://boltdebug"
	defaultHTTPTime = 10 * time.Second
)

// DB implements store.Backend against a running pkg/boltdebug server.
type DB struct {
	rawAddr    string
	remotePath string
	readOnly   bool
	serverRW   bool
	client     *http.Client
}

var _ store.Backend = (*DB)(nil)

// Open connects to a live pkg/boltdebug server at rawAddr.
// Even when the server allows writes, write must be true for mutating operations
// to be enabled on this client.
func Open(rawAddr string, write bool) (*DB, error) {
	network, addr, err := boltdebug.ParseAddress(rawAddr)
	if err != nil {
		return nil, err
	}

	dialer := &net.Dialer{Timeout: 3 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		},
	}

	r := &DB{
		rawAddr:  rawAddr,
		readOnly: !write,
		client: &http.Client{
			Transport: transport,
			Timeout:   defaultHTTPTime,
		},
	}

	info, err := r.fetchInfo()
	if err != nil {
		r.client.CloseIdleConnections()
		return nil, fmt.Errorf("connect to boltdebug %q: %w", rawAddr, err)
	}
	if write && !info.AllowWrite {
		r.client.CloseIdleConnections()
		return nil, fmt.Errorf("remote boltdebug server %s is read-only (enable AllowWrite: true on server or omit --write)", rawAddr)
	}

	r.remotePath = info.Path
	r.serverRW = info.AllowWrite
	return r, nil
}

func (r *DB) fetchInfo() (*boltdebug.InfoResponse, error) {
	var info boltdebug.InfoResponse
	if err := r.doJSON(http.MethodGet, "/v1/info", nil, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// DisplayPath returns the remote database path along with the socket/TCP address.
func (r *DB) DisplayPath() string {
	if r.remotePath != "" {
		return fmt.Sprintf("%s (%s)", r.remotePath, r.rawAddr)
	}
	return r.rawAddr
}

// Mode returns store.ModeRemote.
func (r *DB) Mode() store.Mode {
	return store.ModeRemote
}

// IsReadOnly reports whether this client is read-only.
func (r *DB) IsReadOnly() bool {
	return r.readOnly
}

// CanRefresh always returns true for live remote connections.
func (r *DB) CanRefresh() bool {
	return true
}

// Refresh checks connectivity and refreshes remote metadata.
func (r *DB) Refresh() error {
	info, err := r.fetchInfo()
	if err != nil {
		return err
	}
	r.remotePath = info.Path
	r.serverRW = info.AllowWrite
	return nil
}

// Close releases idle HTTP connections without closing the remote database.
func (r *DB) Close() error {
	if r.client != nil {
		r.client.CloseIdleConnections()
	}
	return nil
}

// GetRootBuckets fetches all root bucket names from the live server.
func (r *DB) GetRootBuckets() ([][]byte, error) {
	var resp boltdebug.BucketsResponse
	if err := r.doJSON(http.MethodGet, "/v1/buckets", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Buckets, nil
}

// ListEntriesPage fetches a single page of entries from the live server.
func (r *DB) ListEntriesPage(path store.BucketPath, startKey []byte, limit int) (*store.PageResult, error) {
	req := boltdebug.EntriesRequest{
		Path:     [][]byte(path),
		StartKey: startKey,
		Limit:    limit,
	}
	var resp boltdebug.EntriesResponse
	if err := r.doJSON(http.MethodPost, "/v1/entries", req, &resp); err != nil {
		return nil, err
	}
	entries := make([]store.Entry, len(resp.Entries))
	for i, e := range resp.Entries {
		val := e.Value
		if !e.IsBucket && val == nil {
			val = []byte{}
		}
		entries[i] = store.Entry{
			Key:      e.Key,
			Value:    val,
			IsBucket: e.IsBucket,
		}
	}
	return &store.PageResult{
		Entries:    entries,
		NextCursor: resp.NextCursor,
		HasMore:    resp.HasMore,
	}, nil
}

// GetValue fetches a single key's raw value from the live server.
func (r *DB) GetValue(path store.BucketPath, key []byte) ([]byte, error) {
	req := boltdebug.KeyRequest{Path: [][]byte(path), Key: key}
	var resp boltdebug.ValueResponse
	if err := r.doJSON(http.MethodPost, "/v1/value/get", req, &resp); err != nil {
		return nil, err
	}
	if resp.Value == nil {
		return []byte{}, nil
	}
	return resp.Value, nil
}

// CreateBucket creates a root or nested bucket on the live server.
func (r *DB) CreateBucket(parentPath store.BucketPath, name []byte) error {
	if r.readOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	req := boltdebug.CreateBucketRequest{ParentPath: [][]byte(parentPath), Name: name}
	return r.doJSON(http.MethodPost, "/v1/bucket/create", req, nil)
}

// DeleteBucket deletes a root or nested bucket on the live server.
func (r *DB) DeleteBucket(path store.BucketPath) error {
	if r.readOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	req := boltdebug.DeleteBucketRequest{Path: [][]byte(path)}
	return r.doJSON(http.MethodPost, "/v1/bucket/delete", req, nil)
}

// RenameBucket recursively renames a root or nested bucket on the live server.
func (r *DB) RenameBucket(parentPath store.BucketPath, oldName, newName []byte) error {
	if r.readOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	req := boltdebug.RenameBucketRequest{
		ParentPath: [][]byte(parentPath),
		OldName:    oldName,
		NewName:    newName,
	}
	return r.doJSON(http.MethodPost, "/v1/bucket/rename", req, nil)
}

// PutValue inserts or updates a value on the live server.
func (r *DB) PutValue(path store.BucketPath, key, value []byte) error {
	if r.readOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	if value == nil {
		value = []byte{}
	}
	req := boltdebug.PutValueRequest{Path: [][]byte(path), Key: key, Value: value}
	return r.doJSON(http.MethodPost, "/v1/value/put", req, nil)
}

// DeleteValue deletes a key from a bucket on the live server.
func (r *DB) DeleteValue(path store.BucketPath, key []byte) error {
	if r.readOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	req := boltdebug.KeyRequest{Path: [][]byte(path), Key: key}
	return r.doJSON(http.MethodPost, "/v1/value/delete", req, nil)
}

// RenameKey renames a key within a bucket on the live server.
func (r *DB) RenameKey(path store.BucketPath, oldKey, newKey []byte) error {
	if r.readOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	req := boltdebug.RenameKeyRequest{
		Path:   [][]byte(path),
		OldKey: oldKey,
		NewKey: newKey,
	}
	return r.doJSON(http.MethodPost, "/v1/key/rename", req, nil)
}

func (r *DB) doJSON(method, path string, reqBody any, respBody any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequest(method, baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		var errResp boltdebug.ErrorResponse
		if decErr := json.NewDecoder(resp.Body).Decode(&errResp); decErr == nil && errResp.Error != "" {
			return mapRemoteError(errResp)
		}
		return fmt.Errorf("remote server returned HTTP %d", resp.StatusCode)
	}

	if respBody == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(respBody)
}

func mapRemoteError(e boltdebug.ErrorResponse) error {
	switch e.Code {
	case boltdebug.CodeReadOnly:
		return fmt.Errorf("%w: %s", bbolterrors.ErrDatabaseReadOnly, e.Error)
	case boltdebug.CodeBucketNotFound:
		return fmt.Errorf("%w: %s", bbolterrors.ErrBucketNotFound, e.Error)
	case boltdebug.CodeBucketExists:
		return fmt.Errorf("%w: %s", bbolterrors.ErrBucketExists, e.Error)
	case boltdebug.CodeIncompatibleValue:
		return fmt.Errorf("%w: %s", bbolterrors.ErrIncompatibleValue, e.Error)
	case boltdebug.CodeKeyRequired:
		return fmt.Errorf("%w: %s", bbolterrors.ErrKeyRequired, e.Error)
	case boltdebug.CodeBucketNameRequired:
		return fmt.Errorf("%w: %s", bbolterrors.ErrBucketNameRequired, e.Error)
	default:
		return errors.New(e.Error)
	}
}
