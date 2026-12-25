package boltdebug

import (
	"fmt"
	"strings"
)

// ProtocolVersion is the current HTTP/JSON wire protocol version.
const ProtocolVersion = 1

// Machine-readable error codes returned by ErrorResponse.Code.
const (
	CodeReadOnly           = "read_only"
	CodeBucketNotFound     = "bucket_not_found"
	CodeBucketExists       = "bucket_exists"
	CodeIncompatibleValue  = "incompatible_value"
	CodeKeyRequired        = "key_required"
	CodeBucketNameRequired = "bucket_name_required"
	CodeNotFound           = "not_found"
	CodeBadRequest         = "bad_request"
	CodeInternal           = "internal"
)

// InfoResponse describes a running boltdebug server instance.
type InfoResponse struct {
	Path            string `json:"path"`
	AllowWrite      bool   `json:"allow_write"`
	ProtocolVersion int    `json:"protocol_version"`
}

// BucketsResponse contains cloned root bucket names.
type BucketsResponse struct {
	Buckets [][]byte `json:"buckets"`
}

// EntriesRequest requests a single paginated slice of a bucket.
type EntriesRequest struct {
	Path     [][]byte `json:"path"`
	StartKey []byte   `json:"start_key,omitempty"`
	Limit    int      `json:"limit,omitempty"`
}

// EntryDTO represents a sub-bucket or key-value pair over the wire.
type EntryDTO struct {
	Key      []byte `json:"key"`
	Value    []byte `json:"value,omitempty"`
	IsBucket bool   `json:"is_bucket,omitempty"`
}

// EntriesResponse returns a paginated slice of entries and an optional next cursor.
type EntriesResponse struct {
	Entries    []EntryDTO `json:"entries"`
	NextCursor []byte     `json:"next_cursor,omitempty"`
	HasMore    bool       `json:"has_more"`
}

// KeyRequest addresses a single key inside a bucket path.
type KeyRequest struct {
	Path [][]byte `json:"path"`
	Key  []byte   `json:"key"`
}

// ValueResponse returns the raw bytes of a key's value.
type ValueResponse struct {
	Value []byte `json:"value"`
}

// PutValueRequest writes a raw value under a key in the given bucket path.
type PutValueRequest struct {
	Path  [][]byte `json:"path"`
	Key   []byte   `json:"key"`
	Value []byte   `json:"value"`
}

// CreateBucketRequest creates a root or nested bucket.
type CreateBucketRequest struct {
	ParentPath [][]byte `json:"parent_path,omitempty"`
	Name       []byte   `json:"name"`
}

// DeleteBucketRequest deletes a root or nested bucket.
type DeleteBucketRequest struct {
	Path [][]byte `json:"path"`
}

// RenameBucketRequest recursively renames a root or nested bucket.
type RenameBucketRequest struct {
	ParentPath [][]byte `json:"parent_path,omitempty"`
	OldName    []byte   `json:"old_name"`
	NewName    []byte   `json:"new_name"`
}

// RenameKeyRequest renames a key within a bucket.
type RenameKeyRequest struct {
	Path   [][]byte `json:"path"`
	OldKey []byte   `json:"old_key"`
	NewKey []byte   `json:"new_key"`
}

// ErrorResponse is returned on non-2xx responses from the server.
type ErrorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// ParseAddress normalizes a boltdebug endpoint string into net.Dial arguments.
//
// Accepted forms:
//   - unix:///path/to/app.sock
//   - tcp://127.0.0.1:9456
//   - http://127.0.0.1:9456
//   - /path/to/app.sock, ./app.sock, app.sock
//   - 127.0.0.1:9456
func ParseAddress(raw string) (network, addr string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", fmt.Errorf("boltdebug address cannot be empty")
	}

	switch {
	case strings.HasPrefix(s, "unix://"):
		path := strings.TrimPrefix(s, "unix://")
		if path == "" {
			return "", "", fmt.Errorf("unix socket path cannot be empty")
		}
		return "unix", path, nil
	case strings.HasPrefix(s, "tcp://"):
		hostPort := strings.TrimPrefix(s, "tcp://")
		if hostPort == "" {
			return "", "", fmt.Errorf("tcp address cannot be empty")
		}
		return "tcp", hostPort, nil
	case strings.HasPrefix(s, "http://"):
		hostPort := strings.TrimPrefix(s, "http://")
		hostPort = strings.TrimSuffix(hostPort, "/")
		if hostPort == "" {
			return "", "", fmt.Errorf("http address cannot be empty")
		}
		return "tcp", hostPort, nil
	case strings.HasPrefix(s, "/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || strings.HasSuffix(s, ".sock"):
		return "unix", s, nil
	case strings.Contains(s, ":"):
		return "tcp", s, nil
	default:
		return "unix", s, nil
	}
}
