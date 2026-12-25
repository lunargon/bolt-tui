package boltdebug

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/lunargon/bolt-tui/internal/store"
	bbolt "go.etcd.io/bbolt"
	bbolterrors "go.etcd.io/bbolt/errors"
)

const maxRequestBodyBytes = 64 << 20 // 64 MiB

// Options configures a boltdebug Server.
type Options struct {
	// AllowWrite enables mutating endpoints. Defaults to false (read-only).
	AllowWrite bool
}

// Server serves live BoltDB inspection (and optional writes) over HTTP+JSON.
// Closing Server never closes the caller's *bbolt.DB.
type Server struct {
	db         *store.DB
	allowWrite bool
	handler    http.Handler
	httpSrv    *http.Server
	listener   net.Listener
	socketPath string
	addr       string

	closeOnce sync.Once
	closeErr  error
	cancel    context.CancelFunc
	done      chan struct{}
}

// New constructs a Server bound to an already-open *bbolt.DB without starting a listener.
// Call Handler() to mount it onto an existing debug HTTP mux.
func New(db *bbolt.DB, opts Options) (*Server, error) {
	if db == nil {
		return nil, errors.New("boltdebug: db cannot be nil")
	}
	s := &Server{
		db:         store.Wrap(db, !opts.AllowWrite),
		allowWrite: opts.AllowWrite,
	}
	s.handler = s.buildMux()
	return s, nil
}

// Handler returns the HTTP handler exposing the /v1/* boltdebug API.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// Addr returns the listening endpoint URI (e.g. "unix:///tmp/app.sock" or "tcp://127.0.0.1:9456").
func (s *Server) Addr() string {
	return s.addr
}

// ListenUnix binds a Unix domain socket at socketPath (mode 0600) and starts serving
// until ctx is cancelled or Close is called. If a stale socket exists at socketPath,
// it is removed; regular files are never removed.
func ListenUnix(ctx context.Context, db *bbolt.DB, socketPath string, opts Options) (*Server, error) {
	if strings.TrimSpace(socketPath) == "" {
		return nil, errors.New("boltdebug: socket path cannot be empty")
	}
	if info, err := os.Lstat(socketPath); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("boltdebug: refusing to replace non-socket file %q", socketPath)
		}
		if err := os.Remove(socketPath); err != nil {
			return nil, fmt.Errorf("boltdebug: remove stale socket %q: %w", socketPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("boltdebug: stat socket %q: %w", socketPath, err)
	}

	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("boltdebug: listen unix %q: %w", socketPath, err)
	}
	// Restrict socket access to the current user (best-effort on platforms without POSIX perms).
	_ = os.Chmod(socketPath, 0600)

	srv, err := New(db, opts)
	if err != nil {
		_ = ln.Close()
		_ = os.Remove(socketPath)
		return nil, err
	}
	srv.socketPath = socketPath
	srv.addr = "unix://" + socketPath
	srv.start(ctx, ln)
	return srv, nil
}

// ListenTCP binds a TCP listener on addr (prefer loopback like "127.0.0.1:9456")
// and starts serving until ctx is cancelled or Close is called.
func ListenTCP(ctx context.Context, db *bbolt.DB, addr string, opts Options) (*Server, error) {
	if strings.TrimSpace(addr) == "" {
		return nil, errors.New("boltdebug: tcp address cannot be empty")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("boltdebug: listen tcp %q: %w", addr, err)
	}

	srv, err := New(db, opts)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	srv.addr = "tcp://" + ln.Addr().String()
	srv.start(ctx, ln)
	return srv, nil
}

func (s *Server) start(ctx context.Context, ln net.Listener) {
	srvCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.listener = ln
	s.done = make(chan struct{})
	s.httpSrv = &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		defer close(s.done)
		_ = s.httpSrv.Serve(ln)
	}()

	go func() {
		select {
		case <-srvCtx.Done():
			_ = s.Close()
		case <-s.done:
		}
	}()
}

// Close shuts down the HTTP listener and removes the Unix socket file (if any).
// It never closes the caller's *bbolt.DB.
func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		if s.httpSrv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := s.httpSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
				s.closeErr = err
			}
		}
		if s.listener != nil {
			if err := s.listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) && s.closeErr == nil {
				s.closeErr = err
			}
		}
		if s.socketPath != "" {
			if err := os.Remove(s.socketPath); err != nil && !errors.Is(err, os.ErrNotExist) && s.closeErr == nil {
				s.closeErr = err
			}
		}
		if s.done != nil {
			<-s.done
		}
	})
	return s.closeErr
}

func (s *Server) buildMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", s.handleInfo)
	mux.HandleFunc("GET /v1/buckets", s.handleBuckets)
	mux.HandleFunc("POST /v1/entries", s.handleEntries)
	mux.HandleFunc("POST /v1/value/get", s.handleGetValue)

	mux.HandleFunc("POST /v1/bucket/create", s.requireWrite(s.handleCreateBucket))
	mux.HandleFunc("POST /v1/bucket/delete", s.requireWrite(s.handleDeleteBucket))
	mux.HandleFunc("POST /v1/bucket/rename", s.requireWrite(s.handleRenameBucket))
	mux.HandleFunc("POST /v1/value/put", s.requireWrite(s.handlePutValue))
	mux.HandleFunc("POST /v1/value/delete", s.requireWrite(s.handleDeleteValue))
	mux.HandleFunc("POST /v1/key/rename", s.requireWrite(s.handleRenameKey))
	return mux
}

func (s *Server) requireWrite(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.allowWrite {
			writeError(w, http.StatusForbidden, CodeReadOnly, "boltdebug server is read-only")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, InfoResponse{
		Path:            s.db.DisplayPath(),
		AllowWrite:      s.allowWrite,
		ProtocolVersion: ProtocolVersion,
	})
}

func (s *Server) handleBuckets(w http.ResponseWriter, _ *http.Request) {
	buckets, err := s.db.GetRootBuckets()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, BucketsResponse{Buckets: buckets})
}

func (s *Server) handleEntries(w http.ResponseWriter, r *http.Request) {
	var req EntriesRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	page, err := s.db.ListEntriesPage(store.BucketPath(req.Path), req.StartKey, req.Limit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	entries := make([]EntryDTO, len(page.Entries))
	for i, e := range page.Entries {
		entries[i] = EntryDTO{
			Key:      e.Key,
			Value:    e.Value,
			IsBucket: e.IsBucket,
		}
	}
	writeJSON(w, http.StatusOK, EntriesResponse{
		Entries:    entries,
		NextCursor: page.NextCursor,
		HasMore:    page.HasMore,
	})
}

func (s *Server) handleGetValue(w http.ResponseWriter, r *http.Request) {
	var req KeyRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	val, err := s.db.GetValue(store.BucketPath(req.Path), req.Key)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ValueResponse{Value: val})
}

func (s *Server) handleCreateBucket(w http.ResponseWriter, r *http.Request) {
	var req CreateBucketRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.db.CreateBucket(store.BucketPath(req.ParentPath), req.Name); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteBucket(w http.ResponseWriter, r *http.Request) {
	var req DeleteBucketRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.db.DeleteBucket(store.BucketPath(req.Path)); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRenameBucket(w http.ResponseWriter, r *http.Request) {
	var req RenameBucketRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.db.RenameBucket(store.BucketPath(req.ParentPath), req.OldName, req.NewName); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePutValue(w http.ResponseWriter, r *http.Request) {
	var req PutValueRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.db.PutValue(store.BucketPath(req.Path), req.Key, req.Value); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteValue(w http.ResponseWriter, r *http.Request) {
	var req KeyRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.db.DeleteValue(store.BucketPath(req.Path), req.Key); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRenameKey(w http.ResponseWriter, r *http.Request) {
	var req RenameKeyRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.db.RenameKey(store.BucketPath(req.Path), req.OldKey, req.NewKey); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, ErrorResponse{Error: msg, Code: code})
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, bbolterrors.ErrDatabaseReadOnly):
		writeError(w, http.StatusForbidden, CodeReadOnly, err.Error())
	case errors.Is(err, bbolterrors.ErrBucketNotFound):
		writeError(w, http.StatusNotFound, CodeBucketNotFound, err.Error())
	case errors.Is(err, bbolterrors.ErrBucketExists):
		writeError(w, http.StatusConflict, CodeBucketExists, err.Error())
	case errors.Is(err, bbolterrors.ErrIncompatibleValue):
		writeError(w, http.StatusBadRequest, CodeIncompatibleValue, err.Error())
	case errors.Is(err, bbolterrors.ErrKeyRequired):
		writeError(w, http.StatusBadRequest, CodeKeyRequired, err.Error())
	case errors.Is(err, bbolterrors.ErrBucketNameRequired):
		writeError(w, http.StatusBadRequest, CodeBucketNameRequired, err.Error())
	case strings.Contains(err.Error(), "not found"):
		writeError(w, http.StatusNotFound, CodeNotFound, err.Error())
	case strings.Contains(err.Error(), "already exists"):
		writeError(w, http.StatusConflict, CodeBucketExists, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, CodeInternal, err.Error())
	}
}
