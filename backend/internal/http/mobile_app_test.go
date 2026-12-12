package http

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/hdmavani/MailService/internal/mobileapp"
)

func TestAndroidDownload(t *testing.T) {
	env := newTestEnv(t)

	type apps struct {
		Android *struct {
			Version   string `json:"version"`
			SizeBytes int64  `json:"size_bytes"`
			SHA256    string `json:"sha256"`
			URL       string `json:"url"`
		} `json:"android"`
	}

	// A build without the app says so, and the download is a plain 404
	// (not the dashboard)
	var none apps
	env.expect(env.do(http.MethodGet, "/api/apps", "", nil), http.StatusOK, &none)
	if none.Android != nil {
		t.Fatalf("android = %+v without an APK", none.Android)
	}
	if rec := env.do(http.MethodGet, AndroidDownloadPath, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("download without an APK = %d", rec.Code)
	}

	apk := "PK\x03\x04" + "the rest of the app"
	app, err := mobileapp.Load(fstest.MapFS{
		"dist/MailService.apk": {Data: []byte(apk)},
		"dist/android.json":    {Data: []byte(`{"version":"v1.4.0"}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	env.srv.SetAndroidApp(app)

	// No sign-in needed for either
	var got apps
	env.expect(env.do(http.MethodGet, "/api/apps", "", nil), http.StatusOK, &got)
	if got.Android == nil || got.Android.Version != "v1.4.0" || got.Android.SizeBytes != int64(len(apk)) ||
		got.Android.SHA256 != app.SHA256 || got.Android.URL != AndroidDownloadPath {
		t.Fatalf("android = %+v", got.Android)
	}

	rec := env.do(http.MethodGet, AndroidDownloadPath, "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != apk {
		t.Fatalf("download = %d %q", rec.Code, rec.Body.String())
	}
	h := rec.Header()
	if h.Get("Content-Type") != "application/vnd.android.package-archive" ||
		h.Get("Content-Disposition") != `attachment; filename="MailService-v1.4.0.apk"` ||
		h.Get("ETag") != `"`+app.SHA256+`"` {
		t.Errorf("headers = %v", h)
	}

	// An interrupted download resumes where it stopped
	req := httptest.NewRequest(http.MethodGet, AndroidDownloadPath, nil)
	req.Header.Set("Range", "bytes=4-")
	req.Header.Set("If-Range", `"`+app.SHA256+`"`)
	part := httptest.NewRecorder()
	env.handler.ServeHTTP(part, req)
	if part.Code != http.StatusPartialContent || part.Body.String() != apk[4:] {
		t.Errorf("range = %d %q", part.Code, part.Body.String())
	}

	if rec := env.do(http.MethodHead, AndroidDownloadPath, "", nil); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if rec := env.do(http.MethodPost, AndroidDownloadPath, "", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d", rec.Code)
	}
}
