package checkup

import (
	"context"
	"errors"
	"testing"
)

// PI-4: the rewrite is used only when it keeps the evidence's numbers; any new number, a missing
// finding, a dash or no model at all sends the template wording
func TestReword(t *testing.T) {
	ctx := context.Background()
	head := "1,204 visitors last week, up 18% on the week before."
	fs := []Finding{{Title: "Google grew", Detail: "312 visitors, was 201.", Next: "Open Sources.", Link: "/p/1/web"}}
	say := func(reply string) Words {
		return func(context.Context, string, string) (string, error) { return reply, nil }
	}
	h, got, ai := Reword(ctx, say(`{"headline":"1204 people came by, 18% more than before.","findings":[{"title":"More from Google","detail":"Google sent 312 visitors, up from 201.","next":"See Sources."}]}`), head, fs)
	if !ai || h != "1204 people came by, 18% more than before." || got[0].Link != "/p/1/web" || got[0].Title != "More from Google" {
		t.Fatalf("good rewrite dropped: %v %q %+v", ai, h, got)
	}
	for name, reply := range map[string]string{
		"new number":      `{"headline":"1,204 visitors, about 1,200.","findings":[{"title":"Google","detail":"312 visitors, was 201.","next":""}]}`,
		"computed number": `{"headline":"1,204 visitors.","findings":[{"title":"Google","detail":"111 more visitors.","next":""}]}`,
		"missing finding": `{"headline":"1,204 visitors.","findings":[]}`,
		"dash":            `{"headline":"1,204 visitors — up 18%.","findings":[{"title":"Google","detail":"312, was 201.","next":""}]}`,
		"not json":        `Here is your summary`,
	} {
		if h, got, ai := Reword(ctx, say(reply), head, fs); ai || h != head || got[0].Title != "Google grew" {
			t.Fatalf("%s: rewrite used", name)
		}
	}
	if _, _, ai := Reword(ctx, nil, head, fs); ai {
		t.Fatal("no model, still reworded")
	}
	if _, _, ai := Reword(ctx, func(context.Context, string, string) (string, error) { return "", errors.New("down") }, head, fs); ai {
		t.Fatal("model error, still reworded")
	}
}
