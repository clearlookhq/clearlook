package main

import (
	"context"
	"fmt"

	"github.com/clearlookhq/clearlook/internal/incident"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// platform incident <what> --data-dir …: the incident switches from a shell on the server, for when
// the app itself can't be trusted or reached (security PRD 9.2). The running server picks them up
// within 5 seconds; nothing restarts.
func incidentCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("say what to do: status, script-off, script-on, intake-off, intake-on, read-only, read-write, end-sessions, end-ai")
	}
	what, rest := args[0], args[1:]
	o, err := flags("incident", rest)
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
	set := func(name string, on bool) error { return incident.Set(ctx, db, name, on, "shell") }
	switch what {
	case "status":
	case "script-off":
		err = set("script_off", true)
	case "script-on":
		err = set("script_off", false)
	case "intake-off":
		err = set("intake_off", true)
	case "intake-on":
		err = set("intake_off", false)
	case "read-only":
		err = set("read_only", true)
	case "read-write":
		err = set("read_only", false)
	case "end-sessions":
		var n int64
		n, err = incident.EndSessions(ctx, db, nil, "shell")
		fmt.Printf("Ended %d sessions. Everyone signs in again.\n", n)
	case "end-ai":
		var n int64
		n, err = incident.EndAI(ctx, db, "shell")
		fmt.Printf("Dropped %d AI app tokens.\n", n)
	default:
		return fmt.Errorf("unknown: %s", what)
	}
	if err != nil {
		return err
	}
	sw := (&incident.Service{DB: db}).Now(ctx)
	fmt.Printf("Script off: %v\nIntake off: %v\nRead only:  %v\n", sw.ScriptOff, sw.IntakeOff, sw.ReadOnly)
	return nil
}
