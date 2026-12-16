package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The catalog exports are too large to commit and come from a dataset with
// no stated license, so a deployed server doesn't ship with them. Instead it
// downloads one gzipped tarball from private storage at startup:
//
//	DATA_ARCHIVE_URL     https URL of harmony-data.tar.gz (e.g. a GitHub
//	                     release asset API URL in a private repository)
//	DATA_ARCHIVE_SHA256  required hex SHA-256 of the archive; anything else
//	                     is rejected before a single byte is extracted
//	DATA_ARCHIVE_TOKEN   optional bearer token for private storage. It is
//	                     only ever sent to DATA_ARCHIVE_URL's host: Go's HTTP
//	                     client strips Authorization on cross-host redirects
//	                     (e.g. GitHub's redirect to a signed download URL).
//
// Extraction only accepts regular files whose names are on a fixed
// allowlist, each under a size cap, so a tampered or malicious archive can't
// write outside the data directory (no "tar slip"), drop unexpected files,
// or fill the disk.

const (
	maxArchiveBytes   = 1 << 30 // 1 GiB compressed
	maxExtractedBytes = 1 << 30 // per file
)

// archiveAllowlist is every file a data archive may contain.
var archiveAllowlist = map[string]bool{
	"features.json":      true,
	"vectors.bin":        true,
	"clusters.json":      true,
	"normalization.json": true,
}

type dataArchive struct {
	URL    string
	SHA256 string
	Token  string
}

func dataArchiveFromEnv() (*dataArchive, error) {
	a := &dataArchive{
		URL:    strings.TrimSpace(os.Getenv("DATA_ARCHIVE_URL")),
		SHA256: strings.ToLower(strings.TrimSpace(os.Getenv("DATA_ARCHIVE_SHA256"))),
		Token:  strings.TrimSpace(os.Getenv("DATA_ARCHIVE_TOKEN")),
	}
	if a.URL == "" {
		return nil, nil
	}
	return a, a.validate()
}

func (a *dataArchive) validate() error {
	u, err := url.Parse(a.URL)
	if err != nil || u.Host == "" {
		return fmt.Errorf("DATA_ARCHIVE_URL is not a valid URL")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopbackHost(u.Hostname())) {
		return fmt.Errorf("DATA_ARCHIVE_URL must use https")
	}
	if b, err := hex.DecodeString(a.SHA256); err != nil || len(b) != sha256.Size {
		return fmt.Errorf("DATA_ARCHIVE_SHA256 must be a 64-character hex SHA-256")
	}
	return nil
}

func isLoopbackHost(h string) bool {
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// ensureData downloads and extracts the archive into dir unless every
// required file is already there (a warm restart, or a local run with the
// pipeline's own output).
func ensureData(ctx context.Context, a *dataArchive, dir string, required []string) error {
	missing := false
	for _, name := range required {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			missing = true
			break
		}
	}
	if !missing {
		return nil
	}
	if a == nil {
		return fmt.Errorf("data files missing from %s and DATA_ARCHIVE_URL is not set", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	start := time.Now()
	tmp, err := os.CreateTemp(dir, ".archive-*.tar.gz")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	if err := a.download(ctx, tmp); err != nil {
		return err
	}
	log.Printf("downloaded and verified data archive in %s", time.Since(start).Round(time.Millisecond))

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := extractArchive(tmp, dir); err != nil {
		return fmt.Errorf("extracting data archive: %w", err)
	}
	for _, name := range required {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("data archive did not contain %s", name)
		}
	}
	return nil
}

// download streams the archive into w while hashing it, and fails unless
// the hash matches. The caller extracts only after this returns nil.
func (a *dataArchive) download(ctx context.Context, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return err
	}
	// Needed by GitHub's release-asset API to return the file rather than
	// its JSON metadata; harmless for plain file URLs.
	req.Header.Set("Accept", "application/octet-stream")
	if a.Token != "" {
		req.Header.Set("Authorization", "Bearer "+a.Token)
	}

	client := &http.Client{Timeout: 15 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("downloading data archive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading data archive: HTTP %d", resp.StatusCode)
	}

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), io.LimitReader(resp.Body, maxArchiveBytes+1))
	if err != nil {
		return fmt.Errorf("downloading data archive: %w", err)
	}
	if n > maxArchiveBytes {
		return fmt.Errorf("data archive exceeds %d bytes", maxArchiveBytes)
	}
	want, _ := hex.DecodeString(a.SHA256) // validated in validate()
	if subtle.ConstantTimeCompare(h.Sum(nil), want) != 1 {
		return errors.New("data archive SHA-256 mismatch: refusing to use it")
	}
	return nil
}

// extractArchive unpacks a .tar.gz into dir, accepting only allowlisted
// regular files. Each file is written to a temp name and renamed into place,
// so a failure never leaves a half-written file under its real name.
func extractArchive(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return fmt.Errorf("unsupported entry %q (type %c)", hdr.Name, hdr.Typeflag)
		}
		// Only bare, allowlisted names: "../x", "/etc/x" and "a/b" all fail.
		name := hdr.Name
		if strings.HasPrefix(name, "./") {
			name = name[2:]
		}
		if !archiveAllowlist[name] {
			return fmt.Errorf("unexpected file %q in archive", hdr.Name)
		}
		if hdr.Size > maxExtractedBytes {
			return fmt.Errorf("%s exceeds %d bytes", name, maxExtractedBytes)
		}
		if err := writeFileAtomic(filepath.Join(dir, name), io.LimitReader(tr, maxExtractedBytes)); err != nil {
			return err
		}
	}
}

func writeFileAtomic(dst string, r io.Reader) error {
	f, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op after a successful rename
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), dst)
}
