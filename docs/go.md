# Use credrun in a Go program

A Go program that you are developing can read its own secrets, so you can start it with `go run` or from your editor, and don't need the `credrun` command. It uses the same settings as the command.

## Get started

Add the package:

```bash
go get github.com/nehemming/credrun
```

Set up what your program needs, under a name of your choice. This continues from the [practice run](practice.md):

```bash
credrun add myservice --secret DATABASE_PASSWORD=demo-password --var REGION=eu-west-2
```

Then read it when the program starts. This is a complete program:

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/nehemming/credrun"
)

func main() {
	credrun.Init() // has to come first

	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client, err := credrun.Open(credrun.Options{})
	if err != nil {
		return err
	}

	secrets, err := client.Read(ctx, "myservice") // this contacts the password manager
	if err != nil {
		return err
	}

	region, err := secrets.Get(ctx, "REGION")
	if err != nil {
		return err
	}

	password, err := secrets.Get(ctx, "DATABASE_PASSWORD")
	if err != nil {
		return err
	}

	fmt.Println("region:", region.Reveal())
	fmt.Println("password:", password) // prints [secret]

	return connect(password.Reveal())
}

func connect(password string) error {
	// Use the value here.
	return nil
}
```

Run it as usual, without `credrun`:

```bash
go run .
```

## What the package has

The [package documentation](https://pkg.go.dev/github.com/nehemming/credrun) describes every type and function. In short:

| Call | What it does |
| --- | --- |
| `Init()` | Lets credrun read secrets in a second, short-lived copy of the program, for a password manager that needs that. In that copy it never returns |
| `Open(options)` | Reads the configuration file |
| `client.Read(ctx, name)` | Reads everything that a program is given. You may have to approve every time it is called, so call it once and keep the result |
| `secrets.Get(ctx, name)` | Returns one value. `database-password` also finds `DATABASE_PASSWORD`. For a [template](common-tasks.md#give-a-program-a-file) it returns the text, and writes no file |
| `client.Program(name)` | Lists the variables that a program is given, without reading them |
| `client.Check(ctx, names...)` | Finds out whether secrets can be read, like `credrun check` |
| `Adapt(...)` | Fits another package's interface, as below |

A `Secret` prints as `[secret]`, even inside another value, so it does not end up in logs by accident. `Reveal` returns it as a string, and `GetBytes` as bytes.

| Option | Meaning |
| --- | --- |
| `Config` | Use another configuration file, like `--config`. Without it, `CREDRUN_CONFIG` works here too |
| `Environment` | The environment to use, like `--env` |
| `Project` | Also use the [project file](common-tasks.md#share-a-project-with-your-team) for the current directory. The command always does. You still have to approve it with `credrun trust` |

Test for these errors with `errors.Is`:

| Error | Meaning |
| --- | --- |
| `ErrNotReady` | `main` did not call `Init`, and the password manager needs it |
| `ErrNoProgram` | The configuration does not have a program with that name |
| `ErrUntrusted` | You have not approved the project file |
| `ErrProvider` | The configuration names a provider that is missing or not supported |
| `ErrNotFound` | The program is not given a variable with that name |

## As another package's provider

Many packages define an interface such as `Get(ctx, name) (Secret, error)`, with their own `Secret` type. `Adapt` makes credrun fit, and neither package has to import the other. Say how to convert a value, and which error means that there is none:

```go
values, err := client.Read(ctx, "myservice")
// ...
provider := credrun.Adapt(values, func(s credrun.Secret) secrets.Secret { return s }, secrets.ErrNotFound)
```

## What differs from the command

- Your program holds the secrets for as long as it keeps them, and Go cannot wipe them from memory. For every password manager except 1Password, it also holds the login.
- credrun does not check your program, or stop other code from being loaded into it.
- For 1Password on macOS and Linux, build with cgo. Without it, the program compiles, but can use only the other password managers. On macOS, a program with the hardened runtime also needs the entitlement `com.apple.security.cs.disable-library-validation`.
- Tests that call `Read` need `credrun.Init()` in `TestMain`, and may ask for approval. It is simpler to give your code an interface, and test it with values of your own.
- It is for development on your own computer, not for servers.
