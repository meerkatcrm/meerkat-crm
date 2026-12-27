package middleware

import (
	"bytes"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// slowUpload sends a multipart form in two halves with a pause that outlasts the
// server's read timeout, and returns the status, or an error when the server gave up.
func slowUpload(t *testing.T, addr, contentType string, body []byte, pause time.Duration) (int, error) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	defer conn.Close()
	head := "POST /upload HTTP/1.1\r\nHost: test\r\nConnection: close\r\nContent-Type: " + contentType +
		"\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n"
	_, err = conn.Write(append([]byte(head), body[:len(body)/2]...))
	require.NoError(t, err)
	time.Sleep(pause)
	if _, err := conn.Write(body[len(body)/2:]); err != nil {
		return 0, err
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	answer, err := io.ReadAll(conn)
	if err != nil || len(answer) < 12 {
		return 0, io.ErrUnexpectedEOF
	}
	return int(answer[9]-'0')*100 + int(answer[10]-'0')*10 + int(answer[11]-'0'), nil
}

func TestUploadDeadlineMiddleware_LetsASlowUploadFinish(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const serverTimeout = 300 * time.Millisecond

	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	part, err := w.CreateFormFile("photo", "p.jpg")
	require.NoError(t, err)
	_, err = part.Write(bytes.Repeat([]byte("x"), 2000))
	require.NoError(t, err)
	require.NoError(t, w.Close())

	serve := func(withMiddleware bool) string {
		r := gin.New()
		if withMiddleware {
			r.Use(UploadDeadlineMiddleware(serverTimeout))
		}
		r.POST("/upload", func(c *gin.Context) {
			if _, err := c.FormFile("photo"); err != nil {
				c.Status(http.StatusBadRequest)
				return
			}
			c.Status(http.StatusOK)
		})
		srv := httptest.NewUnstartedServer(r)
		srv.Config.ReadTimeout = serverTimeout
		srv.Config.WriteTimeout = serverTimeout
		srv.Start()
		t.Cleanup(srv.Close)
		return srv.Listener.Addr().String()
	}

	status, err := slowUpload(t, serve(true), w.FormDataContentType(), form.Bytes(), 3*serverTimeout)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status, "the upload outlasted the server's timeouts and was still answered")

	// Without it the same upload fails: the test above would pass for the wrong reason otherwise
	status, err = slowUpload(t, serve(false), w.FormDataContentType(), form.Bytes(), 3*serverTimeout)
	assert.False(t, err == nil && status == http.StatusOK, "the server's own timeout cuts the slow upload off")
}

func TestUploadDeadlineMiddleware_LeavesOtherRequestsAlone(t *testing.T) {
	json, _ := http.NewRequest(http.MethodPost, "/", nil)
	json.Header.Set("Content-Type", "application/json")
	assert.False(t, isUpload(json))

	get, _ := http.NewRequest(http.MethodGet, "/", nil)
	get.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	assert.False(t, isUpload(get))

	upload, _ := http.NewRequest(http.MethodPost, "/", nil)
	upload.Header.Set("Content-Type", "Multipart/Form-Data; boundary=x")
	assert.True(t, isUpload(upload))
}
