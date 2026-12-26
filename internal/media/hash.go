package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode"
)

var unsafeNameRe = regexp.MustCompile(`[^a-zA-Z0-9._\-\p{Han}\p{Hiragana}\p{Katakana}]+`)

func SanitizeFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	var b strings.Builder
	for _, r := range base {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-' || r == '(' || r == ')' || r == '[' || r == ']' || r == ' ' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	s := strings.TrimSpace(b.String())
	if s == "" || s == "." || s == ".." {
		return "media.bin"
	}
	return s
}

func SameFilesystem(pathA, pathB string) bool {
	var stA, stB syscall.Stat_t
	if err := syscall.Stat(pathA, &stA); err != nil {
		return false
	}
	checkB := filepath.Clean(pathB)
	for {
		if err := syscall.Stat(checkB, &stB); err == nil {
			return stA.Dev == stB.Dev
		}
		parent := filepath.Dir(checkB)
		if parent == checkB {
			return false
		}
		checkB = parent
	}
}

// CopyAndHash streams src to dst atomically while computing SHA-256, leaving src untouched (read-only safe for USB drives).
func CopyAndHash(ctx context.Context, srcPath, dstPath string, onProgress func(copied, total int64)) (shaHex string, size int64, err error) {
	in, err := os.Open(srcPath)
	if err != nil {
		return "", 0, err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return "", 0, err
	}
	total := info.Size()

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return "", 0, err
	}
	tmpPath := dstPath + ".copying"
	out, err := os.Create(tmpPath)
	if err != nil {
		return "", 0, err
	}
	cleanup := true
	defer func() {
		out.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	buf := make([]byte, 1024*1024)
	var copied int64
	for {
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return "", 0, werr
			}
			_, _ = h.Write(buf[:n])
			copied += int64(n)
			if onProgress != nil {
				onProgress(copied, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return "", 0, rerr
		}
	}
	if err := out.Sync(); err != nil {
		return "", 0, err
	}
	if err := out.Close(); err != nil {
		return "", 0, err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return "", 0, err
	}
	cleanup = false
	return hex.EncodeToString(h.Sum(nil)), copied, nil
}

// HashFile computes SHA-256 of an existing file cleanly with cancellation support.
func HashFile(ctx context.Context, path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1024*1024)
	var total int64
	for {
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
			total += int64(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return "", 0, rerr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), total, nil
}

// TransferFile moves, hardlinks, or streaming-copies src -> dst depending on mode and filesystem boundary.
// Cross-filesystem paths always copy read-only to protect external drives.
func TransferFile(ctx context.Context, srcPath, dstPath, mode string, onProgress func(copied, total int64)) (shaHex string, size int64, usedMode string, err error) {
	sameFS := SameFilesystem(srcPath, dstPath)
	if !sameFS {
		mode = "copy"
	}
	switch mode {
	case "hardlink":
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return "", 0, "", err
		}
		shaHex, size, err = HashFile(ctx, srcPath)
		if err != nil {
			return "", 0, "", err
		}
		if err := os.Link(srcPath, dstPath); err != nil {
			// Fall back to streaming copy
			shaHex, size, err = CopyAndHash(ctx, srcPath, dstPath, onProgress)
			return shaHex, size, "copy", err
		}
		return shaHex, size, "hardlink", nil
	case "move":
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return "", 0, "", err
		}
		shaHex, size, err = HashFile(ctx, srcPath)
		if err != nil {
			return "", 0, "", err
		}
		if err := os.Rename(srcPath, dstPath); err != nil {
			shaHex, size, err = CopyAndHash(ctx, srcPath, dstPath, onProgress)
			return shaHex, size, "copy", err
		}
		return shaHex, size, "move", nil
	default:
		shaHex, size, err = CopyAndHash(ctx, srcPath, dstPath, onProgress)
		if err != nil {
			return "", 0, "", fmt.Errorf("copy %s: %w", srcPath, err)
		}
		return shaHex, size, "copy", nil
	}
}
