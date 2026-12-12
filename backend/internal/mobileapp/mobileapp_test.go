package mobileapp

import (
	"testing"
	"testing/fstest"
)

func TestLoad(t *testing.T) {
	apk := []byte("PK\x03\x04 not really an app")

	app, err := load(fstest.MapFS{
		"dist/MailService.apk": {Data: apk},
		"dist/android.json":    {Data: []byte(`{"version":"v1.2.3"}`)},
	})
	if err != nil || app == nil {
		t.Fatalf("load = %v, %v", app, err)
	}
	if app.Version != "v1.2.3" || app.FileName() != "MailService-v1.2.3.apk" || app.Size != int64(len(apk)) {
		t.Errorf("app = %q %q %d", app.Version, app.FileName(), app.Size)
	}
	if len(app.SHA256) != 64 {
		t.Errorf("sha256 = %q", app.SHA256)
	}

	// No APK in this build: nothing to offer, and no error
	if app, err := load(fstest.MapFS{"dist/README.md": {}}); app != nil || err != nil {
		t.Errorf("without an APK: %v, %v", app, err)
	}

	// Something that isn't a zip is refused rather than offered
	if _, err := load(fstest.MapFS{"dist/MailService.apk": {Data: []byte("<html>")}}); err == nil {
		t.Error("a non-APK file was accepted")
	}

	// No version file: still offered, under the plain name
	app, err = load(fstest.MapFS{"dist/MailService.apk": {Data: apk}})
	if err != nil || app.FileName() != "MailService.apk" {
		t.Errorf("without android.json: %v, %v", app, err)
	}
}
