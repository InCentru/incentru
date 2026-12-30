// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

const MaxBytes = 128 << 10

func bad(message string) error { return errors.New(message) }

func Read(raw []byte) (string, error) {
	if len(raw) > MaxBytes {
		return "", bad("Choose a script no larger than 128 KB.")
	}
	if bytes.HasPrefix(raw, []byte{255, 254}) || bytes.HasPrefix(raw, []byte{254, 255}) {
		b, err := unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(raw)
		if err != nil || len(raw)%2 != 0 {
			return "", bad("Save the script as UTF-8 and try again.")
		}
		raw = b
	} else if !utf8.Valid(raw) {
		raw, _ = charmap.Windows1252.NewDecoder().Bytes(raw)
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return "", bad("Choose a text file.")
	}
	s := strings.TrimPrefix(string(raw), "\ufeff")
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
	if strings.Count(strings.TrimSuffix(s, "\n"), "\n") >= 5000 {
		return "", bad("Choose a script with at most 5,000 lines.")
	}
	if strings.TrimSpace(s) == "" {
		return "", bad("Choose a script with some text in it.")
	}
	return s, nil
}

func Language(name, text string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ps1", ".psm1":
		return "PowerShell"
	case ".py", ".pyw":
		return "Python"
	case ".sh", ".bash", ".zsh":
		return "Bash"
	case ".cmd", ".bat":
		return "Batch"
	case ".sql":
		return "SQL"
	case ".js", ".mjs", ".ts", ".cjs":
		return "JavaScript"
	}
	s := strings.ToLower(text)
	for _, h := range []struct{ word, lang string }{{"powershell", "PowerShell"}, {"convertto-securestring", "PowerShell"}, {"-object", "PowerShell"}, {"-ad", "PowerShell"}, {"$password =", "PowerShell"}, {"python", "Python"}, {"import ", "Python"}, {"def ", "Python"}, {"#!/", "Bash"}, {"@echo", "Batch"}, {"select ", "SQL"}, {"const ", "JavaScript"}, {"function ", "JavaScript"}} {
		if strings.Contains(s, h.word) {
			return h.lang
		}
	}
	return "Text"
}
