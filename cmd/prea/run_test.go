package main

import (
	"os"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

// prea run and prea migrate run the server with the profile and the
// migration in its env, and exit with its code, without a message of their
// own.
func TestRunExitCodeAndEnv(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, "go.mod", "module example.com/exits\n\ngo 1.26\n")
	write(t, "main.go", `package main

import "os"

func main() {
	os.WriteFile("env.txt", []byte(os.Getenv("PREA_PROFILE")+"|"+os.Getenv("PREA_MIGRATE")), 0o644)
	os.Exit(3)
}
`)
	t.Setenv("GOWORK", "off")
	for _, k := range []string{"PREA_PROFILE", "PREA_MIGRATE"} {
		t.Setenv(k, "") // restored after the test
		os.Unsetenv(k)
	}
	exiter := cli.OsExiter
	t.Cleanup(func() { cli.OsExiter = exiter })
	var code int
	cli.OsExiter = func(c int) { code = c }

	for args, want := range map[string]string{
		"run":                        "|",
		"run --profile prod":         "prod|",
		"migrate --profile dev up 3": "dev|up 3",
		"migrate status":             "|status",
	} {
		code = 0
		err := run(strings.Fields(args)...)
		if exit, ok := err.(cli.ExitCoder); !ok || exit.ExitCode() != 3 || err.Error() != "" || code != 3 {
			t.Errorf("prea %s: got %v (exit %d), want exit 3 without a message", args, err, code)
		}
		if b, _ := os.ReadFile("env.txt"); string(b) != want {
			t.Errorf("prea %s: server env %q, want %q", args, b, want)
		}
	}
}
