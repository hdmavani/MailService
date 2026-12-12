package http

import (
	"net/http"
	"time"

	"github.com/hdmavani/MailService/internal/mobileapp"
)

// AndroidDownloadPath is where the Android app is served. It ends in .apk
// because some Android browsers decide what a download is from the URL.
const AndroidDownloadPath = "/download/MailService.apk"

// apkDownloadTime is how long one download may take: far longer than the
// server's write timeout, for phones on slow connections
const apkDownloadTime = 15 * time.Minute

// SetAndroidApp sets the Android app offered for download (nil for none)
func (s *Server) SetAndroidApp(app *mobileapp.Android) {
	s.android = app
}

// appInfo describes a download in GET /api/apps
type appInfo struct {
	Version   string `json:"version,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	URL       string `json:"url"`
}

// handleListApps says which mobile apps this server offers. It is public, so
// the sign-in page can link the app for someone setting up a new phone.
func (s *Server) handleListApps(w http.ResponseWriter, r *http.Request) {
	res := struct {
		Android *appInfo `json:"android"`
	}{}
	if app := s.android; app != nil {
		res.Android = &appInfo{Version: app.Version, SizeBytes: app.Size, SHA256: app.SHA256, URL: AndroidDownloadPath}
	}
	w.Header().Set("Cache-Control", "no-cache")
	respondJSON(w, http.StatusOK, res)
}

// handleDownloadAndroid serves the APK as a download. Public: the app holds
// no secrets, and it signs in to this server like the dashboard does.
func (s *Server) handleDownloadAndroid(w http.ResponseWriter, r *http.Request) {
	app := s.android
	if app == nil {
		http.Error(w, "The Android app is not included in this build of maild.", http.StatusNotFound)
		return
	}
	f, err := app.Open()
	if err != nil {
		s.logger.Error("failed to open the embedded APK", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	// Not every wrapper can extend the deadline; then the default stands
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(apkDownloadTime))

	h := w.Header()
	h.Set("Content-Type", "application/vnd.android.package-archive")
	h.Set("Content-Disposition", `attachment; filename="`+app.FileName()+`"`)
	// Revalidated on every load, so an upgraded maild hands out its new app;
	// the hash lets an interrupted download resume with a Range request
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", `"`+app.SHA256+`"`)
	http.ServeContent(w, r, "", time.Time{}, f)
}
