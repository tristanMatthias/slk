package sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/tristanmatthias/slk/internal/slack"
)

// Files: Slack's three-step upload (ask where, send the bytes, share), and
// the bytes of the workspace's images, which need the token like Slack's.

const fileHost = "https://acme.slack.test"

func (w *World) rawFile(req *http.Request) (*http.Response, bool) {
	p := req.URL.Path
	reply := func(code int, b []byte, kind string) (*http.Response, bool) {
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {kind}}, Body: io.NopCloser(bytes.NewReader(b)), Request: req}, true
	}
	switch {
	case strings.HasPrefix(p, "/upload/"):
		id := strings.TrimPrefix(p, "/upload/")
		b, _ := io.ReadAll(req.Body)
		w.mu.Lock()
		defer w.mu.Unlock()
		if _, ok := w.uploadNames[id]; !ok {
			return reply(404, nil, "text/plain")
		}
		w.Uploads[id] = b
		return reply(200, []byte("OK - "+fmt.Sprint(len(b))), "text/plain")
	case strings.HasPrefix(p, "/files-pri/"):
		if !strings.HasPrefix(req.Header.Get("Authorization"), "Bearer ") {
			return reply(302, nil, "text/html") // Slack sends you to sign in
		}
		return reply(200, picture(), "image/png")
	}
	return nil, false
}

func (w *World) answerFiles(method string, q url.Values) (any, string) {
	switch method {
	case "files.getUploadURLExternal":
		if q.Get("filename") == "" || q.Get("length") == "" {
			return nil, "invalid_arguments"
		}
		id := fmt.Sprintf("F%06d", len(w.uploadNames)+1)
		w.uploadNames[id] = q.Get("filename")
		return obj{"upload_url": fileHost + "/upload/" + id, "file_id": id}, ""
	case "files.completeUploadExternal":
		var files []struct{ ID, Title string }
		if json.Unmarshal([]byte(q.Get("files")), &files) != nil || len(files) == 0 {
			return nil, "invalid_arguments"
		}
		var shared []slack.File
		for _, f := range files {
			data, ok := w.Uploads[f.ID]
			if !ok {
				return nil, "file_not_found"
			}
			shared = append(shared, imageFile(f.ID, w.uploadNames[f.ID], int64(len(data))))
		}
		m := w.post(Me, q.Get("channel_id"), q.Get("thread_ts"), q.Get("initial_comment"), false)
		w.withFiles(m, shared)
		return obj{"files": files}, ""
	}
	return nil, "unknown_method"
}

// withFiles puts files on a message that's been posted.
func (w *World) withFiles(m slack.Message, files []slack.File) {
	ms := w.Msgs[m.Channel]
	for i := range ms {
		if ms[i].TS == m.TS {
			ms[i].Files = files
		}
	}
}

// imageFile is a picture in the workspace.
func imageFile(id, name string, size int64) slack.File {
	u := fileHost + "/files-pri/T1-" + id + "/" + name
	return slack.File{ID: id, Name: name, Title: name, Mimetype: "image/png", Size: size, URL: u, Private: u, Thumb480: u, W: 480, H: 270}
}

// picture is the simulator's one image: a sunset, more or less.
func picture() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 480, 270))
	for y := 0; y < 270; y++ {
		for x := 0; x < 480; x++ {
			img.Set(x, y, color.RGBA{uint8(200 + 55*y/270), uint8(80 + 120*x/480), uint8(160 - 100*y/270), 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}
