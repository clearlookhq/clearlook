package cli

import (
	"os/exec"
	"runtime"
)

// Usage is what the commands people run on their own computer or in CI are, for both binaries.
const Usage = "Setting up a site:  platform login | init | verify | scan | profiles | logout\nApp links:          platform links init | links migrate | links routes | links move | links test\nFrom CI:            platform release (CLEARLOOK_API_KEY, CLEARLOOK_PROJECT) | links guard | scan --check\n"

// Run runs one of the commands in Usage. ok is false when cmd isn't one of them. The server
// binary (cmd/platform) and the small download for Mac, Windows and Linux (cmd/clearlook-cli) both
// use it, so they can't drift apart.
func Run(cmd string, args []string, version string) (ok bool, err error) {
	switch cmd {
	case "login":
		return true, Login(args)
	case "logout":
		return true, Logout(args)
	case "profiles":
		return true, Profiles(args)
	case "init":
		return true, Init(args, version)
	case "verify":
		return true, Verify(args, version)
	case "scan":
		return true, Scan(args, version)
	case "release":
		return true, Release(args)
	case "links":
		return true, Links(args, version)
	}
	return false, nil
}

// shell runs a command line the way the computer's own terminal does (Windows has no sh)
func shell(line string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.Command("cmd", "/C", line)
	}
	return exec.Command("sh", "-c", line)
}
