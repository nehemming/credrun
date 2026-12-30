// Package provider defines what credrun needs from a password manager.
//
// Each supported password manager has a driver in its own sub-package. Drivers are
// compiled in: nothing is chosen or downloaded at run time.
package provider

import (
	"context"
	"errors"
	"strings"
)

var (
	// ErrReference reports an address the password manager cannot look up.
	ErrReference = errors.New("invalid reference")
	// ErrSettings reports provider settings the driver does not accept.
	ErrSettings = errors.New("invalid provider settings")
	// ErrFailed reports that the password manager could not do what was asked.
	ErrFailed = errors.New("password manager failed")
)

// Result is the value of one secret, or the reason it could not be read.
type Result struct {
	Value string
	Err   error
}

// Field is a named value to store in a new item.
type Field struct {
	Name  string
	Value string
}

// Settings configures a driver.
type Settings struct {
	// Values are the settings in the configuration, by name. credrun has checked that they
	// are ones the driver has, and that none it needs is missing.
	Values map[string]string
	// State is the path of a file where the driver can keep its own login.
	State string
}

// Setting describes one setting of a driver.
type Setting struct {
	Name     string
	Needed   bool
	Describe string
}

// Driver is a kind of password manager that credrun supports.
type Driver struct {
	// Type is its name in the configuration.
	Type string
	// Title is its name for people.
	Title string
	// Address shows the form of an address.
	Address  string
	Settings []Setting
	Recipe   Recipe
	New      func(Settings) (Provider, error)
}

// Recipe is an example of how to use a password manager, for the help. It is the one in the driver's
// guide.
type Recipe struct {
	// Store says how to store a secret with the password manager's own tools.
	Store string
	// Settings are examples of the form SETTING=VALUE.
	Settings []string
	// Login is a command that logs in, with NAME for the provider's name. If it is empty, the
	// password manager asks each time.
	Login string
	// Ref is the address of a secret, and Means says in words what it is.
	Ref, Means string
	// Suggest returns an address for a value that is not stored yet. The item has only small letters,
	// digits and dashes, and the field is the name of a variable.
	Suggest func(item, field string) string
}

// Provider reads secrets from a password manager. Each password manager has its own form of
// address for a secret. The rest of credrun passes addresses on without reading them.
type Provider interface {
	// CheckReference reports an address that cannot be right. It asks nobody.
	CheckReference(ref string) error
	// Resolve returns a result for each address, in the same order. It asks for
	// them together so that the user has to approve only once. The error is for
	// problems that affect them all. Errors never contain secret values.
	// An empty value counts as a problem.
	Resolve(ctx context.Context, refs []string) ([]Result, error)
	// Check is like Resolve, but returns only the problem with each address, or nil.
	Check(ctx context.Context, refs []string) ([]error, error)
}

// Creator is implemented by providers that can also store a new item.
type Creator interface {
	// References returns the address that each field will have in a new item. It changes
	// nothing.
	References(item string, fields []Field) ([]string, error)
	// Create stores a new item that holds the fields.
	Create(ctx context.Context, item string, fields []Field) error
}

// Authenticator is implemented by providers that need credrun to log in once, with a token
// that the password manager gives the user. The provider keeps what it gets in return.
type Authenticator interface {
	Login(ctx context.Context, token string) error
}

// PlainName returns a name with only small letters, digits and dashes for a value of an item, for
// password managers where each value has a name of its own.
func PlainName(item, field string) string {
	return item + "-" + strings.Trim(strings.ReplaceAll(strings.ToLower(field), "_", "-"), "-")
}
