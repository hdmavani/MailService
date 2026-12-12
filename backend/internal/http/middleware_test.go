package http

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hdmavani/MailService/pkg/logger"
)

// allowTime must reach the connection through the request logger's wrapper,
// or a slow send's reply is cut off by the server's WriteTimeout
func TestAllowTimeOutlivesWriteTimeout(t *testing.T) {
	s := &Server{logger: logger.New("ERROR")}
	slow := func(extend bool) http.Handler {
		return s.requestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if extend {
				allowTime(w, 5*time.Second)
			}
			time.Sleep(700 * time.Millisecond) // waiting on a relay
			io.WriteString(w, "sent")
		}))
	}

	for _, extend := range []bool{true, false} {
		srv := httptest.NewUnstartedServer(slow(extend))
		srv.Config.WriteTimeout = 300 * time.Millisecond
		srv.Start()

		res, err := http.Get(srv.URL)
		var body []byte
		if err == nil {
			body, err = io.ReadAll(res.Body)
			res.Body.Close()
		}
		srv.Close()

		if extend && (err != nil || string(body) != "sent") {
			t.Errorf("with allowTime: body %q, err %v; want the reply", body, err)
		}
		if !extend && err == nil && string(body) == "sent" {
			t.Errorf("without allowTime the reply arrived; the test no longer shows anything")
		}
	}
}
