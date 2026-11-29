package export

// Google Drive (PRD 39.5.2): the drive.file scope only, so the platform reaches only the files it
// created. One encrypted refresh token per destination. The copy lives in a folder
// "Clearlook data copy for <site>" with the same tree as a bucket.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"sync"

	"golang.org/x/oauth2"
)

const driveScope = "https://www.googleapis.com/auth/drive.file"

// Google is this install's OAuth client for Drive (PLATFORM_GOOGLE_CLIENT_ID and _SECRET). A
// self-hoster registers their own (PRD 39.4).
type Google struct {
	ClientID, ClientSecret string
	RedirectURL            string // <base>/oauth/google/callback
	// tests point these at a fake
	AuthURL, TokenURL, APIBase, UploadBase string
}

func (g Google) Ready() bool { return g.ClientID != "" && g.ClientSecret != "" }

func (g Google) oauth() *oauth2.Config {
	auth, tok := g.AuthURL, g.TokenURL
	if auth == "" {
		auth = "https://accounts.google.com/o/oauth2/v2/auth"
	}
	if tok == "" {
		tok = "https://oauth2.googleapis.com/token"
	}
	return &oauth2.Config{ClientID: g.ClientID, ClientSecret: g.ClientSecret, RedirectURL: g.RedirectURL, Scopes: []string{driveScope},
		Endpoint: oauth2.Endpoint{AuthURL: auth, TokenURL: tok}}
}

func (g Google) api() string {
	if g.APIBase != "" {
		return g.APIBase
	}
	return "https://www.googleapis.com/drive/v3"
}

func (g Google) upload() string {
	if g.UploadBase != "" {
		return g.UploadBase
	}
	return "https://www.googleapis.com/upload/drive/v3"
}

type driveDest struct {
	g      Google
	hc     *http.Client
	root   string // the copy's folder
	mu     sync.Mutex
	folder map[string]string // path → folder id, for this run
}

func (g Google) client(ctx context.Context, refresh string, allowLocal bool) *http.Client {
	base := &http.Client{Transport: transport(allowLocal)}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, base)
	return oauth2.NewClient(ctx, g.oauth().TokenSource(ctx, &oauth2.Token{RefreshToken: refresh}))
}

func (g Google) dest(ctx context.Context, r row, refresh string, allowLocal bool) (*driveDest, error) {
	if !g.Ready() {
		return nil, errors.New("this server is not set up for Google Drive yet")
	}
	if r.Cfg.FolderID == "" {
		return nil, classed{"not_found", errors.New("no Drive folder recorded")}
	}
	return &driveDest{g: g, hc: g.client(ctx, refresh, allowLocal), root: r.Cfg.FolderID, folder: map[string]string{}}, nil
}

// driveErr turns a Drive answer into a classed error
func driveErr(res *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<10))
	var e struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	json.Unmarshal(b, &e)
	reason := ""
	if len(e.Error.Errors) > 0 {
		reason = e.Error.Errors[0].Reason
	}
	msg := strings.TrimSpace(orStr(e.Error.Message, string(b)))
	err := fmt.Errorf("Google Drive answered %d: %s", res.StatusCode, msg)
	switch {
	case reason == "storageQuotaExceeded" || reason == "quotaExceeded" && strings.Contains(msg, "storage"):
		return classed{"quota_full", err}
	case strings.Contains(reason, "domainPolicy") || strings.Contains(msg, "admin_policy_enforced"):
		return classed{"admin_blocked", err}
	case res.StatusCode == 401 || reason == "authError":
		return classed{"auth_revoked", err}
	case res.StatusCode == 404:
		return classed{"not_found", err}
	case res.StatusCode == 403 && (reason == "insufficientFilePermissions" || reason == "forbidden"):
		return classed{"auth_revoked", err}
	case res.StatusCode == 429 || res.StatusCode >= 500 || reason == "rateLimitExceeded" || reason == "userRateLimitExceeded":
		return classed{"transient", err}
	}
	return err
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// tokenErr: a refresh that fails with invalid_grant means the person removed the app
func tokenErr(err error) error {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		if re.ErrorCode == "invalid_grant" || re.Response != nil && re.Response.StatusCode == 400 {
			return classed{"auth_revoked", err}
		}
		if strings.Contains(re.ErrorCode, "admin_policy") {
			return classed{"admin_blocked", err}
		}
	}
	return err
}

func (d *driveDest) do(req *http.Request, out any) error {
	res, err := d.hc.Do(req)
	if err != nil {
		return tokenErr(err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return driveErr(res)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
	}
	return nil
}

func driveQuote(s string) string { return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) }

// child finds or makes a folder named name under parent
func (d *driveDest) child(ctx context.Context, parent, name string) (string, error) {
	q := fmt.Sprintf("name = '%s' and '%s' in parents and mimeType = 'application/vnd.google-apps.folder' and trashed = false", driveQuote(name), driveQuote(parent))
	req, _ := http.NewRequestWithContext(ctx, "GET", d.g.api()+"/files?fields=files(id)&q="+url.QueryEscape(q), nil)
	var list struct {
		Files []struct {
			ID string `json:"id"`
		} `json:"files"`
	}
	if err := d.do(req, &list); err != nil {
		return "", err
	}
	if len(list.Files) > 0 {
		return list.Files[0].ID, nil
	}
	body, _ := json.Marshal(map[string]any{"name": name, "mimeType": "application/vnd.google-apps.folder", "parents": []string{parent}})
	req, _ = http.NewRequestWithContext(ctx, "POST", d.g.api()+"/files?fields=id", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	var f struct {
		ID string `json:"id"`
	}
	return f.ID, d.do(req, &f)
}

// dir returns the folder id for the directory part of key, making folders as needed
func (d *driveDest) dir(ctx context.Context, key string) (string, string, error) {
	parts := strings.Split(key, "/")
	name := parts[len(parts)-1]
	d.mu.Lock()
	defer d.mu.Unlock()
	parent, path := d.root, ""
	for _, p := range parts[:len(parts)-1] {
		path += p + "/"
		if id, ok := d.folder[path]; ok {
			parent = id
			continue
		}
		id, err := d.child(ctx, parent, p)
		if err != nil {
			return "", "", err
		}
		d.folder[path], parent = id, id
	}
	return parent, name, nil
}

// write creates the file, or updates it in place when its id is known (Drive does not overwrite by name)
func (d *driveDest) write(ctx context.Context, key string, body io.Reader, size int64, ctype, remoteID string) (string, error) {
	if remoteID != "" {
		req, _ := http.NewRequestWithContext(ctx, "PATCH", d.g.upload()+"/files/"+url.PathEscape(remoteID)+"?uploadType=media&fields=id", body)
		req.Header.Set("Content-Type", ctype)
		req.ContentLength = size
		var f struct {
			ID string `json:"id"`
		}
		err := d.do(req, &f)
		if classify(err) != "not_found" {
			return orStr(f.ID, remoteID), err
		}
		// deleted by hand: make it again
		if s, ok := body.(io.Seeker); ok {
			s.Seek(0, io.SeekStart)
		}
	}
	parent, name, err := d.dir(ctx, key)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	meta, _ := json.Marshal(map[string]any{"name": name, "parents": []string{parent}})
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", "application/json; charset=UTF-8")
	w, _ := mw.CreatePart(h)
	w.Write(meta)
	h = textproto.MIMEHeader{}
	h.Set("Content-Type", ctype)
	w, _ = mw.CreatePart(h)
	if _, err := io.Copy(w, body); err != nil {
		return "", err
	}
	mw.Close()
	req, _ := http.NewRequestWithContext(ctx, "POST", d.g.upload()+"/files?uploadType=multipart&fields=id", &buf)
	req.Header.Set("Content-Type", "multipart/related; boundary="+mw.Boundary())
	var f struct {
		ID string `json:"id"`
	}
	return f.ID, d.do(req, &f)
}

func (d *driveDest) Put(ctx context.Context, key, path, remoteID string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, _ := f.Stat()
	return d.write(ctx, key, f, st.Size(), "application/vnd.apache.parquet", remoteID)
}

func (d *driveDest) PutBytes(ctx context.Context, key string, b []byte, remoteID string) (string, error) {
	ct := "application/json"
	if strings.HasSuffix(key, ".txt") {
		ct = "text/plain"
	}
	return d.write(ctx, key, bytes.NewReader(b), int64(len(b)), ct, remoteID)
}

func (d *driveDest) Get(ctx context.Context, key string) ([]byte, error) {
	parent, name, err := d.dir(ctx, key)
	if err != nil {
		return nil, err
	}
	q := fmt.Sprintf("name = '%s' and '%s' in parents and trashed = false", driveQuote(name), driveQuote(parent))
	req, _ := http.NewRequestWithContext(ctx, "GET", d.g.api()+"/files?fields=files(id)&q="+url.QueryEscape(q), nil)
	var list struct {
		Files []struct {
			ID string `json:"id"`
		} `json:"files"`
	}
	if err := d.do(req, &list); err != nil {
		return nil, err
	}
	if len(list.Files) == 0 {
		return nil, classed{"not_found", errors.New("the file is not in Drive")}
	}
	req, _ = http.NewRequestWithContext(ctx, "GET", d.g.api()+"/files/"+url.PathEscape(list.Files[0].ID)+"?alt=media", nil)
	res, err := d.hc.Do(req)
	if err != nil {
		return nil, tokenErr(err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return nil, driveErr(res)
	}
	return io.ReadAll(io.LimitReader(res.Body, 64<<20))
}

// about: the Google account and the storage left, for the connected screen
func (d *driveDest) about(ctx context.Context) (email string, free int64, err error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", d.g.api()+"/about?fields=user(emailAddress),storageQuota(limit,usage)", nil)
	var a struct {
		User struct {
			Email string `json:"emailAddress"`
		} `json:"user"`
		Quota struct {
			Limit string `json:"limit"`
			Usage string `json:"usage"`
		} `json:"storageQuota"`
	}
	if err := d.do(req, &a); err != nil {
		return "", 0, err
	}
	var lim, use int64
	fmt.Sscan(a.Quota.Limit, &lim)
	fmt.Sscan(a.Quota.Usage, &use)
	if lim > 0 {
		free = lim - use
	} else {
		free = -1 // no limit
	}
	return a.User.Email, free, nil
}
