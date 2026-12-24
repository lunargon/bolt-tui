// Package boltdebug embeds a lightweight, zero-copy live debug server directly
// inside a Go application that holds an open *go.etcd.io/bbolt.DB.
//
// It has zero TUI or CLI dependencies (no Bubble Tea, Lip Gloss, or Cobra), so
// host services can embed it safely during local development or controlled
// troubleshooting without bloating their dependency tree.
//
// # Usage (Unix Socket — Recommended)
//
//	srv, err := boltdebug.ListenUnix(ctx, db, "/tmp/myapp-bolt.sock", boltdebug.Options{
//		AllowWrite: false, // read-only by default
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
//	defer srv.Close()
//
// Then connect from another terminal:
//
//	bolt-tui --connect /tmp/myapp-bolt.sock
//
// # Usage (Loopback TCP)
//
//	srv, err := boltdebug.ListenTCP(ctx, db, "127.0.0.1:9456", boltdebug.Options{})
//
//	bolt-tui --connect tcp://127.0.0.1:9456
//
// # Security Notes
//
//   - Prefer owner-only Unix domain sockets (chmod 0600) or 127.0.0.1 loopback.
//   - Never expose boltdebug directly to the public internet.
//   - Keep AllowWrite set to false unless you intentionally need live mutation.
package boltdebug
