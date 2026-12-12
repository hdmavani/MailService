// Package mobileapp holds the Android app maild offers for download, embedded
// at build time from dist/ (see scripts/build.sh and dist/README.md).
package mobileapp

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sync"
)

//go:embed all:dist
var dist embed.FS

// File names in dist/, written by scripts/build.sh
const (
	apkPath  = "dist/MailService.apk"
	infoPath = "dist/android.json"
)

// Android is one build of the Android app
type Android struct {
	Version string
	SHA256  string // hex, so people can check what they installed
	Size    int64

	files fs.FS
}

// Open reads the APK. Embedded files can seek, which range requests need.
func (a *Android) Open() (io.ReadSeekCloser, error) {
	f, err := a.files.Open(apkPath)
	if err != nil {
		return nil, err
	}
	rs, ok := f.(io.ReadSeekCloser)
	if !ok {
		f.Close()
		return nil, errors.New("APK file can't seek")
	}
	return rs, nil
}

// FileName is what the download is saved as: MailService-v1.2.3.apk
func (a *Android) FileName() string {
	if a.Version == "" {
		return "MailService.apk"
	}
	return "MailService-" + a.Version + ".apk"
}

var (
	once     sync.Once
	embedded *Android
	loadErr  error
)

// Embedded returns the APK built into this binary, or nil when there is none.
// It is checked and hashed once; the bytes stay in the binary, not the heap.
func Embedded() (*Android, error) {
	once.Do(func() { embedded, loadErr = load(dist) })
	return embedded, loadErr
}

func load(files fs.FS) (*Android, error) {
	f, err := files.Open(apkPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open embedded APK: %w", err)
	}
	defer f.Close()

	// An APK is a zip file; anything else is a broken build
	head := make([]byte, 4)
	if _, err := io.ReadFull(f, head); err != nil || string(head) != "PK\x03\x04" {
		return nil, errors.New("embedded MailService.apk is not an APK")
	}
	hash := sha256.New()
	hash.Write(head)
	n, err := io.Copy(hash, f)
	if err != nil {
		return nil, fmt.Errorf("read embedded APK: %w", err)
	}

	app := &Android{
		SHA256: hex.EncodeToString(hash.Sum(nil)),
		Size:   n + int64(len(head)),
		files:  files,
	}
	if raw, err := fs.ReadFile(files, infoPath); err == nil {
		var info struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(raw, &info); err != nil {
			return nil, fmt.Errorf("read embedded android.json: %w", err)
		}
		app.Version = info.Version
	}
	return app, nil
}

// Load reads an app from files laid out like dist/ (dist/MailService.apk and
// dist/android.json). Embedded is the one maild serves; tests use this.
func Load(files fs.FS) (*Android, error) { return load(files) }
