// Command credrun runs a program with secrets from a password manager, so that they do
// not have to be kept on the machine.
//
// Usage:
//
//	credrun [--env NAME] [--profile NAME] PROGRAM [ARGUMENTS]
//	credrun COMMAND
//
// To start, create the configuration, say what a program needs, and run it:
//
//	credrun init
//	credrun provider configure vault --set address=https://vault.example.com
//	credrun secret add github --ref "kv/github#token"
//	credrun add gh --secret GH_TOKEN=github
//	credrun gh pr list
//
// "credrun --help" lists the commands, and "credrun COMMAND --help" lists the options of one.
// The docs directory describes them all, and the configuration file. To read secrets from a Go
// program instead, see package [github.com/nehemming/credrun].
package main

import (
	"cmp"
	"context"
	"os"
	"runtime/debug"

	"github.com/nehemming/credrun/internal/cli"
	"github.com/nehemming/credrun/internal/launch"
	"github.com/nehemming/credrun/internal/provider/onepassword"
	"github.com/nehemming/credrun/internal/release"
)

// The linker sets these. See .goreleaser.yaml.
var (
	version string
	commit  string
	// official is "yes" only in the programs of a release.
	official string
)

func main() {
	os.Exit(run(context.Background(), onepassword.NewApp(), os.Args[1:]))
}

// run is the whole program, apart from the 1Password app that it uses.
func run(ctx context.Context, app onepassword.App, args []string) int {
	if code, helper := app.Start(ctx, args); helper {
		return code
	}

	return newApp().Run(ctx, args)
}

func newApp() *cli.App {
	info, _ := debug.ReadBuildInfo()
	builtVersion, builtCommit := stamp(info)

	return &cli.App{
		Stdin:    os.Stdin,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Exec:     launch.Become,
		Version:  builtVersion,
		Commit:   builtCommit,
		Official: official == "yes",
		Releases: release.URL,
	}
}

// stamp returns the version and commit that the linker set. For a program built without
// them, such as with go install, it returns what Go recorded.
func stamp(info *debug.BuildInfo) (builtVersion, builtCommit string) {
	builtVersion, builtCommit = version, commit

	if info != nil {
		builtVersion = cmp.Or(builtVersion, info.Main.Version)

		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				builtCommit = cmp.Or(builtCommit, setting.Value)
			}
		}
	}

	return cmp.Or(builtVersion, "unknown"), cmp.Or(builtCommit, "unknown")
}
