package export

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Destination is one place a copy is written. Keys are relative to the destination's prefix.
type Destination interface {
	// Put writes a local file at key, replacing what is there; remoteID is set by Drive.
	Put(ctx context.Context, key, path, remoteID string) (string, error)
	PutBytes(ctx context.Context, key string, b []byte, remoteID string) (string, error)
	Get(ctx context.Context, key string) ([]byte, error)
}

// Config is a destination's settings that are not secret.
type Config struct {
	Endpoint     string `json:"endpoint,omitempty"` // https://<account>.r2.cloudflarestorage.com, s3.us-west-004.backblazeb2.com
	Bucket       string `json:"bucket,omitempty"`
	Region       string `json:"region,omitempty"`
	Prefix       string `json:"prefix"`
	AccessKeyID  string `json:"access_key_id,omitempty"` // not secret: names the key; the secret is sealed
	WriteRoleARN string `json:"write_role_arn,omitempty"`
	ReadRoleARN  string `json:"read_role_arn,omitempty"`
	ExternalID   string `json:"external_id,omitempty"`
	FolderID     string `json:"folder_id,omitempty"` // Drive
	FolderName   string `json:"folder_name,omitempty"`
	Account      string `json:"account,omitempty"` // Drive: the Google account's email
}

// publicDialer refuses private and local addresses, so a pasted endpoint cannot reach inside
func publicDialer(allowLocal bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return err
		}
		ip = ip.Unmap()
		if !allowLocal && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() || !ip.IsGlobalUnicast() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip)) {
			return errors.New("that endpoint is on a private network")
		}
		return nil
	}}
	return d.DialContext
}

func transport(allowLocal bool) *http.Transport {
	return &http.Transport{DialContext: publicDialer(allowLocal), Proxy: nil, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 60 * time.Second, MaxIdleConnsPerHost: 4}
}

// parseEndpoint accepts "https://host", "host" or "host:port"; plain http only for local tests
func parseEndpoint(raw string, allowLocal bool) (host string, secure bool, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false, errors.New("the endpoint is missing")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Path != "" && u.Path != "/") {
		return "", false, errors.New("the endpoint should be a host name, like <account>.r2.cloudflarestorage.com")
	}
	if u.Scheme == "http" && !allowLocal {
		return "", false, errors.New("the endpoint must use https")
	}
	return u.Host, u.Scheme == "https", nil
}

type s3Dest struct {
	cl     *minio.Client
	bucket string
	prefix string
}

func (s *s3Dest) full(key string) string { return strings.TrimSuffix(s.prefix, "/") + "/" + key }

func (s *s3Dest) Put(ctx context.Context, key, path, _ string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, _ := f.Stat()
	_, err = s.cl.PutObject(ctx, s.bucket, s.full(key), f, st.Size(), minio.PutObjectOptions{ContentType: "application/vnd.apache.parquet"})
	return "", err
}

func (s *s3Dest) PutBytes(ctx context.Context, key string, b []byte, _ string) (string, error) {
	ct := "application/json"
	if strings.HasSuffix(key, ".txt") {
		ct = "text/plain; charset=utf-8"
	}
	_, err := s.cl.PutObject(ctx, s.bucket, s.full(key), bytes.NewReader(b), int64(len(b)), minio.PutObjectOptions{ContentType: ct})
	return "", err
}

func (s *s3Dest) Get(ctx context.Context, key string) ([]byte, error) {
	o, err := s.cl.GetObject(ctx, s.bucket, s.full(key), minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer o.Close()
	return io.ReadAll(io.LimitReader(o, 64<<20))
}

// newKeyDest: an S3-compatible bucket reached with a key scoped to it (R2, B2, S3, MinIO)
func newKeyDest(c Config, secret string, allowLocal bool) (*s3Dest, error) {
	host, secure, err := parseEndpoint(c.Endpoint, allowLocal)
	if err != nil {
		return nil, err
	}
	cl, err := minio.New(host, &minio.Options{Creds: credentials.NewStaticV4(c.AccessKeyID, secret, ""), Secure: secure, Region: c.Region, Transport: transport(allowLocal), MaxRetries: 1}) // the engine retries with its own backoff
	if err != nil {
		return nil, err
	}
	return &s3Dest{cl: cl, bucket: c.Bucket, prefix: c.Prefix}, nil
}

// AWS is the platform's own AWS identity, the one customers' roles trust (PRD 39.5.3). Its keys
// come from PLATFORM_AWS_ACCESS_KEY_ID and PLATFORM_AWS_SECRET_ACCESS_KEY; AccountID names it in
// the CloudFormation template.
type AWS struct {
	AccessKeyID, SecretAccessKey, AccountID string
	STSEndpoint                             string // tests
}

func (a AWS) ready() bool { return a.AccessKeyID != "" && a.SecretAccessKey != "" && a.AccountID != "" }

// newRoleDest: a bucket in the customer's AWS account, written through a role the platform
// assumes with the team's External ID
func newRoleDest(c Config, a AWS, roleARN string, allowLocal bool) (*s3Dest, error) {
	if !a.ready() {
		return nil, errors.New("this server is not set up for AWS roles yet")
	}
	region := c.Region
	if region == "" {
		region = "us-east-1"
	}
	sts := a.STSEndpoint
	if sts == "" {
		sts = "https://sts.amazonaws.com"
	}
	if a.AccessKeyID == "" || a.SecretAccessKey == "" {
		return nil, errors.New("this server is not set up for AWS roles yet")
	}
	creds := credentials.New(&credentials.STSAssumeRole{Client: &http.Client{Transport: transport(allowLocal), Timeout: 20 * time.Second}, STSEndpoint: sts,
		Options: credentials.STSAssumeRoleOptions{AccessKey: a.AccessKeyID, SecretKey: a.SecretAccessKey, RoleARN: roleARN,
			RoleSessionName: "clearlook-export", ExternalID: c.ExternalID, Location: region, DurationSeconds: 3600}})
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = "s3." + region + ".amazonaws.com"
	}
	host, secure, err := parseEndpoint(endpoint, allowLocal)
	if err != nil {
		return nil, err
	}
	cl, err := minio.New(host, &minio.Options{Creds: creds, Secure: secure, Region: region, Transport: transport(allowLocal), MaxRetries: 1})
	if err != nil {
		return nil, err
	}
	return &s3Dest{cl: cl, bucket: c.Bucket, prefix: c.Prefix}, nil
}

// errClass sorts a failure into the classes the screens explain (PRD 39.5.6)
type classed struct {
	class string
	err   error
}

func (c classed) Error() string { return c.err.Error() }
func (c classed) Unwrap() error { return c.err }

func classify(err error) string {
	if err == nil {
		return ""
	}
	var c classed
	if errors.As(err, &c) {
		return c.class
	}
	r := minio.ToErrorResponse(err)
	switch r.Code {
	case "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch", "InvalidToken", "ExpiredToken", "AllAccessDisabled", "Unauthorized", "InvalidClientTokenId":
		return "auth_revoked"
	case "NoSuchBucket":
		return "not_found"
	case "QuotaExceeded", "StorageQuotaExceeded", "CapExceeded", "AccountOverQuota":
		return "quota_full"
	}
	switch r.StatusCode {
	case 401, 403:
		return "auth_revoked"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "AccessDenied") || strings.Contains(msg, "not authorized to perform: sts:AssumeRole"):
		return "auth_revoked"
	case strings.Contains(msg, "private network") || strings.Contains(msg, "endpoint"):
		return "not_found"
	}
	return "transient"
}

// Plain says what broke and the one step that fixes it (PRD 39.5.6)
func Plain(class string) string {
	switch class {
	case "auth_revoked":
		return "We can't write to your copy any more. Did someone delete the stack, key or app access? Reconnect to continue."
	case "not_found":
		return "Your bucket or folder is gone. Reconnect and we'll start a new copy from what we still hold."
	case "quota_full":
		return "Your storage is full. Free up space or switch to another place."
	case "admin_blocked":
		return "Your Google Workspace admin doesn't allow new apps. Ask them to allow this app, or choose a bucket instead."
	case "user":
		return "Paused. Resume to copy what you missed."
	}
	return "We'll keep trying."
}

func describe(err error) string {
	r := minio.ToErrorResponse(err)
	if r.Code != "" && r.Message != "" {
		return fmt.Sprintf("%s: %s", r.Code, r.Message)
	}
	return err.Error()
}
