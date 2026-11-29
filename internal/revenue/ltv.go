package revenue

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

/* Lifetime value per person (Databuddy parity, the users list): what each person has paid, net of
 * refunds, in the project's main currency. People are ids from the people list: a signed-in user
 * id or a device id; a payment counts for either. Live payments only. */

func (a *API) ltv(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		IDs []string `json:"ids"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil || len(in.IDs) > 200 {
		send(w, 400, problem("invalid_body", "Send up to 200 ids."))
		return
	}
	project := pid(r)
	cur := ""
	a.DB.QueryRowContext(ctx, `SELECT currency FROM payments WHERE project_id = ? AND environment = 'production' GROUP BY currency ORDER BY count(*) DESC LIMIT 1`, project).Scan(&cur)
	out := map[string]float64{}
	if cur == "" || len(in.IDs) == 0 {
		send(w, 200, map[string]any{"currency": cur, "values": out})
		return
	}
	want := map[string]bool{}
	args := []any{project}
	marks := make([]string, 0, len(in.IDs))
	for _, id := range in.IDs {
		if id == "" || len(id) > 200 || want[id] {
			continue
		}
		want[id] = true
		marks = append(marks, "?")
		args = append(args, id)
	}
	if len(marks) == 0 {
		send(w, 200, map[string]any{"currency": cur, "values": out})
		return
	}
	list := strings.Join(marks, ",")
	args = append(args, args[1:]...)
	rows, err := a.DB.QueryContext(ctx, `SELECT user_id, visitor_id, amount_minor - refunded_minor, currency, paid_at FROM payments
		WHERE project_id = ? AND environment = 'production' AND status NOT IN ('seen', 'failed') AND (user_id IN (`+list+`) OR visitor_id IN (`+list+`))`, args...)
	if err != nil {
		send(w, 500, problem("internal", "Revenue could not be read."))
		return
	}
	defer rows.Close()
	for rows.Next() {
		var user, visitor, c, at string
		var minor int64
		rows.Scan(&user, &visitor, &minor, &c, &at)
		day, _ := time.Parse(time.RFC3339Nano, at)
		v, _, err := Convert(ctx, a.DB, minor, c, cur, day)
		if err != nil {
			if !strings.EqualFold(c, cur) {
				continue
			}
			v = Major(minor, c)
		}
		// a payment carrying both ids counts once, for the signed-in person when they're asked about
		if want[user] {
			out[user] += v
		} else if want[visitor] {
			out[visitor] += v
		}
	}
	send(w, 200, map[string]any{"currency": cur, "values": out})
}
