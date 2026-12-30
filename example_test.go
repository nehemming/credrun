package credrun_test

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/nehemming/credrun"
)

// A service reads its own entry in the user's configuration when it starts.
func Example() {
	credrun.Init()

	client, err := credrun.Open(credrun.Options{})
	if err != nil {
		log.Fatal(err)
	}

	ctx := context.Background()

	secrets, err := client.Read(ctx, "myservice")
	if err != nil {
		log.Fatal(err)
	}

	password, err := secrets.Get(ctx, "database-password")
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(password) // prints [secret]
	connect(password.Reveal())
}

func connect(string) {}

// Another package has its own types for secrets and their source, which credrun does not
// know. This uses the ones at the end of the example.
func ExampleAdapt() {
	var values *credrun.Secrets // from Client.Read

	var source Source = credrun.Adapt(values,
		func(s credrun.Secret) Value { return s }, ErrNoValue)

	serve(source)
}

// These stand for the types of the other package.
type (
	Value  interface{ GetBytes() ([]byte, error) }
	Source interface {
		Get(ctx context.Context, name string) (Value, error)
	}
)

var ErrNoValue = errors.New("no such value")

func serve(Source) {}

// Check reports problems without getting any values.
func ExampleClient_Check() {
	client, err := credrun.Open(credrun.Options{Environment: "dev"})
	if err != nil {
		log.Fatal(err)
	}

	results, err := client.Check(context.Background(), "myservice")
	if err != nil {
		log.Fatal(err)
	}

	for _, result := range results {
		if result.Err != nil {
			fmt.Println(result.Secret, "cannot be read:", result.Err)
		}
	}
}

// Program says which names to expect, without asking for approval.
func ExampleClient_Program() {
	client, err := credrun.Open(credrun.Options{})
	if err != nil {
		log.Fatal(err)
	}

	program, err := client.Program("myservice")
	if errors.Is(err, credrun.ErrNoProgram) {
		log.Fatal("set it up with: credrun add myservice")
	} else if err != nil {
		log.Fatal(err)
	}

	for _, variable := range program.Variables {
		fmt.Println(variable.Name)
	}
}
