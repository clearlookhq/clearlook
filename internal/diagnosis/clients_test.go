package diagnosis

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestClients(t *testing.T) {
	p, _, mux := newPublic(t)
	ctx := context.Background()
	code, out := call(mux, "POST", "/api/projects/1/diagnosis/clients", `{"sites":["https://www.one.dev/menu","one.dev","two.dev"," "],"by":"  Ada   Studio "}`)
	if code != 200 || len(out["sites"].([]any)) != 2 || out["left"].(float64) != clientsDay-2 {
		t.Fatalf("%d %v", code, out)
	}
	settle(t, p, "one.dev")
	settle(t, p, "two.dev")
	code, out = call(mux, "GET", "/api/projects/1/diagnosis/clients", "")
	list, _ := out["sites"].([]any)
	if code != 200 || out["by"] != "Ada Studio" || len(list) != 2 {
		t.Fatalf("%d %v", code, out)
	}
	one := list[0].(map[string]any)
	if one["state"] != "ok" || one["title"] == "" || len(one["token"].(string)) < 20 {
		t.Fatalf("%v", one)
	}
	link := "/api/client/" + one["token"].(string)
	code, out = call(mux, "GET", link, "")
	if code != 200 || out["by"] != "Ada Studio" || out["view"].(map[string]any)["state"] != "ok" {
		t.Fatalf("%d %v", code, out)
	}
	// another project sees none of it, and can't remove it
	if _, out := call(mux, "GET", "/api/projects/2/diagnosis/clients", ""); len(out["sites"].([]any)) != 0 {
		t.Error("another project's sites")
	}
	call(mux, "DELETE", "/api/projects/2/diagnosis/clients/one.dev", "")
	if code, _ := call(mux, "GET", link, ""); code != 200 {
		t.Error("another project took the link away")
	}
	// an owner who asked to be left alone is, behind the link too
	p.hide(ctx, one["host"].(string), "owner")
	if _, out := call(mux, "GET", link, ""); out["view"].(map[string]any)["report"] != nil {
		t.Error("a hidden site's report is still behind the link")
	}
	call(mux, "DELETE", "/api/projects/1/diagnosis/clients/"+one["host"].(string), "")
	if code, _ := call(mux, "GET", link, ""); code != 404 {
		t.Error("a removed site's link still works")
	}
	for _, bad := range []string{`{"sites":["127.0.0.1"]}`, `{"sites":["localhost"]}`, `{`} {
		if code, _ := call(mux, "POST", "/api/projects/1/diagnosis/clients", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	many, _ := json.Marshal(map[string]any{"sites": strings.Split(strings.TrimSuffix(strings.Repeat("x.dev,", clientsCall+1), ","), ",")})
	if code, _ := call(mux, "POST", "/api/projects/1/diagnosis/clients", string(many)); code != 400 {
		t.Errorf("too many at once: %d", code)
	}
	// the day's allowance
	for i := 0; i < clientsDay; i++ {
		p.DB.Exec(`INSERT INTO client_asks (project_id, at) VALUES (1, ?)`, p.now().UTC().Format(time.RFC3339))
	}
	_, out = call(mux, "POST", "/api/projects/1/diagnosis/clients", `{"sites":["three.dev"]}`)
	if s := fmt.Sprint(out["sites"]); !strings.Contains(s, "refused") || !strings.Contains(s, "tomorrow") {
		t.Errorf("past the allowance: %v", out)
	}
}
