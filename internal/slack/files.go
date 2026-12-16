package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// Download fetches a file's bytes (url_private or a thumbnail), which need
// the token.
func (c *Client) Download(u string, limit int64) ([]byte, error) {
	tok, err := c.tokens.Token(context.Background())
	if err != nil && tok == "" {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching the file: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("the file is over %d MB", limit>>20)
	}
	return b, err
}

// Upload is a file to send: its name and bytes.
type Upload struct {
	Name string
	Data []byte
}

// SendFiles posts files to a conversation (or thread), with text as the
// message: Slack's upload in three steps (ask where, send the bytes there,
// then share them).
func (c *Client) SendFiles(channel, thread, text string, files []Upload) error {
	type done struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	var shared []done
	for _, f := range files {
		var r struct {
			UploadURL string `json:"upload_url"`
			FileID    string `json:"file_id"`
		}
		if err := c.call("files.getUploadURLExternal", url.Values{"filename": {f.Name}, "length": {strconv.Itoa(len(f.Data))}}, &r); err != nil {
			return err
		}
		resp, err := c.HTTP.Post(r.UploadURL, "application/octet-stream", bytes.NewReader(f.Data))
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("uploading %s: %s", f.Name, resp.Status)
		}
		shared = append(shared, done{r.FileID, f.Name})
	}
	list, _ := json.Marshal(shared)
	params := url.Values{"files": {string(list)}, "channel_id": {channel}}
	if thread != "" {
		params.Set("thread_ts", thread)
	}
	if text != "" {
		params.Set("initial_comment", text)
	}
	c.wrote.Add(1)
	return c.call("files.completeUploadExternal", params, nil)
}
