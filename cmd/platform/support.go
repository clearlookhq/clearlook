package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/audit"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// platform support grant|list|end: the operator reaching into one customer's team, from a shell on
// the server, for a few hours at most, with a reason. Every grant and every end goes in the audit
// log. Off-server nobody can open one: the app has no button for it.
//
//	platform support grant --team 12 --hours 2 --reason "they asked for help with their funnel" --data-dir …
//	platform support list --data-dir …
//	platform support end --team 12 --data-dir …
func supportCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("say what to do: grant, list or end")
	}
	what, rest := args[0], args[1:]
	fs := flag.NewFlagSet("support", flag.ContinueOnError)
	team := fs.Int64("team", 0, "the team (organisation id)")
	hours := fs.Float64("hours", 2, "how long, at most 24")
	reason := fs.String("reason", "", "why (kept in the audit log)")
	who := fs.String("operator", "", "the operator's email (when there is more than one)")
	var pass []string
	for i := 0; i < len(rest); i++ { // our flags here, the server's (--data-dir …) to flags()
		k := strings.TrimLeft(strings.SplitN(rest[i], "=", 2)[0], "-")
		if fs.Lookup(k) != nil {
			if strings.Contains(rest[i], "=") {
				fs.Parse([]string{rest[i]})
			} else if i+1 < len(rest) {
				fs.Parse([]string{rest[i], rest[i+1]})
				i++
			}
			continue
		}
		pass = append(pass, rest[i])
	}
	o, err := flags("support", pass)
	if err != nil {
		return err
	}
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, o.dataDir)
	if err != nil {
		return err
	}
	defer meta.Close()
	db := meta.DB()
	log := slog.New(audit.NewHandler(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}), db))
	now := time.Now().UTC()

	switch what {
	case "list":
		rows, err := db.QueryContext(ctx, `SELECT g.organisation_id, o.name, u.email, g.reason, g.expires_at FROM support_access g
			JOIN organisations o ON o.id = g.organisation_id JOIN users u ON u.id = g.user_id
			WHERE g.ended_at IS NULL AND g.expires_at > ? ORDER BY g.expires_at`, now.Format(time.RFC3339Nano))
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var id int64
			var name, email, why, until string
			rows.Scan(&id, &name, &email, &why, &until)
			fmt.Printf("team %d (%s): %s until %s, because: %s\n", id, name, email, until, why)
			n++
		}
		if n == 0 {
			fmt.Println("No support access is open.")
		}
		return nil
	case "grant", "end":
	default:
		return fmt.Errorf("unknown: %s (grant, list or end)", what)
	}
	if *team == 0 {
		return errors.New("say which team: --team <id>")
	}
	uid, email, err := operator(ctx, db, *who)
	if err != nil {
		return err
	}
	var name string
	if db.QueryRowContext(ctx, `SELECT name FROM organisations WHERE id = ?`, *team).Scan(&name) != nil {
		return fmt.Errorf("no team %d", *team)
	}
	if what == "end" {
		res, err := db.ExecContext(ctx, `UPDATE support_access SET ended_at = ? WHERE user_id = ? AND organisation_id = ? AND ended_at IS NULL`, now.Format(time.RFC3339Nano), uid, *team)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		log.Info("audit", "action", "support_access_ended", "user_id", uid, "organisation_id", *team, "grants", n)
		fmt.Printf("Support access to team %d (%s) ended for %s.\n", *team, name, email)
		return nil
	}
	if strings.TrimSpace(*reason) == "" {
		return errors.New("say why: --reason \"…\" (it is kept in the audit log)")
	}
	if *hours <= 0 || *hours > 24 {
		return errors.New("--hours must be more than 0 and at most 24")
	}
	until := now.Add(time.Duration(*hours * float64(time.Hour)))
	if _, err := db.ExecContext(ctx, `INSERT INTO support_access (organisation_id, user_id, reason, granted_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
		*team, uid, strings.TrimSpace(*reason), now.Format(time.RFC3339Nano), until.Format(time.RFC3339Nano)); err != nil {
		return err
	}
	log.Info("audit", "action", "support_access_granted", "user_id", uid, "organisation_id", *team, "reason", strings.TrimSpace(*reason), "expires_at", until.Format(time.RFC3339))
	fmt.Printf("%s can open team %d (%s) as an admin until %s UTC. End it sooner with: platform support end --team %d\n", email, *team, name, until.Format("2006-01-02 15:04"), *team)
	return nil
}

// operator: the one operator, or the one named
func operator(ctx context.Context, db *sql.DB, email string) (int64, string, error) {
	q, args := `SELECT id, email FROM users WHERE is_instance_admin = 1`, []any{}
	if email != "" {
		q += ` AND lower(email) = lower(?)`
		args = append(args, email)
	}
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return 0, "", err
	}
	defer rows.Close()
	var ids []int64
	var emails []string
	for rows.Next() {
		var id int64
		var e string
		rows.Scan(&id, &e)
		ids, emails = append(ids, id), append(emails, e)
	}
	switch len(ids) {
	case 0:
		return 0, "", errors.New("no operator found (--operator <email>)")
	case 1:
		return ids[0], emails[0], nil
	}
	return 0, "", errors.New("more than one operator: say which with --operator <email>")
}
