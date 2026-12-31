package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/clearlookhq/clearlook/internal/admin"
	"github.com/clearlookhq/clearlook/internal/audit"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// platform remove-site --site 5 --name "Old sample" --data-dir …: removes one site and everything in
// it, from a shell on the server. The name must match exactly, so a wrong id removes nothing. Its rows
// here go at once; the running server purges its events, recordings and files within 10 minutes.
func removeSite(args []string) error {
	fs := flag.NewFlagSet("remove-site", flag.ContinueOnError)
	site := fs.Int64("site", 0, "the site (project id)")
	name := fs.String("name", "", "the site's exact name, as a check")
	var pass []string
	for i := 0; i < len(args); i++ {
		k := strings.TrimLeft(strings.SplitN(args[i], "=", 2)[0], "-")
		if fs.Lookup(k) != nil {
			if strings.Contains(args[i], "=") {
				fs.Parse([]string{args[i]})
			} else if i+1 < len(args) {
				fs.Parse([]string{args[i], args[i+1]})
				i++
			}
			continue
		}
		pass = append(pass, args[i])
	}
	if *site == 0 || *name == "" {
		return errors.New("say which site and its exact name: --site <id> --name \"…\"")
	}
	o, err := flags("remove-site", pass)
	if err != nil {
		return err
	}
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, o.dataDir)
	if err != nil {
		return err
	}
	defer meta.Close()
	var got, team string
	if meta.DB().QueryRowContext(ctx, `SELECT p.name, o.name FROM projects p JOIN organisations o ON o.id = p.organisation_id WHERE p.id = ?`, *site).Scan(&got, &team) != nil {
		return fmt.Errorf("no site %d", *site)
	}
	if got != *name {
		return fmt.Errorf("site %d is called %q, not %q: nothing removed", *site, got, *name)
	}
	slog.SetDefault(slog.New(audit.NewHandler(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}), meta.DB())))
	if err := (&admin.API{Meta: meta}).RemoveSites(ctx, []int64{*site}, "site_removed_from_shell"); err != nil {
		return err
	}
	fmt.Printf("Removed site %d (%s, team %s). The running server purges its events, recordings and files within 10 minutes.\n", *site, got, team)
	return nil
}
