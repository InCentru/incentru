// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// s3Store is a folder (a key prefix) in a bucket of Amazon S3 or of storage that speaks its
// language.
type s3Store struct {
	c      *minio.Client
	bucket string
	prefix string
}

func (f Files) openS3(u *url.URL, conn map[string]any) (fileStore, error) {
	bucket := u.Host
	endpoint, secure := "s3.amazonaws.com", true
	lookup := minio.BucketLookupAuto
	if raw := strings.TrimSpace(str(conn["endpoint"])); raw != "" {
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		e, err := url.Parse(raw)
		if err != nil || e.Host == "" {
			return nil, invalidf("%q is not a storage address: give it like https://storage.example.org", raw)
		}
		endpoint, secure, lookup = e.Host, e.Scheme != "http", minio.BucketLookupPath
	}
	dial := f.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: filesTimeout}).DialContext
	}
	c, err := minio.New(endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(strings.TrimSpace(str(conn["username"])), str(conn["password"]), ""),
		Secure:       secure,
		Region:       strings.TrimSpace(str(conn["region"])),
		BucketLookup: lookup,
		Transport: &http.Transport{
			DialContext:         dial,
			TLSClientConfig:     &tls.Config{RootCAs: f.RootCAs, MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: filesTimeout,
		},
	})
	if err != nil {
		return nil, invalidf("the storage address can't be used: %v", err)
	}
	return &s3Store{c: c, bucket: bucket, prefix: strings.Trim(u.Path, "/")}, nil
}

// key is the key of p; a folder's key ends in /.
func (s *s3Store) key(p string, folder bool) string {
	k := strings.TrimPrefix(path.Join(s.prefix, p), "/")
	if k == "." {
		k = ""
	}
	if folder && k != "" {
		k += "/"
	}
	return k
}

func (s *s3Store) entry(o minio.ObjectInfo) (fileEntry, bool) {
	rel := strings.TrimPrefix(o.Key, s.key("", true))
	folder := strings.HasSuffix(rel, "/")
	rel = strings.TrimSuffix(rel, "/")
	if rel == "" {
		return fileEntry{}, false
	}
	return fileEntry{Path: rel, Size: o.Size, Modified: o.LastModified, Folder: folder}, true
}

func (s *s3Store) list(ctx context.Context, dir string, recursive bool, fn func(fileEntry) bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for o := range s.c.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: s.key(dir, true), Recursive: recursive}) {
		if o.Err != nil {
			return s3Failure(o.Err)
		}
		if e, ok := s.entry(o); ok && !fn(e) {
			return nil
		}
	}
	return nil
}

func (s *s3Store) List(ctx context.Context, dir string) ([]fileEntry, error) {
	var out []fileEntry
	err := s.list(ctx, dir, false, func(e fileEntry) bool {
		out = append(out, e)
		return true
	})
	return out, err
}

// Walk lists every file under dir in one listing. S3 has no folders of its own, so only files
// are given.
func (s *s3Store) Walk(ctx context.Context, dir string, fn func(fileEntry) bool) error {
	return s.list(ctx, dir, true, func(e fileEntry) bool { return e.Folder || fn(e) })
}

func (s *s3Store) Get(ctx context.Context, p string) (io.ReadCloser, error) {
	o, err := s.c.GetObject(ctx, s.bucket, s.key(p, false), minio.GetObjectOptions{})
	if err != nil {
		return nil, s3Failure(err)
	}
	// The storage is asked only now, so that a file that is not there is known at once.
	if _, err := o.Stat(); err != nil {
		o.Close()
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return nil, fs.ErrNotExist
		}
		return nil, s3Failure(err)
	}
	return o, nil
}

func (s *s3Store) Put(ctx context.Context, p string, r io.Reader, size int64) error {
	_, err := s.c.PutObject(ctx, s.bucket, s.key(p, false), r, size, minio.PutObjectOptions{})
	if err != nil {
		return s3Failure(err)
	}
	return nil
}

func (s *s3Store) Close() error { return nil }

func s3Failure(err error) error {
	resp := minio.ToErrorResponse(err)
	switch {
	case resp.Code == "AccessDenied" || resp.Code == "InvalidAccessKeyId" || resp.Code == "SignatureDoesNotMatch":
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
			Message: "the storage refused the access key or secret, or doesn't let them do this"}
	case resp.Code == "NoSuchBucket":
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, NoSideEffects: true,
			Message: "there is no such bucket: check the name after s3:// and the region"}
	case resp.Code != "":
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, Message: fmt.Sprintf("the storage answered: %s", resp.Message)}
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, Message: fmt.Sprintf("can't reach the storage: %v", err)}
	}
	return err
}
