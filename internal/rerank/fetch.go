package rerank

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrChecksum refuses a download whose SHA-256 is not the one pinned in files.go; the file is removed.
var ErrChecksum = errors.New("the download's checksum does not match")

// maxEntry caps one file taken out of an archive; llama.cpp's largest is about 10 MB.
const maxEntry = 256 << 20

// stall is how long a download may go without a byte before it is given up, so a server that stops sending does not
// hold the download until the app quits; a slow one that keeps sending goes on (CodeRabbit on #59).
var stall = time.Minute

// download fetches f into path: it writes path.part, checks the size and SHA-256 as it goes, and renames the file
// only when both match. progress gets the bytes read so far.
func download(ctx context.Context, client *http.Client, f file, path string, progress func(int64)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	watchdog := time.AfterFunc(stall, cancel)
	defer watchdog.Stop()

	got := progress
	progress = func(n int64) {
		watchdog.Reset(stall)

		if got != nil {
			got(n)
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return fmt.Errorf("requesting %s: %w", f.name, err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", f.name, err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading %s: %s", f.name, resp.Status)
	}

	// A new file of a random name, created exclusively, so the download never writes through a name someone else
	// placed (CodeRabbit on #59).
	out, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.part")
	if err != nil {
		return fmt.Errorf("creating the download of %s: %w", f.name, err)
	}

	part := out.Name()

	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(out, hash), io.TeeReader(io.LimitReader(resp.Body, f.size+1), counter(progress)))

	if err := errors.Join(copyErr, out.Close()); err != nil {
		_ = os.Remove(part)

		return fmt.Errorf("writing %s: %w", f.name, err)
	}

	if n != f.size || hex.EncodeToString(hash.Sum(nil)) != f.sha256 {
		_ = os.Remove(part)

		return fmt.Errorf("%s: %w", f.name, ErrChecksum)
	}

	if err := os.Rename(part, path); err != nil {
		_ = os.Remove(part)

		return fmt.Errorf("keeping %s: %w", f.name, err)
	}

	return nil
}

// counter reports the bytes that pass through it.
type counter func(int64)

func (c counter) Write(p []byte) (int, error) {
	if c != nil {
		c(int64(len(p)))
	}

	return len(p), nil
}

// unpack takes every file out of a .zip or .tar.gz archive into dir. A name that would land outside dir is refused,
// and so is a link that points outside it.
func unpack(archive, dir string) error {
	if strings.HasSuffix(archive, ".zip") {
		return unzip(archive, dir)
	}

	return untar(archive, dir)
}

// inside joins name to dir and refuses a result outside dir.
func inside(dir, name string) (string, error) {
	path := filepath.Join(dir, filepath.FromSlash(name))
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive entry %q leaves the folder", name)
	}

	return path, nil
}

func unzip(archive, dir string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("opening %s: %w", archive, err)
	}

	defer func() { _ = r.Close() }()

	for _, f := range r.File {
		path, err := inside(dir, f.Name)
		if err != nil {
			return err
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0o700); err != nil {
				return fmt.Errorf("creating %s: %w", path, err)
			}

			continue
		}

		in, err := f.Open()
		if err != nil {
			return fmt.Errorf("reading %s: %w", f.Name, err)
		}

		err = write(path, in, 0o700)
		_ = in.Close()

		if err != nil {
			return err
		}
	}

	return nil
}

func untar(archive, dir string) error {
	file, err := os.Open(archive) //nolint:gosec // The archive is the app's own download, checked by its SHA-256.
	if err != nil {
		return fmt.Errorf("opening %s: %w", archive, err)
	}

	defer func() { _ = file.Close() }()

	gz, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("reading %s: %w", archive, err)
	}

	tr := tar.NewReader(gz)

	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("reading %s: %w", archive, err)
		}

		path, err := inside(dir, h.Name)
		if err != nil {
			return err
		}

		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o700); err != nil {
				return fmt.Errorf("creating %s: %w", path, err)
			}
		case tar.TypeReg:
			if err := write(path, tr, 0o700); err != nil {
				return err
			}
		case tar.TypeSymlink:
			// A library's version links, such as libllama.so.1 to libllama.so.1.1.0, stay in the folder.
			if _, err := inside(filepath.Dir(path), h.Linkname); err != nil || filepath.IsAbs(h.Linkname) {
				return fmt.Errorf("archive link %q leaves the folder", h.Name)
			}

			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return fmt.Errorf("creating %s: %w", path, err)
			}

			_ = os.Remove(path)

			if err := os.Symlink(h.Linkname, path); err != nil {
				return fmt.Errorf("linking %s: %w", path, err)
			}
		}
	}
}

// write copies at most maxEntry bytes of r into path.
func write(path string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating %s: %w", filepath.Dir(path), err)
	}

	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode) //nolint:gosec // Checked by inside.
	if err != nil {
		return fmt.Errorf("creating %s: %w", path, err)
	}

	n, copyErr := io.Copy(out, io.LimitReader(r, maxEntry+1))
	if err := errors.Join(copyErr, out.Close()); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}

	if n > maxEntry {
		return fmt.Errorf("archive entry %s is larger than %d bytes", path, maxEntry)
	}

	return nil
}
