package export

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7/pkg/credentials"
	"golang.org/x/oauth2"
)

//go:embed aws-export-v1.yaml
var awsTemplate []byte

// API serves the "Store a copy in your own space" screens.
type API struct {
	E       *Engine
	BaseURL string
	Shared  bool
	// TemplateURL is where the CloudFormation template is published in S3 (quick-create links
	// need an S3 URL); empty means the screen offers the template as a download instead.
	TemplateURL string
	Person      func(http.HandlerFunc) http.HandlerFunc
	UserID      func(*http.Request) int64
	// Operator: the person who runs this server (sets up its Google client)
	Operator func(*http.Request) bool

	mu        sync.Mutex
	pending   map[string]googleStart // state → who asked, for the Drive popup
	cfPending map[string]*cfPending  // the same for the Cloudflare popup
}

type googleStart struct {
	project  int64
	user     int64
	verifier string
	at       time.Time
}

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

// SignInCallback, when set, finishes "Continue with Google" on the shared callback address; it
// reports false for a state that isn't its own (shared.Service.GoogleCallback).
var SignInCallback func(http.ResponseWriter, *http.Request) bool

// MoreCallbacks: other Google flows on the same registered address (Search Console), each
// answering only the states it made
var MoreCallbacks []func(http.ResponseWriter, *http.Request) bool

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}"
	mux.HandleFunc("GET "+p+"/destinations", guard("viewer", a.list))
	mux.HandleFunc("POST "+p+"/destinations/bucket", guard("admin", a.addBucket))
	mux.HandleFunc("GET "+p+"/destinations/aws/setup", guard("admin", a.awsSetup))
	mux.HandleFunc("POST "+p+"/destinations/aws", guard("admin", a.addAWS))
	mux.HandleFunc("POST "+p+"/destinations/google/start", guard("admin", a.googleStart))
	mux.HandleFunc("GET "+p+"/destinations/cloudflare", guard("admin", a.cloudflareSetup))
	mux.HandleFunc("POST "+p+"/destinations/cloudflare/token", guard("admin", a.cloudflareToken))
	mux.HandleFunc("POST "+p+"/destinations/cloudflare/start", guard("admin", a.cloudflareStart))
	mux.HandleFunc("GET /oauth/cloudflare/callback", a.Person(a.cloudflareCallback))
	mux.HandleFunc("POST "+p+"/destinations/{did}/test", guard("admin", a.test))
	mux.HandleFunc("POST "+p+"/destinations/{did}/pause", guard("admin", a.pauseDest))
	mux.HandleFunc("POST "+p+"/destinations/{did}/resume", guard("admin", a.resume))
	mux.HandleFunc("POST "+p+"/destinations/{did}/rotate-key", guard("admin", a.rotate))
	mux.HandleFunc("DELETE "+p+"/destinations/{did}", guard("admin", a.disconnect))
	mux.HandleFunc("GET "+p+"/exports/runs", guard("viewer", a.runs))
	mux.HandleFunc("POST "+p+"/exports/runs/{rid}/retry", guard("admin", a.retry))
	// one registered address for both Google flows: "Continue with Google" answers its own states
	mux.HandleFunc("GET /oauth/google/callback", func(w http.ResponseWriter, r *http.Request) {
		if SignInCallback != nil && SignInCallback(w, r) {
			return
		}
		for _, cb := range MoreCallbacks {
			if cb(w, r) {
				return
			}
		}
		a.Person(a.googleCallback)(w, r)
	})
	mux.HandleFunc("GET /api/instance/google", a.Person(a.googleSetup))
	mux.HandleFunc("PUT /api/instance/google", a.Person(a.googleSetup))
	mux.HandleFunc("GET /downloads/aws-export-v1.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-yaml; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="clearlook-data-copy.yaml"`)
		w.Write(awsTemplate)
	})
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func bad(code, msg string) map[string]string { return map[string]string{"code": code, "message": msg} }

func pid(r *http.Request) int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v)
}

func audit(action string, kv ...any) { slog.Info("audit", append([]any{"action", action}, kv...)...) }

func (a *API) base() string { return strings.TrimSuffix(a.BaseURL, "/") }

// destination ids are only ever looked at inside their own project
func (a *API) owned(r *http.Request) (row, bool) {
	did, _ := strconv.ParseInt(r.PathValue("did"), 10, 64)
	d, err := a.E.load(r.Context(), did)
	return d, err == nil && d.Project == pid(r)
}

/* ── list ── */

type destOut struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	Provider    string `json:"provider"`
	Name        string `json:"name"`
	Where       string `json:"where"`
	Status      string `json:"status"` // ok | behind | paused
	PauseClass  string `json:"pause_class,omitempty"`
	Message     string `json:"message,omitempty"`
	LastError   string `json:"last_error,omitempty"`
	LastSuccess string `json:"last_success_at,omitempty"`
	CopiedUpTo  string `json:"copied_up_to,omitempty"`
	BytesHeld   int64  `json:"bytes_held"`
	SecretLast4 string `json:"secret_last4,omitempty"`
	Frequency   int    `json:"frequency_hours"`
	CreatedAt   string `json:"created_at"`
}

func where(kind string, c Config) string {
	switch kind {
	case "gdrive":
		return strings.TrimSpace(c.FolderName + " in " + c.Account)
	default:
		return strings.TrimSuffix(c.Bucket+"/"+c.Prefix, "/")
	}
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := a.E.Meta.QueryContext(ctx, `SELECT id, kind, provider, name, config, status, coalesce(pause_class, ''), coalesce(last_error, ''), coalesce(last_success_at, ''),
		coalesce(watermark, ''), bytes_held, coalesce(secret_last4, ''), frequency_hours, created_at, coalesce(failing_since, '') FROM export_destinations WHERE project_id = ? ORDER BY read_order, id`, pid(r))
	if err != nil {
		send(w, 500, bad("internal", "Try again."))
		return
	}
	out := []destOut{}
	for rows.Next() {
		var d destOut
		var cfg, failing string
		rows.Scan(&d.ID, &d.Kind, &d.Provider, &d.Name, &cfg, &d.Status, &d.PauseClass, &d.LastError, &d.LastSuccess, &d.CopiedUpTo, &d.BytesHeld, &d.SecretLast4, &d.Frequency, &d.CreatedAt, &failing)
		var c Config
		json.Unmarshal([]byte(cfg), &c)
		d.Where = where(d.Kind, c)
		switch {
		case d.Status == "paused":
			d.Message = Plain(d.PauseClass)
		case failing != "" && time.Since(parse(failing)) > tell24h:
			d.Status, d.Message = "behind", "We've been trying to copy since "+parse(failing).Format("2 Jan 15:04 UTC")+". We'll keep trying."
		default:
			d.Status = "ok"
		}
		out = append(out, d)
	}
	rows.Close()
	events, perMonth := a.estimate(ctx, pid(r))
	rec := "gdrive"
	if events >= 10_000_000 {
		rec = "bucket"
	}
	send(w, 200, map[string]any{
		"destinations": out, "events_30d": events, "est_bytes_month": perMonth, "recommend": rec,
		"can": map[string]bool{"gdrive": a.E.google().Ready(), "aws": a.E.AWS.ready(),
			// Drive is not set up here, but the person looking can set it up
			"gdrive_setup": !a.E.google().Ready() && a.Operator != nil && a.Operator(r)},
		"held":   a.E.Held(ctx, pid(r)),
		"erased": a.E.Erased(ctx, pid(r)),
	})
}

// estimate: events in the last 30 days and the copy's size a month (about 70 bytes an event in ZSTD Parquet, an estimate)
func (a *API) estimate(ctx context.Context, project int64) (int64, int64) {
	if a.E.Events == nil {
		return 0, 0
	}
	var n int64
	a.E.Events.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE project_id = ? AND received_at > now() - INTERVAL 30 DAY`, uint64(project)).Scan(&n)
	return n, n * 70
}

/* ── adding a destination ── */

// startAt: the first window, from the oldest event still held, so the copy starts complete
func (a *API) startAt(ctx context.Context, project int64, freq int) time.Time {
	now := a.E.now()
	first := now
	if a.E.Events != nil {
		var t sql.NullTime
		a.E.Events.QueryRowContext(ctx, `SELECT min(received_at) FROM events WHERE project_id = ?`, uint64(project)).Scan(&t)
		if t.Valid && t.Time.Before(first) {
			first = t.Time
		}
	}
	return first.UTC().Truncate(time.Duration(freq) * time.Hour)
}

func (a *API) frequency() int {
	return 6
}

// create stores a destination row (and its sealed secret), returning its id
func (a *API) create(ctx context.Context, project, user int64, kind, provider, name string, c Config, secret string) (int64, error) {
	cfg, _ := json.Marshal(c)
	freq := a.frequency()
	var order int
	a.E.Meta.QueryRowContext(ctx, `SELECT coalesce(max(read_order), 0) + 1 FROM export_destinations WHERE project_id = ?`, project).Scan(&order)
	res, err := a.E.Meta.ExecContext(ctx, `INSERT INTO export_destinations (project_id, kind, provider, name, config, frequency_hours, start_at, read_order, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		project, kind, provider, name, string(cfg), freq, ts(a.startAt(ctx, project, freq)), order, user, ts(a.E.now()))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if secret != "" {
		sealed, err := sealSecret(a.E.Sealer, id, kind, secret)
		if err != nil {
			a.E.Meta.ExecContext(ctx, `DELETE FROM export_destinations WHERE id = ?`, id)
			return 0, err
		}
		last4 := secret
		if len(last4) > 4 {
			last4 = last4[len(last4)-4:]
		}
		if kind == "gdrive" {
			last4 = ""
		}
		a.E.Meta.ExecContext(ctx, `UPDATE export_destinations SET secret_ciphertext = ?, secret_last4 = nullif(?, '') WHERE id = ?`, sealed, last4, id)
	}
	audit("destination.created", "project_id", project, "destination_id", id, "kind", kind, "provider", provider, "user_id", user)
	return id, nil
}

// connectionCheck writes the check file (and reads it back) so a bad key fails now, not in 6 hours
func connectionCheck(ctx context.Context, d Destination, read bool) error {
	body := []byte("Clearlook wrote this file to check it can reach your copy. It is safe to delete.\n" + time.Now().UTC().Format(time.RFC3339) + "\n")
	if _, err := d.PutBytes(ctx, "_platform_connection_check.txt", body, ""); err != nil {
		return err
	}
	if read {
		if _, err := d.Get(ctx, "_platform_connection_check.txt"); err != nil {
			return err
		}
	}
	return nil
}

var providers = map[string]string{"r2": "Cloudflare R2", "b2": "Backblaze B2", "s3": "S3-compatible bucket"}

func (a *API) prefix(project int64) string { return fmt.Sprintf("platform/%d", project) }

// addBucket: POST destinations/bucket {provider, endpoint, bucket, region?, access_key_id, secret_access_key}
func (a *API) addBucket(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		Provider, Endpoint, Bucket, Region string
		AccessKeyID                        string `json:"access_key_id"`
		Secret                             string `json:"secret_access_key"`
	}
	if err := readJSON(r, &in); err != nil {
		send(w, 400, bad("invalid", "The form could not be read."))
		return
	}
	if providers[in.Provider] == "" {
		in.Provider = "s3"
	}
	in.Bucket, in.AccessKeyID, in.Secret = strings.TrimSpace(in.Bucket), strings.TrimSpace(in.AccessKeyID), strings.TrimSpace(in.Secret)
	// a private key or an account-wide credential is never what we ask for (BY-01)
	if strings.Contains(in.Secret, "PRIVATE KEY") || strings.Contains(in.AccessKeyID, "PRIVATE KEY") {
		send(w, 400, bad("credential_not_allowed", "That looks like a private key. We only take a key limited to one bucket."))
		return
	}
	if in.Bucket == "" || in.AccessKeyID == "" || in.Secret == "" || in.Endpoint == "" {
		send(w, 400, bad("missing", "Fill in the endpoint, bucket, key ID and secret."))
		return
	}
	if in.Region == "" && in.Provider == "r2" {
		in.Region = "auto"
	}
	c := Config{Endpoint: in.Endpoint, Bucket: in.Bucket, Region: in.Region, Prefix: a.prefix(pid(r)), AccessKeyID: in.AccessKeyID}
	d, err := newKeyDest(c, in.Secret, a.E.AllowLocal)
	if err != nil {
		send(w, 422, bad("test_write_failed", err.Error()))
		return
	}
	tc, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if err := connectionCheck(tc, d, true); err != nil {
		send(w, 422, bad("test_write_failed", "We could not write to the bucket: "+describe(err)+". "+Plain(classify(err))))
		return
	}
	id, err := a.create(ctx, pid(r), a.UserID(r), "s3_key", in.Provider, providers[in.Provider], c, in.Secret)
	if err != nil {
		send(w, 500, bad("internal", "The destination could not be saved. Try again."))
		return
	}
	a.E.Kick(id)
	send(w, 201, map[string]any{"id": id, "secret_last4": in.Secret[max(0, len(in.Secret)-4):]})
}

/* ── AWS: a stack in the customer's account, a role we assume with their External ID ── */

func (a *API) externalID(ctx context.Context, project int64) string {
	var id string
	a.E.Meta.QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.aws_external_id'), '') FROM projects WHERE id = ?`, project).Scan(&id)
	if id == "" {
		b := make([]byte, 20)
		rand.Read(b)
		id = "clearlook-" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
		a.E.Meta.ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.aws_external_id', ?) WHERE id = ?`, id, project)
	}
	return id
}

func (a *API) awsSetup(w http.ResponseWriter, r *http.Request) {
	if !a.E.AWS.ready() {
		send(w, 200, map[string]any{"ready": false})
		return
	}
	ext := a.externalID(r.Context(), pid(r))
	out := map[string]any{"ready": true, "external_id": ext, "account_id": a.E.AWS.AccountID, "prefix": a.prefix(pid(r)),
		"template_download": a.base() + "/downloads/aws-export-v1.yaml"}
	if a.TemplateURL != "" {
		q := url.Values{"templateURL": {a.TemplateURL}, "stackName": {"clearlook-data-copy"}, "param_PlatformAccountId": {a.E.AWS.AccountID},
			"param_ExternalId": {ext}, "param_Prefix": {a.prefix(pid(r))}}
		out["launch_url"] = "https://console.aws.amazon.com/cloudformation/home#/stacks/quickcreate?" + q.Encode()
	}
	send(w, 200, out)
}

func (a *API) addAWS(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !a.E.AWS.ready() {
		send(w, 409, bad("aws_not_ready", "This server is not set up for AWS roles yet. Use a bucket key instead."))
		return
	}
	var in struct {
		Bucket, Region string
		WriteRoleARN   string `json:"write_role_arn"`
		ReadRoleARN    string `json:"read_role_arn"`
	}
	readJSON(r, &in)
	in.Bucket, in.WriteRoleARN, in.ReadRoleARN = strings.TrimSpace(in.Bucket), strings.TrimSpace(in.WriteRoleARN), strings.TrimSpace(in.ReadRoleARN)
	if !strings.HasPrefix(in.WriteRoleARN, "arn:aws:iam::") || in.Bucket == "" {
		send(w, 400, bad("missing", "Paste the WriteRoleArn and BucketName from the stack's Outputs."))
		return
	}
	if in.Region == "" {
		in.Region = "us-east-1"
	}
	c := Config{Bucket: in.Bucket, Region: in.Region, Prefix: a.prefix(pid(r)), WriteRoleARN: in.WriteRoleARN, ReadRoleARN: in.ReadRoleARN, ExternalID: a.externalID(ctx, pid(r))}
	tc, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// the confused-deputy guard: the role must refuse us without the External ID
	if a.assumeWithout(tc, c) {
		send(w, 422, bad("role_missing_external_id", "Your role is missing a safety check: it lets us in without your External ID. Create the stack from our template, which adds it."))
		return
	}
	d, err := newRoleDest(c, a.E.AWS, c.WriteRoleARN, a.E.AllowLocal)
	if err == nil {
		err = connectionCheck(tc, d, false) // the write role cannot read, by design
	}
	if err != nil {
		send(w, 422, bad("test_write_failed", "We could not write to the bucket: "+describe(err)+". "+Plain(classify(err))))
		return
	}
	id, err := a.create(ctx, pid(r), a.UserID(r), "s3_role", "aws", "Amazon S3", c, "")
	if err != nil {
		send(w, 500, bad("internal", "The destination could not be saved. Try again."))
		return
	}
	a.E.Kick(id)
	send(w, 201, map[string]any{"id": id})
}

// assumeWithout reports whether the role can be assumed with no External ID (it must not be)
func (a *API) assumeWithout(ctx context.Context, c Config) bool {
	sts := a.E.AWS.STSEndpoint
	if sts == "" {
		sts = "https://sts.amazonaws.com"
	}
	cr := credentials.New(&credentials.STSAssumeRole{Client: &http.Client{Transport: transport(a.E.AllowLocal), Timeout: 15 * time.Second}, STSEndpoint: sts,
		Options: credentials.STSAssumeRoleOptions{AccessKey: a.E.AWS.AccessKeyID, SecretKey: a.E.AWS.SecretAccessKey,
			RoleARN: c.WriteRoleARN, RoleSessionName: "clearlook-check", Location: c.Region, DurationSeconds: 900}})
	_, err := cr.Get()
	return err == nil
}

/* ── Google Drive: a popup, the drive.file scope, a folder of our own ── */

func (a *API) googleStart(w http.ResponseWriter, r *http.Request) {
	g := a.E.google()
	if !g.Ready() {
		send(w, 409, bad("google_not_ready", "This server is not set up for Google Drive yet. Use a bucket instead."))
		return
	}
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	a.mu.Lock()
	if a.pending == nil {
		a.pending = map[string]googleStart{}
	}
	for k, v := range a.pending {
		if time.Since(v.at) > 15*time.Minute {
			delete(a.pending, k)
		}
	}
	a.pending[state] = googleStart{project: pid(r), user: a.UserID(r), verifier: verifier, at: time.Now()}
	a.mu.Unlock()
	u := g.oauth().AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"), oauth2.S256ChallengeOption(verifier))
	send(w, 200, map[string]string{"url": u})
}

var closePage = template.Must(template.New("close").Parse(`<!doctype html><meta charset="utf-8"><title>{{.Title}}</title>
<body style="font:15px/1.5 system-ui,sans-serif;display:grid;place-items:center;min-height:90vh;margin:0;color:#1a1a1a"><div style="max-width:360px;padding:16px"><h1 style="font-size:18px;font-weight:600;margin:0 0 4px">{{.Title}}</h1><p style="margin:0;color:#666">{{.Body}}</p></div>
<script>try{window.opener&&window.opener.postMessage({{.Msg}},{{.Origin}})}catch(e){}setTimeout(function(){window.close()},{{.Delay}})</script>`))

func (a *API) googleDone(w http.ResponseWriter, title, body string, msg map[string]any, delay int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	closePage.Execute(w, map[string]any{"Title": title, "Body": body, "Msg": msg, "Origin": a.base(), "Delay": delay})
}

func (a *API) googleCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	a.mu.Lock()
	st, ok := a.pending[q.Get("state")]
	delete(a.pending, q.Get("state"))
	a.mu.Unlock()
	fail := func(class, detail string) {
		slog.Info("google drive connect failed", "class", class, "detail", detail)
		a.googleDone(w, "Google Drive was not connected", Plain(class), map[string]any{"type": "clearlook:gdrive", "ok": false, "class": class, "message": Plain(class)}, 4000)
	}
	if !ok || st.user != a.UserID(r) || time.Since(st.at) > 15*time.Minute {
		fail("expired", "state")
		return
	}
	if e := q.Get("error"); e != "" {
		if strings.Contains(e, "admin_policy") {
			fail("admin_blocked", e)
		} else {
			a.googleDone(w, "Google Drive was not connected", "You closed Google's page, so nothing changed.", map[string]any{"type": "clearlook:gdrive", "ok": false, "class": "cancelled"}, 1500)
		}
		return
	}
	g := a.E.google()
	hc := &http.Client{Transport: transport(a.E.AllowLocal), Timeout: 20 * time.Second}
	tok, err := g.oauth().Exchange(context.WithValue(ctx, oauth2.HTTPClient, hc), q.Get("code"), oauth2.VerifierOption(st.verifier))
	if err != nil || tok.RefreshToken == "" {
		fail(classify(tokenErr(err)), fmt.Sprint(err))
		return
	}
	var site string
	a.E.Meta.QueryRowContext(ctx, `SELECT coalesce(nullif(json_extract(settings, '$.site_url'), ''), name) FROM projects WHERE id = ?`, st.project).Scan(&site)
	if u, err := url.Parse(site); err == nil && u.Host != "" {
		site = u.Host
	}
	d := &driveDest{g: g, hc: g.client(ctx, tok.RefreshToken, a.E.AllowLocal), root: "root", folder: map[string]string{}}
	folderName := "Clearlook data copy for " + site
	folder, err := d.child(ctx, "root", folderName)
	if err != nil {
		fail(classify(err), err.Error())
		return
	}
	d.root = folder
	if err := connectionCheck(ctx, d, false); err != nil {
		fail(classify(err), err.Error())
		return
	}
	email, free, _ := d.about(ctx)
	c := Config{FolderID: folder, FolderName: folderName, Account: email, Prefix: ""}
	id, err := a.create(ctx, st.project, st.user, "gdrive", "gdrive", "Google Drive", c, tok.RefreshToken)
	if err != nil {
		fail("transient", err.Error())
		return
	}
	a.E.Kick(id)
	a.googleDone(w, "Google Drive is connected", "Your first copy is starting. You can close this window.",
		map[string]any{"type": "clearlook:gdrive", "ok": true, "id": id, "account": email, "free_bytes": free}, 800)
}

/* ── one destination ── */

func (a *API) test(w http.ResponseWriter, r *http.Request) {
	d, ok := a.owned(r)
	if !ok {
		send(w, 404, bad("not_found", "That destination does not exist."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	dest, err := a.E.open(ctx, d)
	if err == nil {
		err = connectionCheck(ctx, dest, d.Kind == "s3_key")
	}
	audit("destination.tested", "destination_id", d.ID, "ok", err == nil)
	if err != nil {
		send(w, 200, map[string]any{"ok": false, "class": classify(err), "message": Plain(classify(err)), "detail": describe(err)})
		return
	}
	// a passing test resumes a paused destination (PRD 39.6.5)
	if d.Status == "paused" {
		a.doResume(ctx, d)
	}
	send(w, 200, map[string]any{"ok": true, "message": "We wrote a test file to your copy."})
}

func (a *API) pauseDest(w http.ResponseWriter, r *http.Request) {
	d, ok := a.owned(r)
	if !ok {
		send(w, 404, bad("not_found", "That destination does not exist."))
		return
	}
	a.E.pause(r.Context(), d, "user", "")
	send(w, 200, map[string]bool{"ok": true})
}

func (a *API) doResume(ctx context.Context, d row) {
	a.E.Meta.ExecContext(ctx, `UPDATE export_destinations SET status = 'active', pause_class = NULL, last_error = NULL, failing_since = NULL, told_24h = 0 WHERE id = ?`, d.ID)
	a.E.Meta.ExecContext(ctx, `UPDATE export_runs SET next_try_at = ? WHERE destination_id = ? AND status = 'failed'`, ts(a.E.now()), d.ID)
	audit("destination.resumed", "destination_id", d.ID)
	if a.E.Notice != nil {
		a.E.Notice(ctx, d.Project, fmt.Sprintf("export:%d", d.ID), "info", "Copying to "+d.Name+" again", "We'll copy what was missed, oldest first.")
	}
	a.E.Kick(d.ID)
}

func (a *API) resume(w http.ResponseWriter, r *http.Request) {
	d, ok := a.owned(r)
	if !ok {
		send(w, 404, bad("not_found", "That destination does not exist."))
		return
	}
	a.doResume(r.Context(), d)
	send(w, 200, map[string]bool{"ok": true})
}

// rotate: a new key for a bucket destination, tested before it replaces the old one
func (a *API) rotate(w http.ResponseWriter, r *http.Request) {
	d, ok := a.owned(r)
	if !ok || d.Kind != "s3_key" {
		send(w, 404, bad("not_found", "Only bucket keys can be replaced here."))
		return
	}
	var in struct {
		AccessKeyID string `json:"access_key_id"`
		Secret      string `json:"secret_access_key"`
	}
	readJSON(r, &in)
	c := d.Cfg
	c.AccessKeyID = strings.TrimSpace(in.AccessKeyID)
	secret := strings.TrimSpace(in.Secret)
	if c.AccessKeyID == "" || secret == "" || strings.Contains(secret, "PRIVATE KEY") {
		send(w, 400, bad("missing", "Paste the new key ID and secret."))
		return
	}
	dest, err := newKeyDest(c, secret, a.E.AllowLocal)
	if err == nil {
		err = connectionCheck(r.Context(), dest, true)
	}
	if err != nil {
		send(w, 422, bad("test_write_failed", "The new key could not write to the bucket: "+describe(err)))
		return
	}
	sealed, _ := sealSecret(a.E.Sealer, d.ID, d.Kind, secret)
	cfg, _ := json.Marshal(c)
	a.E.Meta.ExecContext(r.Context(), `UPDATE export_destinations SET config = ?, secret_ciphertext = ?, secret_last4 = ? WHERE id = ?`, string(cfg), sealed, secret[max(0, len(secret)-4):], d.ID)
	audit("destination.secret_rotated", "destination_id", d.ID)
	if d.Status == "paused" {
		a.doResume(r.Context(), d)
	}
	send(w, 200, map[string]bool{"ok": true})
}

// disconnect deletes what we hold at once; the files in the team's space stay theirs (PRD 39.5.8)
func (a *API) disconnect(w http.ResponseWriter, r *http.Request) {
	d, ok := a.owned(r)
	if !ok {
		send(w, 404, bad("not_found", "That destination does not exist."))
		return
	}
	ctx := r.Context()
	step := map[string]string{
		"s3_role": "Delete the clearlook-data-copy stack in CloudFormation to remove the role. The bucket and your files stay.",
		"gdrive":  "We removed our access. You can also check myaccount.google.com/permissions. The folder and your files stay.",
	}[d.Kind]
	if d.Kind == "s3_key" {
		step = "Delete the key at " + d.Name + " too. The bucket and your files stay."
	}
	if d.Kind == "gdrive" {
		if tok, err := openSecret(a.E.Sealer, d.ID, d.Kind, d.Secret); err == nil {
			req, _ := http.NewRequestWithContext(ctx, "POST", "https://oauth2.googleapis.com/revoke", strings.NewReader(url.Values{"token": {tok}}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req); err == nil {
				res.Body.Close()
			}
		}
	}
	a.E.Meta.ExecContext(ctx, `DELETE FROM export_files WHERE destination_id = ?`, d.ID)
	a.E.Meta.ExecContext(ctx, `DELETE FROM export_runs WHERE destination_id = ?`, d.ID)
	a.E.Meta.ExecContext(ctx, `DELETE FROM export_destinations WHERE id = ?`, d.ID)
	audit("destination.disconnected", "destination_id", d.ID, "project_id", d.Project, "kind", d.Kind)
	send(w, 200, map[string]string{"next_step": step})
}

/* ── run history ── */

func (a *API) runs(w http.ResponseWriter, r *http.Request) {
	lim, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if lim <= 0 || lim > 200 {
		lim = 20
	}
	q := `SELECT id, destination_id, data_kind, window_start, window_end, status, files, rows, bytes, coalesce(started_at, ''), coalesce(finished_at, ''), coalesce(error_class, ''), coalesce(error, ''), attempt
		FROM export_runs WHERE project_id = ?`
	args := []any{pid(r)}
	if did := r.URL.Query().Get("destination_id"); did != "" {
		q += ` AND destination_id = ?`
		args = append(args, did)
	}
	q += ` ORDER BY window_start DESC, data_kind LIMIT ?`
	args = append(args, lim)
	rows, err := a.E.Meta.QueryContext(r.Context(), q, args...)
	if err != nil {
		send(w, 500, bad("internal", "Try again."))
		return
	}
	defer rows.Close()
	type run struct {
		ID          string `json:"id"`
		Destination int64  `json:"destination_id"`
		Kind        string `json:"data_kind"`
		Start       string `json:"window_start"`
		End         string `json:"window_end"`
		Status      string `json:"status"`
		Files       int    `json:"files"`
		Rows        int64  `json:"rows"`
		Bytes       int64  `json:"bytes"`
		Started     string `json:"started_at"`
		Finished    string `json:"finished_at"`
		Class       string `json:"error_class,omitempty"`
		Error       string `json:"error,omitempty"`
		Message     string `json:"message,omitempty"`
		Attempt     int    `json:"attempt"`
	}
	out := []run{}
	for rows.Next() {
		var x run
		rows.Scan(&x.ID, &x.Destination, &x.Kind, &x.Start, &x.End, &x.Status, &x.Files, &x.Rows, &x.Bytes, &x.Started, &x.Finished, &x.Class, &x.Error, &x.Attempt)
		if x.Status == "failed" {
			x.Message = Plain(x.Class)
		}
		out = append(out, x)
	}
	send(w, 200, map[string]any{"runs": out})
}

func (a *API) retry(w http.ResponseWriter, r *http.Request) {
	var did int64
	err := a.E.Meta.QueryRowContext(r.Context(), `SELECT destination_id FROM export_runs WHERE id = ? AND project_id = ? AND status = 'failed'`, r.PathValue("rid"), pid(r)).Scan(&did)
	if err != nil {
		send(w, 404, bad("not_found", "That run is not waiting for a retry."))
		return
	}
	a.E.Meta.ExecContext(r.Context(), `UPDATE export_runs SET next_try_at = ? WHERE id = ?`, ts(a.E.now()), r.PathValue("rid"))
	audit("export.run_retried", "run_id", r.PathValue("rid"))
	a.E.Kick(did)
	send(w, 200, map[string]bool{"ok": true})
}
