// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"crypto/x509"
	"encoding/base64"
	"net/http"
	"strings"
)

// Kinds of value that are not text.
const (
	Photo       = "photo"
	Certificate = "certificate"
	File        = "file"
)

const (
	// minNotText is the shortest base64 text looked at: no picture, certificate or file is smaller.
	minNotText = 256
	// headNotText is how much of the base64 text tells a picture or a file by how it begins.
	headNotText = 684
	// maxCertificate is the longest base64 text parsed as a certificate.
	maxCertificate = 64 << 10
)

// NotText says what a value is that a system gave as base64 because it is not text, one of Photo,
// Certificate and File, and its size in bytes. kind is "" for any other value.
func NotText(v string) (kind string, size int) {
	if len(v) < minNotText || len(v)%4 != 0 {
		return "", 0
	}
	head := make([]byte, base64.StdEncoding.DecodedLen(headNotText))
	n, err := base64.StdEncoding.Decode(head, []byte(v[:min(len(v), headNotText)]))
	if err != nil {
		return "", 0
	}
	switch is := http.DetectContentType(head[:n]); {
	case strings.HasPrefix(is, "image/"):
		kind = Photo
	case strings.HasPrefix(is, "audio/"), strings.HasPrefix(is, "video/"), strings.HasPrefix(is, "application/") && is != "application/octet-stream":
		kind = File
	case head[0] == 0x30 && len(v) <= maxCertificate: // an ASN.1 sequence, as a certificate is
		kind = Certificate
	default:
		return "", 0
	}
	raw, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return "", 0
	}
	if kind == Certificate {
		if _, err := x509.ParseCertificate(raw); err != nil {
			return "", 0
		}
	}
	return kind, len(raw)
}

// notText says that v is a value that is not text. Such a value is never sent, whatever the
// field's rule: a placeholder stands for it, with which it can still be passed on.
func notText(v any) bool {
	text, ok := v.(string)
	if !ok {
		return false
	}
	kind, _ := NotText(text)
	return kind != ""
}
