package admin

import "testing"

func TestWriteKeyLimits(t *testing.T) {
	e := setup(t)
	db := e.api.Meta.DB()
	db.Exec(`INSERT INTO api_keys (id, project_id, organisation_id, kind, prefix, key_hash) VALUES (50, 1, 1, 'write', 'pk_test', x'50')`)
	body := map[string]any{"allowed_origins": []string{"https://shop.example/", "*.preview.example", ""}, "allowed_ips": []string{"203.0.113.9/24", " 198.51.100.7 "}}
	code, out := e.do("PATCH", "/api/projects/1/keys/50", 1, "", body)
	if code != 200 {
		t.Fatalf("limit: %d %v", code, out)
	}
	var origins, ips string
	db.QueryRow(`SELECT allowed_origins, allowed_ips FROM api_keys WHERE id = 50`).Scan(&origins, &ips)
	if origins != `["https://shop.example","*.preview.example"]` || ips != `["203.0.113.0/24","198.51.100.7/32"]` {
		t.Fatalf("stored: %s | %s", origins, ips)
	}
	for _, bad := range []map[string]any{
		{"allowed_origins": []string{"ftp://shop.example"}},
		{"allowed_origins": []string{"https://*"}},
		{"allowed_ips": []string{"not.an.ip"}},
	} {
		if code, _ := e.do("PATCH", "/api/projects/1/keys/50", 1, "", bad); code != 400 {
			t.Errorf("%v accepted: %d", bad, code)
		}
	}
	// a viewer can't change it; clearing both lists accepts any again
	if code, _ := e.do("PATCH", "/api/projects/1/keys/50", 3, "", map[string]any{}); code != 403 {
		t.Fatalf("a member changed it: %d", code)
	}
	e.do("PATCH", "/api/projects/1/keys/50", 1, "", map[string]any{"allowed_origins": []string{}, "allowed_ips": []string{}})
	var o2, i2 *string
	db.QueryRow(`SELECT allowed_origins, allowed_ips FROM api_keys WHERE id = 50`).Scan(&o2, &i2)
	if o2 != nil || i2 != nil {
		t.Fatal("clearing left a list behind")
	}
}
